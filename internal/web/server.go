package web

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/morellonet/hudlexporter/internal/browser"
	"github.com/morellonet/hudlexporter/internal/cli"
	"github.com/morellonet/hudlexporter/internal/hudl"
	"github.com/morellonet/hudlexporter/internal/progress"
)

//go:embed static/*
var staticFS embed.FS

const accessCookieName = "hudlexporter_access"

// Config configures the hudlexporter-web HTTP server.
type Config struct {
	ListenAddr         string
	CLIBin             string
	DataDir            string
	TmpDir             string
	BrowserPath        string
	NoSandbox          bool
	AccessCode         string // Optional; when empty, no passcode gate is shown.
	UsersFile          string // Optional path to users.txt allowlist (e.g. /config/users.txt)
	SessionKey         string // HMAC signing key for app session & OAuth state cookies
	BaseURL            string // External base URL for Google OAuth callback (e.g. https://hudl.example.com)
	GoogleClientID     string // Optional Google OAuth client ID
	GoogleClientSecret string // Optional Google OAuth client secret
	TrustedProxies     string // Comma-separated CIDR list for X-Real-IP trust
	MaxConcurrent      int
	MaxLoginSessions   int
	SessionTTL         time.Duration
	JobTTL             time.Duration
	Verbose            bool
}

// Server serves the embedded HTML5 web UI and wraps the hudlexporter CLI.
type Server struct {
	cfg      Config
	sessions *SessionManager
	jobs     *JobManager
	users    *Users
	auth     *AuthService
	push     *PushManager
	loginSem chan struct{}
	mux      *http.ServeMux
}

// NewServer initializes the session manager, CLI job manager, and HTTP routes.
func NewServer(ctx context.Context, cfg Config) (*Server, error) {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":8080"
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 2
	}
	if cfg.MaxLoginSessions <= 0 {
		cfg.MaxLoginSessions = 3
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 24 * time.Hour
	}
	if cfg.JobTTL <= 0 {
		cfg.JobTTL = 30 * time.Minute
	}
	if cfg.DataDir == "" {
		cfg.DataDir = filepath.Join(os.TempDir(), "hudlexporter-web-data")
	}
	if cfg.TmpDir == "" {
		cfg.TmpDir = filepath.Join(os.TempDir(), "hudlexporter-web-tmp")
	}
	if cfg.CLIBin == "" {
		cfg.CLIBin = detectCLIBinary()
	}

	sessions, err := NewSessionManager(cfg.DataDir, cfg.SessionTTL)
	if err != nil {
		return nil, fmt.Errorf("init session manager: %w", err)
	}

	jobs, err := NewJobManager(cfg.CLIBin, cfg.TmpDir, cfg.BrowserPath, cfg.MaxConcurrent, cfg.JobTTL, sessions)
	if err != nil {
		return nil, fmt.Errorf("init job manager: %w", err)
	}

	users := NewUsers(cfg.UsersFile)
	authSvc := NewAuthService(cfg, users)
	pushMgr, err := NewPushManager(cfg.DataDir, cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("init push manager: %w", err)
	}
	jobs.onNotify = pushMgr.NotifySession

	s := &Server{
		cfg:      cfg,
		sessions: sessions,
		jobs:     jobs,
		users:    users,
		auth:     authSvc,
		push:     pushMgr,
		loginSem: make(chan struct{}, cfg.MaxLoginSessions),
		mux:      http.NewServeMux(),
	}
	s.registerRoutes()
	s.startJanitor(ctx)
	return s, nil
}

func (s *Server) startJanitor(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.sessions.CleanupExpired()
				s.jobs.CleanupExpired()
			}
		}
	}()
}

// Handler returns the root HTTP handler with security headers and app auth middleware.
func (s *Server) Handler() http.Handler {
	inner := s.auth.Middleware(s.mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self'; script-src 'self'; worker-src 'self'; manifest-src 'self'; connect-src 'self' ws: wss:; base-uri 'self'; frame-ancestors 'none'")
		inner.ServeHTTP(w, r)
	})
}

