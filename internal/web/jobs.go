package web

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/morellonet/hudlexporter/internal/config"
	"github.com/morellonet/hudlexporter/internal/downloader"
	"github.com/morellonet/hudlexporter/internal/hudl"
	"github.com/morellonet/hudlexporter/internal/progress"
)

// InspectCacheEntry stores a recent CLI extraction so export skips relaunching Chromium.
type InspectCacheEntry struct {
	ID           string
	SessionID    string
	Result       *hudl.ExtractResult
	SnapshotPath string
	ExpiresAt    time.Time
}

// ExportRequest specifies which clips/options to export from a cached inspection.
type ExportRequest struct {
	InspectID string `json:"inspect_id"`
	Clips     string `json:"clips"`
	Angle     string `json:"angle"`
	Quality   string `json:"quality"`
	Merge     bool   `json:"merge"`
	Filename  string `json:"filename"`
}

// Job tracks an asynchronous CLI export subprocess and broadcasts SSE progress events.
type Job struct {
	ID         string
	SessionID  string
	Status     string // "queued", "running", "ready", "error", "cancelled"
	Filename   string
	OutputPath string
	OutputSize int64
	ErrorMsg   string
	ErrorCode  string
	JobDir     string
	CreatedAt  time.Time
	ExpiresAt  time.Time

	cancel context.CancelFunc

	mu      sync.Mutex
	history []progress.Event
	subs    map[chan progress.Event]struct{}
	closed  bool
}

func (j *Job) publish(ev progress.Event) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.history = append(j.history, ev)
	if len(j.history) > 256 {
		j.history = append(j.history[:8], j.history[len(j.history)-240:]...)
	}
	for ch := range j.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (j *Job) subscribe() ([]progress.Event, chan progress.Event, func()) {
	ch := make(chan progress.Event, 64)
	j.mu.Lock()
	hist := append([]progress.Event(nil), j.history...)
	closed := j.closed
	if !closed {
		if j.subs == nil {
			j.subs = make(map[chan progress.Event]struct{})
		}
		j.subs[ch] = struct{}{}
	} else {
		close(ch)
	}
	j.mu.Unlock()

	unsub := func() {
		j.mu.Lock()
		if _, ok := j.subs[ch]; ok {
			delete(j.subs, ch)
			close(ch)
		}
		j.mu.Unlock()
	}
	return hist, ch, unsub
}

func (j *Job) finish() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return
	}
	j.closed = true
	for ch := range j.subs {
		delete(j.subs, ch)
		close(ch)
	}
}

// JobManager orchestrates CLI subprocess execution with bounded concurrency and caching.
type JobManager struct {
	cliBin      string
	tmpDir      string
	inspectTTL  time.Duration
	jobTTL      time.Duration
	sessions    *SessionManager
	sem         chan struct{}
	browserPath string
	onNotify    func(sessionID string, msg PushNotification)

	mu       sync.Mutex
	inspects map[string]*InspectCacheEntry
	jobs     map[string]*Job
}

// NewJobManager constructs a JobManager wrapping the hudlexporter CLI binary.
func NewJobManager(cliBin, tmpDir, browserPath string, maxConcurrent int, jobTTL time.Duration, sessions *SessionManager) (*JobManager, error) {
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	if jobTTL <= 0 {
		jobTTL = 30 * time.Minute
	}
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return nil, err
	}
	return &JobManager{
		cliBin:      cliBin,
		tmpDir:      tmpDir,
		inspectTTL:  15 * time.Minute,
		jobTTL:      jobTTL,
		sessions:    sessions,
		sem:         make(chan struct{}, maxConcurrent),
		browserPath: browserPath,
		inspects:    make(map[string]*InspectCacheEntry),
		jobs:        make(map[string]*Job),
	}, nil
}

