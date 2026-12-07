package web

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenAccessNoPasscodeFriction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := NewServer(ctx, Config{
		DataDir:       t.TempDir(),
		TmpDir:        t.TempDir(),
		CLIBin:        "/bin/echo",
		AccessCode:    "", // Default: off
		MaxConcurrent: 2,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["passcode_required"] != false || body["access_granted"] != true {
		t.Fatalf("unexpected open-access session response: %+v", body)
	}
	if len(rec.Result().Cookies()) == 0 {
		t.Fatalf("expected isolated session cookie to be set")
	}
}

func TestOptionalPasscodeGate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := NewServer(ctx, Config{
		DataDir:       t.TempDir(),
		TmpDir:        t.TempDir(),
		CLIBin:        "/bin/echo",
		AccessCode:    "coach2026",
		MaxConcurrent: 2,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// Unauthenticated inspect should be rejected with PASSCODE_REQUIRED
	req := httptest.NewRequest(http.MethodPost, "/api/inspect", strings.NewReader(`{"url":"https://www.hudl.com/video/1"}`))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without passcode, got %d", rec.Code)
	}

	// Wrong passcode fails
	bad := httptest.NewRequest(http.MethodPost, "/api/access", strings.NewReader(`{"passcode":"wrong"}`))
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, bad)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong passcode, got %d", badRec.Code)
	}

	// Correct passcode sets signed HttpOnly cookie
	good := httptest.NewRequest(http.MethodPost, "/api/access", strings.NewReader(`{"passcode":"coach2026"}`))
	goodRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(goodRec, good)
	if goodRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on right passcode, got %d", goodRec.Code)
	}
	cookies := goodRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected access cookie to be set")
	}

	// Session now reports access_granted == true
	sessReq := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	for _, c := range cookies {
		sessReq.AddCookie(c)
	}
	sessRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(sessRec, sessReq)
	var body map[string]any
	_ = json.Unmarshal(sessRec.Body.Bytes(), &body)
	if body["access_granted"] != true {
		t.Fatalf("expected access_granted=true after unlock, got %+v", body)
	}
}

func TestPerUserJobIsolation(t *testing.T) {
	sm, err := NewSessionManager(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	jm, err := NewJobManager("/bin/echo", t.TempDir(), "", 2, time.Hour, sm)
	if err != nil {
		t.Fatal(err)
	}

	sidA := generateRandomHex(32)
	sidB := generateRandomHex(32)
	jm.jobs["job1"] = &Job{ID: "job1", SessionID: sidA, Status: "ready"}

	if _, ok := jm.GetJob(sidA, "job1"); !ok {
		t.Fatalf("owner session should access its own job")
	}
	if _, ok := jm.GetJob(sidB, "job1"); ok {
		t.Fatalf("other user session must NOT access another user's job")
	}
}

func TestCreateStoreZip(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "clip1.mp4")
	f2 := filepath.Join(dir, "clip2.mp4")
	_ = os.WriteFile(f1, []byte("mp4-one"), 0o644)
	_ = os.WriteFile(f2, []byte("mp4-two"), 0o644)

	zipPath := filepath.Join(dir, "bundle.zip")
	if err := createStoreZip(zipPath, []string{f1, f2}); err != nil {
		t.Fatalf("createStoreZip: %v", err)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close()

	if len(zr.File) != 2 {
		t.Fatalf("expected 2 files in zip, got %d", len(zr.File))
	}
	for _, zf := range zr.File {
		if zf.Method != zip.Store {
			t.Errorf("expected zip.Store (no compression), got method %d", zf.Method)
		}
	}
	var buf bytes.Buffer
	rc, _ := zr.File[0].Open()
	_, _ = buf.ReadFrom(rc)
	rc.Close()
	if buf.String() != "mp4-one" {
		t.Errorf("unexpected first file contents: %q", buf.String())
	}
}

func TestStaticAssetCompressionETagAndHTML5(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := NewServer(ctx, Config{
		DataDir: t.TempDir(),
		TmpDir:  t.TempDir(),
		CLIBin:  "/bin/echo",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// Plain GET / returns valid HTML5 with GitHub link, viewport-fit=cover, and ETag
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /: expected 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<!doctype html>",
		`viewport-fit=cover`,
		`https://github.com/morellonet/hudlexporter`,
		`<footer`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET / missing %q", want)
		}
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("GET / missing ETag header")
	}

	// Conditional GET with matching ETag returns 304 Not Modified
	req304 := httptest.NewRequest(http.MethodGet, "/", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rec304.Code)
	}

	// Gzip-capable client receives pre-compressed CSS
	reqGz := httptest.NewRequest(http.MethodGet, "/styles.css", nil)
	reqGz.Header.Set("Accept-Encoding", "gzip")
	recGz := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recGz, reqGz)
	if recGz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding on /styles.css, got %q", recGz.Header().Get("Content-Encoding"))
	}
}