func (s *Server) effectiveSessionID(w http.ResponseWriter, r *http.Request) string {
	if p := principalFrom(r); p != nil && !p.Anonymous && p.Name != "" {
		sum := sha256.Sum256([]byte("hudl-user:" + strings.ToLower(p.Name)))
		return hex.EncodeToString(sum[:])
	}
	return s.sessions.EnsureSession(w, r)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /api/config", s.handleConfig)
	s.mux.HandleFunc("GET /api/session", s.handleSession)
	s.mux.HandleFunc("POST /api/unlock", s.handleUnlock)
	s.mux.HandleFunc("POST /api/access", s.handleUnlock)

	// App-level account authentication (users.txt + Google OAuth2 PKCE)
	s.mux.HandleFunc("POST /api/login", s.auth.handlePasswordLogin)
	s.mux.HandleFunc("POST /api/logout", s.auth.handleAppLogout)
	s.mux.HandleFunc("GET /auth/google/start", s.auth.handleGoogleStart)
	s.mux.HandleFunc("GET /auth/google/callback", s.auth.handleGoogleCallback)

	// Protected API endpoints (zero-friction no-op when AccessCode == "")
	s.mux.Handle("GET /api/auth/status", s.requireAccess(http.HandlerFunc(s.handleAuthStatus)))
	s.mux.Handle("POST /api/auth/logout", s.requireAccess(http.HandlerFunc(s.handleAuthLogout)))
	s.mux.Handle("GET /api/auth/stream", s.requireAccess(http.HandlerFunc(s.handleAuthStream)))

	s.mux.Handle("POST /api/inspect", s.requireAccess(http.HandlerFunc(s.handleInspect)))
	s.mux.Handle("POST /api/export", s.requireAccess(http.HandlerFunc(s.handleExport)))
	s.mux.Handle("GET /api/jobs/{id}/events", s.requireAccess(http.HandlerFunc(s.handleJobEvents)))
	s.mux.Handle("POST /api/jobs/{id}/cancel", s.requireAccess(http.HandlerFunc(s.handleJobCancel)))
	s.mux.Handle("GET /api/jobs/{id}/download", s.requireAccess(http.HandlerFunc(s.handleJobDownload)))

	// Web Push (VAPID) notification endpoints for PWA background notifications
	s.mux.Handle("GET /api/push/key", s.requireAccess(http.HandlerFunc(s.handlePushKey)))
	s.mux.Handle("POST /api/push/subscribe", s.requireAccess(http.HandlerFunc(s.handlePushSubscribe)))
	s.mux.Handle("POST /api/push/unsubscribe", s.requireAccess(http.HandlerFunc(s.handlePushUnsubscribe)))

	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	assets := buildStaticAssets(sub)
	rawIndexHTML := ""
	if idx, ok := assets["/index.html"]; ok {
		rawIndexHTML = string(idx.raw)
	}
	var preRenderedIndex *cachedAsset
	if base := strings.TrimRight(strings.TrimSpace(s.cfg.BaseURL), "/"); base != "" && rawIndexHTML != "" {
		preRenderedIndex = makeCachedAsset("index.html", []byte(strings.ReplaceAll(rawIndexHTML, "{{BASE_URL}}", base)))
	}

	s.mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			s.sessions.EnsureSession(w, r)
			if preRenderedIndex != nil {
				serveCachedAsset(w, r, preRenderedIndex)
				return
			}
			rendered := makeCachedAsset("index.html", []byte(strings.ReplaceAll(rawIndexHTML, "{{BASE_URL}}", s.publicBaseURL(r))))
			serveCachedAsset(w, r, rendered)
			return
		}
		a, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/sw.js" {
			w.Header().Set("Service-Worker-Allowed", "/")
		}
		serveCachedAsset(w, r, a)
	})
}

func (s *Server) publicBaseURL(r *http.Request) string {
	if base := strings.TrimRight(strings.TrimSpace(s.cfg.BaseURL), "/"); base != "" {
		return base
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

func (s *Server) requireAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.auth.Enabled() {
			if principalFrom(r) == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"error": "Sign-in required",
					"code":  "LOGIN_REQUIRED",
				})
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if s.cfg.AccessCode == "" || s.hasValidAccess(r) {
			next.ServeHTTP(w, r)
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": "Access passcode required",
			"code":  "PASSCODE_REQUIRED",
		})
	})
}

