package downloader

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/morellonet/hudlexporter/internal/browser"
	"github.com/morellonet/hudlexporter/internal/hudl"
)

// Options controls download behavior.
type Options struct {
	OutputDir  string
	Template   string
	Quality    string // "best", "1080p", "720p", "480p", "worst"
	Overwrite  bool
	Merge      bool
	KeepParts  bool
	Verbose    bool
	FFmpegPath string
	LogWriter  io.Writer
}

// DownloadClip exports a single Hudl clip (direct MP4 or HLS .m3u8) to destPath.
func DownloadClip(ctx context.Context, clip hudl.Clip, destPath string, opts Options) error {
	out := opts.LogWriter
	if out == nil {
		out = os.Stderr
	}

	if !opts.Overwrite {
		if info, err := os.Stat(destPath); err == nil && info.Size() > 0 {
			fmt.Fprintf(out, "[download] %s already exists (use --force to overwrite)\n", destPath)
			return nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	switch strings.ToLower(clip.Format) {
	case "hls":
		return downloadWithFFmpeg(ctx, clip, destPath, opts, true)
	default:
		if clip.IsTimeSliced() {
			return downloadWithFFmpeg(ctx, clip, destPath, opts, false)
		}
		return downloadDirectMP4(ctx, clip, destPath, opts)
	}
}

func downloadDirectMP4(ctx context.Context, clip hudl.Clip, destPath string, opts Options) error {
	out := opts.LogWriter
	if out == nil {
		out = os.Stderr
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clip.StreamURL, nil)
	if err != nil {
		return fmt.Errorf("build download request: %w", err)
	}
	applyClipHeaders(req, clip)

	client := &http.Client{
		Timeout: 0, // Context handles cancellation; video files can be large
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", clip.Title, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download failed with HTTP %d (%s)", resp.StatusCode, resp.Status)
	}

	partPath := destPath + ".part"
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create temp file %q: %w", partPath, err)
	}

	fmt.Fprintf(out, "[download] Destination: %s\n", destPath)

	total := resp.ContentLength
	var written int64
	buf := make([]byte, 64*1024)
	start := time.Now()
	lastPrint := time.Time{}

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				f.Close()
				_ = os.Remove(partPath)
				return fmt.Errorf("write output file: %w", wErr)
			}
			written += int64(n)

			if time.Since(lastPrint) >= 250*time.Millisecond {
				printDownloadProgress(out, written, total, time.Since(start))
				lastPrint = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			f.Close()
			_ = os.Remove(partPath)
			return fmt.Errorf("read stream: %w", readErr)
		}
	}

	if err := f.Close(); err != nil {
		_ = os.Remove(partPath)
		return fmt.Errorf("close output file: %w", err)
	}

	printDownloadProgress(out, written, total, time.Since(start))
	fmt.Fprintln(out)

	if err := replaceFile(partPath, destPath); err != nil {
		return fmt.Errorf("finalize %q: %w", destPath, err)
	}
	return nil
}

