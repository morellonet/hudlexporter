package web

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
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