// Inspect invokes the hudlexporter CLI (`--list-clips --json --save-extract`) once for a Hudl URL
// using the user's isolated session directory and caches the snapshot for instant subsequent export.
func (jm *JobManager) Inspect(ctx context.Context, sid, rawURL string) (*InspectCacheEntry, error) {
	parsed, err := hudl.ParseURL(rawURL)
	if err != nil {
		return nil, err
	}

	unlock := jm.sessions.LockProfile(sid)
	defer unlock()

	userConfigDir, err := jm.sessions.EnsureConfigDir(sid)
	if err != nil {
		return nil, err
	}

	inspectID := generateRandomHex(16)
	snapPath := filepath.Join(jm.tmpDir, "inspect-"+inspectID+".json")

	args := []string{
		"--list-clips",
		"--json",
		"--non-interactive",
		"--save-extract", snapPath,
	}
	if jm.browserPath != "" {
		args = append(args, "--browser", jm.browserPath)
	}
	args = append(args, parsed.Normalized)

	cmdCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, jm.cliBin, args...)
	cmd.Env = jm.cliEnv(userConfigDir)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	if runErr != nil {
		_ = os.Remove(snapPath)
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) && exitErr.ExitCode() == 3 {
			return nil, hudl.ErrAuthRequired
		}
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = runErr.Error()
		}
		if strings.Contains(strings.ToLower(errMsg), "authentication required") {
			return nil, hudl.ErrAuthRequired
		}
		return nil, fmt.Errorf("%s", cleanCLIError(errMsg))
	}

	var result hudl.ExtractResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		_ = os.Remove(snapPath)
		return nil, fmt.Errorf("parse CLI inspect output: %w", err)
	}

	entry := &InspectCacheEntry{
		ID:           inspectID,
		SessionID:    sid,
		Result:       &result,
		SnapshotPath: snapPath,
		ExpiresAt:    time.Now().Add(jm.inspectTTL),
	}

	jm.mu.Lock()
	jm.inspects[inspectID] = entry
	jm.mu.Unlock()

	return entry, nil
}

// StartExport creates an export job backed by the cached CLI extraction snapshot.
func (jm *JobManager) StartExport(sid string, req ExportRequest) (*Job, error) {
	jm.mu.Lock()
	entry, ok := jm.inspects[req.InspectID]
	jm.mu.Unlock()

	if !ok || entry.SessionID != sid || time.Now().After(entry.ExpiresAt) {
		return nil, fmt.Errorf("inspection session expired; please load the Hudl link again")
	}

	if _, err := os.Stat(entry.SnapshotPath); err != nil {
		return nil, fmt.Errorf("cached extraction data expired; please load the Hudl link again")
	}

	jobID := generateRandomHex(16)
	jobDir := filepath.Join(jm.tmpDir, "job-"+jobID)
	if err := os.MkdirAll(jobDir, 0o700); err != nil {
		return nil, fmt.Errorf("create job workspace: %w", err)
	}

	jobCtx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	job := &Job{
		ID:        jobID,
		SessionID: sid,
		Status:    "queued",
		JobDir:    jobDir,
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(jm.jobTTL),
		cancel:    cancel,
		subs:      make(map[chan progress.Event]struct{}),
	}

	jm.mu.Lock()
	jm.jobs[jobID] = job
	jm.mu.Unlock()

	go jm.runJob(jobCtx, job, entry, req)
	return job, nil
}