func (s *Server) accessToken() string {
	mac := hmac.New(sha256.New, []byte("hudlexporter-access-v1"))
	mac.Write([]byte(s.cfg.AccessCode))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) hasValidAccess(r *http.Request) bool {
	if s.cfg.AccessCode == "" {
		return true
	}
	if hdr := r.Header.Get("X-Access-Code"); hdr != "" {
		if subtle.ConstantTimeCompare([]byte(hdr), []byte(s.cfg.AccessCode)) == 1 {
			return true
		}
	}
	if c, err := r.Cookie(accessCookieName); err == nil {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.accessToken())) == 1 {
			return true
		}
	}
	return false
}

func (s *Server) hudlSessionPayload(sid string) map[string]any {
	ok, meta := s.sessions.SessionStatus(sid)
	payload := map[string]any{"authenticated": ok}
	if meta != nil && !meta.LoggedInAt.IsZero() {
		payload["logged_in_at"] = meta.LoggedInAt.Format(time.RFC3339)
	}
	return payload
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	_, cliErr := exec.LookPath(s.cfg.CLIBin)
	if cliErr != nil {
		if _, statErr := os.Stat(s.cfg.CLIBin); statErr == nil {
			cliErr = nil
		}
	}
	bInfo, bErr := browser.DetectBrowser(s.cfg.BrowserPath)
	ffmpegPath, fErr := browser.DetectFFmpeg()

	ok := cliErr == nil && bErr == nil && fErr == nil
	status := http.StatusOK
	if !ok {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, map[string]any{
		"ok":             ok,
		"version":        cli.Version,
		"cli":            s.cfg.CLIBin,
		"browser":        bInfo.Name,
		"ffmpeg":         ffmpegPath != "",
		"max_concurrent": s.cfg.MaxConcurrent,
	})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)
	authEnabled := s.auth.Enabled()
	principal := principalFrom(r)
	passcodeRequired := !authEnabled && s.cfg.AccessCode != ""

	accessGranted := true
	if authEnabled {
		accessGranted = principal != nil
	} else if passcodeRequired {
		accessGranted = s.hasValidAccess(r)
	}

	hudlAuth := false
	var loggedInAt string
	if accessGranted {
		ok, meta := s.sessions.SessionStatus(sid)
		hudlAuth = ok
		if meta != nil && !meta.LoggedInAt.IsZero() {
			loggedInAt = meta.LoggedInAt.Format(time.RFC3339)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"version":           cli.Version,
		"auth_enabled":      authEnabled,
		"auth_required":     authEnabled && principal == nil,
		"google_enabled":    authEnabled && s.auth.GoogleEnabled(),
		"password_enabled":  authEnabled && s.auth.PasswordLoginEnabled(),
		"user":              principal,
		"passcode_required": passcodeRequired,
		"access_granted":    accessGranted,
		"hudl_signed_in":    hudlAuth,
		"logged_in_at":      loggedInAt,
		"max_concurrent":    s.cfg.MaxConcurrent,
	})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)
	authEnabled := s.auth.Enabled()
	principal := principalFrom(r)
	passcodeRequired := !authEnabled && s.cfg.AccessCode != ""

	unlocked := true
	if authEnabled {
		unlocked = principal != nil
	} else if passcodeRequired {
		unlocked = s.hasValidAccess(r)
	}

	resp := map[string]any{
		"version":           cli.Version,
		"auth_enabled":      authEnabled,
		"auth_required":     authEnabled && principal == nil,
		"google_enabled":    authEnabled && s.auth.GoogleEnabled(),
		"password_enabled":  authEnabled && s.auth.PasswordLoginEnabled(),
		"user":              principal,
		"passcode_required": passcodeRequired,
		"unlocked":          unlocked,
		"max_concurrent":    s.cfg.MaxConcurrent,
	}
	if unlocked {
		resp["hudl_session"] = s.hudlSessionPayload(sid)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AccessCode == "" {
		writeJSON(w, http.StatusOK, map[string]any{"unlocked": true})
		return
	}
	var body struct {
		Passcode string `json:"passcode"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	if subtle.ConstantTimeCompare([]byte(body.Passcode), []byte(s.cfg.AccessCode)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Incorrect passcode"})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     accessCookieName,
		Value:    s.accessToken(),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		MaxAge:   int((7 * 24 * time.Hour).Seconds()),
	})
	sid := s.sessions.EnsureSession(w, r)
	writeJSON(w, http.StatusOK, map[string]any{
		"unlocked":     true,
		"hudl_session": s.hudlSessionPayload(sid),
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)
	writeJSON(w, http.StatusOK, s.hudlSessionPayload(sid))
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)
	if err := s.sessions.ClearSession(sid); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
}

func (s *Server) handleInspect(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid request"})
		return
	}
	if strings.TrimSpace(body.URL) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Please paste a Hudl URL"})
		return
	}

	entry, err := s.jobs.Inspect(r.Context(), sid, body.URL)
	if err != nil {
		if errors.Is(err, hudl.ErrAuthRequired) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "Please sign in to your Hudl account to access this video.",
				"code":  "AUTH_REQUIRED",
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	if s.push != nil {
		title := strings.TrimSpace(entry.Result.Title)
		if title == "" {
			title = "Hudl Video"
		}
		n := len(entry.Result.Clips)
		clipWord := "clips"
		if n == 1 {
			clipWord = "clip"
		}
		s.push.NotifySession(sid, PushNotification{
			Title: "Clips ready",
			Body:  fmt.Sprintf("%s — %d %s found", title, n, clipWord),
			Tag:   "hx-inspect-" + entry.ID,
			URL:   "/",
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"inspect_id": entry.ID,
		"title":      entry.Result.Title,
		"url_type":   entry.Result.URLType,
		"clips":      entry.Result.Clips,
	})
}

func (s *Server) handlePushKey(w http.ResponseWriter, r *http.Request) {
	if s.push == nil || s.push.PublicKey() == "" {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":    true,
		"public_key": s.push.PublicKey(),
	})
}

func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	if s.push == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Push notifications unavailable"})
		return
	}
	sid := s.effectiveSessionID(w, r)
	var sub PushSubscription
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&sub); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid push subscription"})
		return
	}
	if err := s.push.Subscribe(sid, sub); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscribed": true})
}

func (s *Server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	if s.push == nil {
		writeJSON(w, http.StatusOK, map[string]any{"subscribed": false})
		return
	}
	sid := s.effectiveSessionID(w, r)
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body)
	s.push.Unsubscribe(sid, body.Endpoint)
	writeJSON(w, http.StatusOK, map[string]any{"subscribed": false})
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)
	var req ExportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid export request"})
		return
	}
	if strings.TrimSpace(req.InspectID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Missing inspect_id"})
		return
	}

	job, err := s.jobs.StartExport(sid, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id": job.ID,
		"status": job.Status,
	})
}

func (s *Server) handleJobEvents(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)
	jobID := r.PathValue("id")
	job, ok := s.jobs.GetJob(sid, jobID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Job not found"})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	sendSSE := func(ev progress.Event) bool {
		data, err := json.Marshal(ev)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	hist, ch, unsub := job.subscribe()
	defer unsub()

	for _, ev := range hist {
		if !sendSSE(ev) {
			return
		}
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			if !sendSSE(ev) {
				return
			}
		}
	}
}

func (s *Server) handleJobCancel(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)
	jobID := r.PathValue("id")
	if !s.jobs.CancelJob(sid, jobID) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Job not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
}

func (s *Server) handleJobDownload(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)
	jobID := r.PathValue("id")
	job, ok := s.jobs.GetJob(sid, jobID)
	if !ok {
		http.Error(w, "Export not found or expired", http.StatusNotFound)
		return
	}

	job.mu.Lock()
	status := job.Status
	outPath := job.OutputPath
	filename := job.Filename
	job.mu.Unlock()

	if status != "ready" || outPath == "" {
		http.Error(w, "Export is not ready yet", http.StatusConflict)
		return
	}

	f, err := os.Open(outPath)
	if err != nil {
		http.Error(w, "Export file expired", http.StatusGone)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		http.Error(w, "Failed to read export file", http.StatusInternalServerError)
		return
	}

	contentType := "video/mp4"
	if strings.HasSuffix(strings.ToLower(filename), ".zip") {
		contentType = "application/zip"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	w.Header().Set("Cache-Control", "no-store")

	http.ServeContent(w, r, filename, info.ModTime(), f)
}

func detectCLIBinary() string {
	if envBin := strings.TrimSpace(os.Getenv("HUDLEXPORTER_BIN")); envBin != "" {
		return envBin
	}
	if exe, err := os.Executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(exe), "hudlexporter")
		if info, err := os.Stat(sibling); err == nil && !info.IsDir() {
			return sibling
		}
	}
	if found, err := exec.LookPath("hudlexporter"); err == nil {
		return found
	}
	return "hudlexporter"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