func downloadWithFFmpeg(ctx context.Context, clip hudl.Clip, destPath string, opts Options, isHLS bool) error {
	out := opts.LogWriter
	if out == nil {
		out = os.Stderr
	}

	ffmpegBin := opts.FFmpegPath
	if ffmpegBin == "" {
		var err error
		ffmpegBin, err = browser.DetectFFmpeg()
		if err != nil {
			return err
		}
	}

	streamURL := clip.StreamURL
	if isHLS && opts.Quality != "" && !strings.EqualFold(opts.Quality, "best") {
		if selected, err := selectHLSVariant(ctx, clip, opts.Quality); err == nil && selected != "" {
			streamURL = selected
			if opts.Verbose {
				fmt.Fprintf(out, "[hls] Selected %s variant\n", opts.Quality)
			}
		}
	}

	partPath := destPath + ".part.mp4"
	_ = os.Remove(partPath)

	args := []string{
		"-hide_banner",
		"-loglevel", "error",
		"-nostdin",
		"-y",
	}

	if hdrs := formatFFmpegHeaders(clip); hdrs != "" {
		args = append(args, "-headers", hdrs)
	}
	if ua := clip.Headers["User-Agent"]; ua != "" {
		args = append(args, "-user_agent", ua)
	}

	// Fast input-side seek so ffmpeg only downloads the HLS/MP4 segments needed for this clip.
	if clip.IsTimeSliced() {
		args = append(args, "-ss", fmt.Sprintf("%.3f", clip.StartTime))
	}

	args = append(args, "-i", streamURL)

	if clip.IsTimeSliced() {
		args = append(args, "-t", fmt.Sprintf("%.3f", clip.EffectiveDuration()))
	}

	args = append(args, "-c", "copy")
	if isHLS {
		args = append(args, "-bsf:a", "aac_adtstoasc")
	}
	if clip.IsTimeSliced() {
		args = append(args, "-avoid_negative_ts", "make_zero")
	}
	args = append(args,
		"-movflags", "+faststart",
		"-progress", "pipe:1",
		"-f", "mp4",
		partPath,
	)

	if clip.IsTimeSliced() {
		fmt.Fprintf(out, "[clip] Range: %s -> %s (%.1fs)\n",
			formatTimestamp(clip.StartTime),
			formatTimestamp(clip.EndTime),
			clip.EffectiveDuration(),
		)
	}
	fmt.Fprintf(out, "[download] Destination: %s\n", destPath)

	cmd := exec.CommandContext(ctx, ffmpegBin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("attach ffmpeg stdout: %w", err)
	}
	var stderrBuf strings.Builder
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start ffmpeg: %w", err)
	}

	scanner := bufio.NewScanner(stdout)
	var outTime, totalSize, speed string
	lastPrint := time.Time{}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "out_time":
			outTime = strings.TrimSpace(v)
		case "total_size":
			totalSize = strings.TrimSpace(v)
		case "speed":
			speed = strings.TrimSpace(v)
		case "progress":
			if time.Since(lastPrint) >= 300*time.Millisecond || v == "end" {
				sizeStr := ""
				if sz, err := strconv.ParseInt(totalSize, 10, 64); err == nil && sz > 0 {
					sizeStr = formatBytes(sz)
				}
				fmt.Fprintf(out, "\r[hls] time=%s  size=%-10s  speed=%-8s", trimTimeFraction(outTime), sizeStr, speed)
				lastPrint = time.Now()
			}
		}
	}

	waitErr := cmd.Wait()
	fmt.Fprintln(out)

	if waitErr != nil {
		_ = os.Remove(partPath)
		errMsg := strings.TrimSpace(stderrBuf.String())
		if errMsg != "" {
			return fmt.Errorf("ffmpeg failed: %w\n%s", waitErr, errMsg)
		}
		return fmt.Errorf("ffmpeg failed: %w", waitErr)
	}

	if err := replaceFile(partPath, destPath); err != nil {
		return fmt.Errorf("finalize %q: %w", destPath, err)
	}
	return nil
}

// MergeClips losslessly concatenates multiple downloaded MP4 clips into a single output file via ffmpeg.
func MergeClips(ctx context.Context, inputFiles []string, destPath string, opts Options) error {
	out := opts.LogWriter
	if out == nil {
		out = os.Stderr
	}
	if len(inputFiles) == 0 {
		return fmt.Errorf("no clips to merge")
	}

	ffmpegBin := opts.FFmpegPath
	if ffmpegBin == "" {
		var err error
		ffmpegBin, err = browser.DetectFFmpeg()
		if err != nil {
			return err
		}
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("create merge output directory: %w", err)
	}

	listFile, err := os.CreateTemp("", "hudlexporter-concat-*.txt")
	if err != nil {
		return fmt.Errorf("create concat list: %w", err)
	}
	listPath := listFile.Name()
	defer os.Remove(listPath)

	for _, f := range inputFiles {
		abs, err := filepath.Abs(f)
		if err != nil {
			listFile.Close()
			return err
		}
		fmt.Fprintln(listFile, formatConcatLine(abs))
	}
	if err := listFile.Close(); err != nil {
		return err
	}

	partPath := destPath + ".part.mp4"
	_ = os.Remove(partPath)

	fmt.Fprintf(out, "[merge] Merging %d clips into %s...\n", len(inputFiles), destPath)
	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-hide_banner",
		"-loglevel", "error",
		"-nostdin",
		"-y",
		"-f", "concat",
		"-safe", "0",
		"-i", listPath,
		"-c", "copy",
		"-movflags", "+faststart",
		"-f", "mp4",
		partPath,
	)

	var stderrBuf strings.Builder
	cmd.Stderr = &stderrBuf

	if err := cmd.Run(); err != nil {
		_ = os.Remove(partPath)
		errMsg := strings.TrimSpace(stderrBuf.String())
		if errMsg != "" {
			return fmt.Errorf("ffmpeg merge failed: %w\n%s", err, errMsg)
		}
		return fmt.Errorf("ffmpeg merge failed: %w", err)
	}

	if err := replaceFile(partPath, destPath); err != nil {
		return fmt.Errorf("finalize merged video %q: %w", destPath, err)
	}
	return nil
}

// replaceFile moves src into dst, handling Windows where os.Rename fails if dst already exists.
func replaceFile(src, dst string) error {
	if err := os.Rename(src, dst); err != nil {
		if runtime.GOOS == "windows" {
			if rmErr := os.Remove(dst); rmErr == nil {
				return os.Rename(src, dst)
			}
		}
		return err
	}
	return nil
}

// formatConcatLine formats an absolute file path for ffmpeg's concat demuxer across Unix and Windows.
func formatConcatLine(absPath string) string {
	slashed := filepath.ToSlash(absPath)
	escaped := strings.ReplaceAll(slashed, "'", `'\''`)
	return fmt.Sprintf("file '%s'", escaped)
}