func (jm *JobManager) runJob(ctx context.Context, job *Job, entry *InspectCacheEntry, req ExportRequest) {
	defer job.finish()

	select {
	case jm.sem <- struct{}{}:
	default:
		job.publish(progress.Event{
			Event:   "queued",
			Message: "Waiting for an available export slot...",
		})
		select {
		case jm.sem <- struct{}{}:
		case <-ctx.Done():
			job.mu.Lock()
			job.Status = "cancelled"
			job.ErrorMsg = "Export cancelled"
			job.mu.Unlock()
			job.publish(progress.Event{Event: "error", Code: "CANCELLED", Message: "Export cancelled"})
			return
		}
	}
	defer func() { <-jm.sem }()

	job.mu.Lock()
	job.Status = "running"
	job.mu.Unlock()

	userConfigDir, err := jm.sessions.EnsureConfigDir(job.SessionID)
	if err != nil {
		jm.failJob(job, "ERROR", fmt.Sprintf("session directory error: %v", err))
		return
	}

	args := []string{
		"--from-json", entry.SnapshotPath,
		"--progress-json",
		"--non-interactive",
		"--force",
		"-P", job.JobDir,
	}
	if strings.TrimSpace(req.Clips) != "" {
		args = append(args, "--clips", strings.TrimSpace(req.Clips))
	}
	if strings.TrimSpace(req.Angle) != "" {
		args = append(args, "--angle", strings.TrimSpace(req.Angle))
	}
	if strings.TrimSpace(req.Quality) != "" {
		args = append(args, "--quality", strings.TrimSpace(req.Quality))
	}
	if req.Merge {
		args = append(args, "--merge")
	}
	if safeName := sanitizeRequestedFilename(req.Filename); safeName != "" {
		args = append(args, "-o", safeName)
	}

	cmd := exec.CommandContext(ctx, jm.cliBin, args...)
	cmd.Env = jm.cliEnv(userConfigDir)

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		jm.failJob(job, "ERROR", fmt.Sprintf("attach CLI stderr: %v", err))
		return
	}
	cmd.Stdout = io.Discard

	if err := cmd.Start(); err != nil {
		jm.failJob(job, "ERROR", fmt.Sprintf("start hudlexporter CLI: %v", err))
		return
	}

	var doneFiles []string
	var lastErrEvent *progress.Event

	scanner := bufio.NewScanner(stderrPipe)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev progress.Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		switch ev.Event {
		case "done":
			doneFiles = ev.Files
		case "error":
			evCopy := ev
			lastErrEvent = &evCopy
		default:
			job.publish(ev)
		}
	}

	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		job.mu.Lock()
		job.Status = "cancelled"
		job.ErrorMsg = "Export cancelled"
		job.mu.Unlock()
		job.publish(progress.Event{Event: "error", Code: "CANCELLED", Message: "Export cancelled"})
		return
	}
	if waitErr != nil {
		code := "ERROR"
		msg := waitErr.Error()
		if lastErrEvent != nil {
			if lastErrEvent.Code != "" {
				code = lastErrEvent.Code
			}
			if lastErrEvent.Message != "" {
				msg = lastErrEvent.Message
			}
		}
		jm.failJob(job, code, msg)
		return
	}

	if len(doneFiles) == 0 {
		jm.failJob(job, "ERROR", "CLI finished without producing an output file")
		return
	}

	var finalPath, finalName string
	if len(doneFiles) == 1 {
		finalPath = doneFiles[0]
		finalName = filepath.Base(finalPath)
	} else {
		zipName := downloader.SanitizePathSegment(entry.Result.Title) + ".zip"
		zipPath := filepath.Join(job.JobDir, zipName)
		job.publish(progress.Event{
			Event:   "packaging",
			Clips:   len(doneFiles),
			Output:  zipName,
			Message: fmt.Sprintf("Packaging %d clips into %s...", len(doneFiles), zipName),
		})
		if err := createStoreZip(zipPath, doneFiles); err != nil {
			jm.failJob(job, "ERROR", fmt.Sprintf("package clip archive: %v", err))
			return
		}
		finalPath = zipPath
		finalName = zipName
	}

	info, err := os.Stat(finalPath)
	if err != nil {
		jm.failJob(job, "ERROR", fmt.Sprintf("read output file: %v", err))
		return
	}

	job.mu.Lock()
	job.Status = "ready"
	job.OutputPath = finalPath
	job.Filename = finalName
	job.OutputSize = info.Size()
	job.ExpiresAt = time.Now().Add(jm.jobTTL)
	job.mu.Unlock()

	job.publish(progress.Event{
		Event:  "ready",
		Output: finalName,
		Bytes:  info.Size(),
	})
	if jm.onNotify != nil {
		jm.onNotify(job.SessionID, PushNotification{
			Title: "Download ready",
			Body:  fmt.Sprintf("%s (%s) — tap to save to Photos or Files", finalName, formatByteSize(info.Size())),
			Tag:   "hx-job-" + job.ID,
			URL:   "/",
		})
	}
}