func TestSocialShareCardMetadataAndAssets(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Enable users.txt auth to prove link-preview crawlers (iMessage, WhatsApp, X, Slack, Teams)
	// can still fetch HTML meta tags and OG images without authentication.
	usersPath := filepath.Join(t.TempDir(), "users.txt")
	if err := os.WriteFile(usersPath, []byte("coach@example.com google rw\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	srv, err := NewServer(ctx, Config{
		DataDir:    t.TempDir(),
		TmpDir:     t.TempDir(),
		CLIBin:     "/bin/echo",
		UsersFile:  usersPath,
		SessionKey: "test-session-key-32bytes-minimum!!",
		BaseURL:    "https://hudl.example.com",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// 1. Verify Open Graph, X/Twitter Card, canonical, and Apple touch icon tags use absolute BASE_URL
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / expected 200 for unauthenticated crawler, got %d", rec.Code)
	}
	html := rec.Body.String()
	if strings.Contains(html, "{{BASE_URL}}") {
		t.Fatalf("unresolved {{BASE_URL}} template token remained in HTML")
	}
	for _, want := range []string{
		`<link rel="canonical" href="https://hudl.example.com/">`,
		`<link rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png">`,
		`<meta property="og:type" content="website">`,
		`<meta property="og:site_name" content="hudlexporter">`,
		`<meta property="og:url" content="https://hudl.example.com/">`,
		`<meta property="og:title" content="hudlexporter — Export Hudl Games &amp; Clips">`,
		`<meta property="og:description" content="`,
		`<meta property="og:image" content="https://hudl.example.com/og-image.png">`,
		`<meta property="og:image:type" content="image/png">`,
		`<meta property="og:image:width" content="1200">`,
		`<meta property="og:image:height" content="630">`,
		`<meta property="og:image:alt" content="`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`<meta name="twitter:title" content="hudlexporter — Export Hudl Games &amp; Clips">`,
		`<meta name="twitter:description" content="`,
		`<meta name="twitter:image" content="https://hudl.example.com/og-image.png">`,
		`<meta name="twitter:image:alt" content="`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("GET / missing share card tag: %s", want)
		}
	}

	// 2. Verify /og-image.png is publicly accessible, valid 1200x630 PNG, < 300 KiB (WhatsApp cap), not gzipped
	imgReq := httptest.NewRequest(http.MethodGet, "/og-image.png", nil)
	imgReq.Header.Set("Accept-Encoding", "gzip")
	imgRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(imgRec, imgReq)
	if imgRec.Code != http.StatusOK {
		t.Fatalf("GET /og-image.png expected 200, got %d", imgRec.Code)
	}
	if ct := imgRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
		t.Fatalf("GET /og-image.png Content-Type = %q, want image/png", ct)
	}
	if ce := imgRec.Header().Get("Content-Encoding"); ce != "" {
		t.Fatalf("GET /og-image.png must not be gzip-encoded, got %q", ce)
	}
	if imgRec.Body.Len() > 300*1024 {
		t.Fatalf("og-image.png size %d bytes exceeds WhatsApp 300 KiB preview limit", imgRec.Body.Len())
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(imgRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode og-image.png: %v", err)
	}
	if cfg.Width != 1200 || cfg.Height != 630 {
		t.Fatalf("og-image.png dimensions = %dx%d, want 1200x630", cfg.Width, cfg.Height)
	}

	// 3. Verify /apple-touch-icon.png is publicly accessible, valid 180x180 PNG
	iconRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(iconRec, httptest.NewRequest(http.MethodGet, "/apple-touch-icon.png", nil))
	if iconRec.Code != http.StatusOK {
		t.Fatalf("GET /apple-touch-icon.png expected 200, got %d", iconRec.Code)
	}
	iconCfg, err := png.DecodeConfig(bytes.NewReader(iconRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode apple-touch-icon.png: %v", err)
	}
	if iconCfg.Width != 180 || iconCfg.Height != 180 {
		t.Fatalf("apple-touch-icon.png dimensions = %dx%d, want 180x180", iconCfg.Width, iconCfg.Height)
	}

	// 4. Verify dynamic origin resolution when BASE_URL is unset (uses X-Forwarded-Proto + Host)
	srvNoBase, err := NewServer(ctx, Config{
		DataDir: t.TempDir(),
		TmpDir:  t.TempDir(),
		CLIBin:  "/bin/echo",
	})
	if err != nil {
		t.Fatalf("NewServer (no BASE_URL): %v", err)
	}
	dynReq := httptest.NewRequest(http.MethodGet, "/", nil)
	dynReq.Host = "film.team.org"
	dynReq.Header.Set("X-Forwarded-Proto", "https")
	dynRec := httptest.NewRecorder()
	srvNoBase.Handler().ServeHTTP(dynRec, dynReq)
	if !strings.Contains(dynRec.Body.String(), `<meta property="og:image" content="https://film.team.org/og-image.png">`) {
		t.Fatalf("expected dynamic absolute og:image URL from X-Forwarded-Proto + Host")
	}
}