type hlsVariant struct {
	URL       string
	Height    int
	Bandwidth int
}

var (
	hlsResolutionRe = regexp.MustCompile(`RESOLUTION=(\d+)x(\d+)`)
	hlsBandwidthRe  = regexp.MustCompile(`BANDWIDTH=(\d+)`)
)

// selectHLSVariant parses a master .m3u8 playlist and picks the variant closest to quality (e.g. "720p", "1080p", "worst").
func selectHLSVariant(ctx context.Context, clip hudl.Clip, quality string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clip.StreamURL, nil)
	if err != nil {
		return "", err
	}
	applyClipHeaders(req, clip)

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	baseURL, err := url.Parse(clip.StreamURL)
	if err != nil {
		return "", err
	}

	var variants []hlsVariant
	scanner := bufio.NewScanner(resp.Body)
	var pending *hlsVariant

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "#EXT-X-STREAM-INF:") {
			v := &hlsVariant{}
			if m := hlsResolutionRe.FindStringSubmatch(line); len(m) == 3 {
				v.Height, _ = strconv.Atoi(m[2])
			}
			if m := hlsBandwidthRe.FindStringSubmatch(line); len(m) == 2 {
				v.Bandwidth, _ = strconv.Atoi(m[1])
			}
			pending = v
		} else if pending != nil && line != "" && !strings.HasPrefix(line, "#") {
			ref, err := url.Parse(line)
			if err == nil {
				pending.URL = baseURL.ResolveReference(ref).String()
				variants = append(variants, *pending)
			}
			pending = nil
		}
	}

	if len(variants) == 0 {
		return "", nil
	}

	sort.Slice(variants, func(i, j int) bool {
		if variants[i].Height != variants[j].Height {
			return variants[i].Height < variants[j].Height
		}
		return variants[i].Bandwidth < variants[j].Bandwidth
	})

	q := strings.ToLower(strings.TrimSpace(quality))
	if q == "worst" {
		return variants[0].URL, nil
	}
	if q == "best" || q == "" {
		return variants[len(variants)-1].URL, nil
	}

	targetHeight, err := strconv.Atoi(strings.TrimSuffix(q, "p"))
	if err != nil || targetHeight <= 0 {
		return variants[len(variants)-1].URL, nil
	}

	// Pick highest variant <= targetHeight; if all exceed targetHeight, pick the lowest available.
	best := variants[0]
	for _, v := range variants {
		if v.Height <= targetHeight {
			best = v
		}
	}
	return best.URL, nil
}

func applyClipHeaders(req *http.Request, clip hudl.Clip) {
	for k, v := range clip.Headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	if clip.Cookies != "" {
		req.Header.Set("Cookie", clip.Cookies)
	}
}

func formatFFmpegHeaders(clip hudl.Clip) string {
	var lines []string
	// Deterministic header order
	keys := make([]string, 0, len(clip.Headers))
	for k := range clip.Headers {
		if strings.EqualFold(k, "User-Agent") {
			continue // passed via -user_agent
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := clip.Headers[k]; v != "" {
			lines = append(lines, fmt.Sprintf("%s: %s", k, v))
		}
	}
	if clip.Cookies != "" {
		lines = append(lines, fmt.Sprintf("Cookie: %s", clip.Cookies))
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}

func printDownloadProgress(w io.Writer, written, total int64, elapsed time.Duration) {
	secs := elapsed.Seconds()
	if secs < 0.001 {
		secs = 0.001
	}
	speed := float64(written) / secs

	if total > 0 {
		pct := float64(written) * 100 / float64(total)
		eta := "--:--"
		if speed > 0 && written < total {
			rem := time.Duration(float64(total-written)/speed) * time.Second
			eta = fmt.Sprintf("%02d:%02d", int(rem.Minutes()), int(rem.Seconds())%60)
		} else if written >= total {
			eta = "00:00"
		}
		fmt.Fprintf(w, "\r[download] %5.1f%% of %-10s at %-10s/s ETA %s", pct, formatBytes(total), formatBytes(int64(speed)), eta)
		return
	}
	fmt.Fprintf(w, "\r[download] %-10s at %-10s/s", formatBytes(written), formatBytes(int64(speed)))
}

func formatBytes(b int64) string {
	const (
		kiB = 1024
		miB = 1024 * kiB
		giB = 1024 * miB
	)
	switch {
	case b >= giB:
		return fmt.Sprintf("%.2f GiB", float64(b)/giB)
	case b >= miB:
		return fmt.Sprintf("%.1f MiB", float64(b)/miB)
	case b >= kiB:
		return fmt.Sprintf("%.1f KiB", float64(b)/kiB)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func trimTimeFraction(t string) string {
	if t == "" {
		return "00:00:00"
	}
	if dot := strings.IndexByte(t, '.'); dot != -1 {
		return t[:dot]
	}
	return t
}

func formatTimestamp(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	total := int(sec + 0.5)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}