func (jm *JobManager) failJob(job *Job, code, msg string) {
	job.mu.Lock()
	job.Status = "error"
	job.ErrorCode = code
	job.ErrorMsg = msg
	job.mu.Unlock()
	job.publish(progress.Event{
		Event:   "error",
		Code:    code,
		Message: msg,
	})
	if jm.onNotify != nil && code != "CANCELLED" {
		jm.onNotify(job.SessionID, PushNotification{
			Title: "Export failed",
			Body:  msg,
			Tag:   "hx-job-" + job.ID,
			URL:   "/",
		})
	}
}

func formatByteSize(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2f GiB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(b)/float64(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(b)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// GetJob returns a job only if it belongs to the requesting session ID.
func (jm *JobManager) GetJob(sid, jobID string) (*Job, bool) {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	j, ok := jm.jobs[jobID]
	if !ok || j.SessionID != sid {
		return nil, false
	}
	return j, true
}

// CancelJob terminates a running or queued job owned by sid.
func (jm *JobManager) CancelJob(sid, jobID string) bool {
	j, ok := jm.GetJob(sid, jobID)
	if !ok {
		return false
	}
	if j.cancel != nil {
		j.cancel()
	}
	return true
}

// CleanupExpired deletes expired inspect snapshots and finished job workspaces.
func (jm *JobManager) CleanupExpired() {
	now := time.Now()
	jm.mu.Lock()
	for id, entry := range jm.inspects {
		if now.After(entry.ExpiresAt) {
			_ = os.Remove(entry.SnapshotPath)
			delete(jm.inspects, id)
		}
	}
	for id, job := range jm.jobs {
		job.mu.Lock()
		expired := now.After(job.ExpiresAt) && (job.Status == "ready" || job.Status == "error" || job.Status == "cancelled")
		jobDir := job.JobDir
		job.mu.Unlock()
		if expired {
			_ = os.RemoveAll(jobDir)
			delete(jm.jobs, id)
		}
	}
	jm.mu.Unlock()
}

func (jm *JobManager) cliEnv(userConfigDir string) []string {
	env := os.Environ()
	filtered := make([]string, 0, len(env)+3)
	for _, kv := range env {
		if strings.HasPrefix(kv, config.EnvConfigDir+"=") || strings.HasPrefix(kv, hudl.EnvNonInteractive+"=") {
			continue
		}
		filtered = append(filtered, kv)
	}
	filtered = append(filtered,
		config.EnvConfigDir+"="+userConfigDir,
		hudl.EnvNonInteractive+"=1",
	)
	return filtered
}

func sanitizeRequestedFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	base := downloader.SanitizePathSegment(filepath.Base(name))
	if !strings.HasSuffix(strings.ToLower(base), ".mp4") {
		base += ".mp4"
	}
	return base
}

func cleanCLIError(raw string) string {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		l = strings.TrimPrefix(l, "✗ Error: ")
		l = strings.TrimPrefix(l, "Error: ")
		return l
	}
	return "hudlexporter CLI failed"
}

// createStoreZip bundles already-compressed MP4 files with zip.Store (zero recompression CPU overhead).
func createStoreZip(zipPath string, files []string) error {
	out, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)

	usedNames := make(map[string]int)
	for _, fpath := range files {
		info, err := os.Stat(fpath)
		if err != nil {
			zw.Close()
			out.Close()
			return err
		}
		name := filepath.Base(fpath)
		if count := usedNames[name]; count > 0 {
			ext := filepath.Ext(name)
			name = fmt.Sprintf("%s_%d%s", strings.TrimSuffix(name, ext), count+1, ext)
		}
		usedNames[filepath.Base(fpath)]++

		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			zw.Close()
			out.Close()
			return err
		}
		hdr.Name = name
		hdr.Method = zip.Store

		w, err := zw.CreateHeader(hdr)
		if err != nil {
			zw.Close()
			out.Close()
			return err
		}
		src, err := os.Open(fpath)
		if err != nil {
			zw.Close()
			out.Close()
			return err
		}
		_, copyErr := io.Copy(w, src)
		src.Close()
		if copyErr != nil {
			zw.Close()
			out.Close()
			return copyErr
		}
	}

	if err := zw.Close(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
