package web

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/proto"

	"github.com/morellonet/hudlexporter/internal/browser"
)

func TestPWAManifestIconsServiceWorkerAndPushAPI(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	usersPath := filepath.Join(t.TempDir(), "users.txt")
	if err := os.WriteFile(usersPath, []byte("coach testpass\n"), 0o600); err != nil {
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

	// 1. /manifest.webmanifest must be publicly accessible (200) and valid JSON with standalone + icons
	manRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(manRec, httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil))
	if manRec.Code != http.StatusOK {
		t.Fatalf("GET /manifest.webmanifest = %d, want 200", manRec.Code)
	}
	if ct := manRec.Header().Get("Content-Type"); !strings.Contains(ct, "application/manifest+json") {
		t.Fatalf("manifest Content-Type = %q, want application/manifest+json", ct)
	}
	var manifest struct {
		Name        string `json:"name"`
		ShortName   string `json:"short_name"`
		Display     string `json:"display"`
		StartURL    string `json:"start_url"`
		Orientation string `json:"orientation"`
		Icons       []struct {
			Src     string `json:"src"`
			Sizes   string `json:"sizes"`
			Type    string `json:"type"`
			Purpose string `json:"purpose"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(manRec.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("parse manifest JSON: %v", err)
	}
	if manifest.Display != "standalone" || manifest.StartURL != "/" || len(manifest.Icons) < 4 {
		t.Fatalf("unexpected manifest fields: %+v", manifest)
	}

	// 2. Verify every PWA icon PNG is publicly accessible, un-gzipped, and exact dimensions
	iconExpect := map[string][2]int{
		"/apple-touch-icon.png":  {180, 180},
		"/icon-192.png":          {192, 192},
		"/icon-512.png":          {512, 512},
		"/icon-maskable-192.png": {192, 192},
		"/icon-maskable-512.png": {512, 512},
	}
	for path, dims := range iconExpect {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, rec.Code)
		}
		if ce := rec.Header().Get("Content-Encoding"); ce != "" {
			t.Fatalf("GET %s must not be gzipped, got %q", path, ce)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		if cfg.Width != dims[0] || cfg.Height != dims[1] {
			t.Fatalf("%s dimensions = %dx%d, want %dx%d", path, cfg.Width, cfg.Height, dims[0], dims[1])
		}
	}

	// 3. /sw.js must be publicly accessible, no-cache, scope=/, and handle push + notificationclick
	swRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(swRec, httptest.NewRequest(http.MethodGet, "/sw.js", nil))
	if swRec.Code != http.StatusOK {
		t.Fatalf("GET /sw.js = %d, want 200", swRec.Code)
	}
	if cc := swRec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("/sw.js Cache-Control = %q, want no-cache", cc)
	}
	if swa := swRec.Header().Get("Service-Worker-Allowed"); swa != "/" {
		t.Fatalf("/sw.js Service-Worker-Allowed = %q, want /", swa)
	}
	swBody := swRec.Body.String()
	for _, want := range []string{"addEventListener('push'", "addEventListener('notificationclick'", "/api/", "/auth/"} {
		if !strings.Contains(swBody, want) {
			t.Errorf("/sw.js missing %q", want)
		}
	}

	// 4. Push API endpoints enforce auth (401 unauthenticated), then succeed after login
	unauthKey := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unauthKey, httptest.NewRequest(http.MethodGet, "/api/push/key", nil))
	if unauthKey.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/push/key = %d, want 401", unauthKey.Code)
	}

	loginRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(loginRec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"name":"coach","password":"testpass"}`)))
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	cookies := loginRec.Result().Cookies()

	keyReq := httptest.NewRequest(http.MethodGet, "/api/push/key", nil)
	for _, c := range cookies {
		keyReq.AddCookie(c)
	}
	keyRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(keyRec, keyReq)
	if keyRec.Code != http.StatusOK {
		t.Fatalf("GET /api/push/key = %d, want 200", keyRec.Code)
	}
	var keyResp struct {
		Enabled   bool   `json:"enabled"`
		PublicKey string `json:"public_key"`
	}
	if err := json.Unmarshal(keyRec.Body.Bytes(), &keyResp); err != nil || !keyResp.Enabled {
		t.Fatalf("unexpected /api/push/key response: %s", keyRec.Body.String())
	}
	rawPub, err := base64.RawURLEncoding.DecodeString(keyResp.PublicKey)
	if err != nil || len(rawPub) != 65 || rawPub[0] != 0x04 {
		t.Fatalf("invalid VAPID public key length %d (err=%v)", len(rawPub), err)
	}

	// Subscribe and unsubscribe cleanly
	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	authSec := make([]byte, 16)
	_, _ = rand.Read(authSec)
	subBody, _ := json.Marshal(map[string]any{
		"endpoint": "https://web.push.apple.com/test-sub",
		"keys": map[string]string{
			"p256dh": base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
			"auth":   base64.RawURLEncoding.EncodeToString(authSec),
		},
	})
	subReq := httptest.NewRequest(http.MethodPost, "/api/push/subscribe", bytes.NewReader(subBody))
	for _, c := range cookies {
		subReq.AddCookie(c)
	}
	subRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK {
		t.Fatalf("POST /api/push/subscribe = %d (%s)", subRec.Code, subRec.Body.String())
	}

	unsubReq := httptest.NewRequest(http.MethodPost, "/api/push/unsubscribe", strings.NewReader(`{"endpoint":"https://web.push.apple.com/test-sub"}`))
	for _, c := range cookies {
		unsubReq.AddCookie(c)
	}
	unsubRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unsubRec, unsubReq)
	if unsubRec.Code != http.StatusOK {
		t.Fatalf("POST /api/push/unsubscribe = %d", unsubRec.Code)
	}
}

func TestPWAInstallDismissPersistenceRealBrowser(t *testing.T) {
	bInfo, err := browser.DetectBrowser("")
	if err != nil || bInfo.Path == "" {
		t.Skipf("no local Chromium-based browser installed; skipping real-browser PWA test: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	srv, err := NewServer(ctx, Config{
		DataDir: t.TempDir(),
		TmpDir:  t.TempDir(),
		CLIBin:  "/bin/echo",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	profileDir, err := os.MkdirTemp("", "hudlexporter-pwa-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for i := 0; i < 5; i++ {
			if os.RemoveAll(profileDir) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()

	sess, err := browser.Launch(ctx, browser.LaunchOptions{
		Headless:    true,
		BrowserPath: bInfo.Path,
		ProfileDir:  profileDir,
		NoSandbox:   true,
	})
	if err != nil {
		t.Fatalf("launch browser: %v", err)
	}
	defer sess.Close()

	page, err := sess.Browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		t.Fatalf("open page: %v", err)
	}
	// Emulate iOS Safari so the iOS install reminder banner renders immediately on first load.
	if err := (proto.EmulationSetUserAgentOverride{
		UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1",
	}).Call(page); err != nil {
		t.Fatalf("set iOS UA: %v", err)
	}
	if err := page.Navigate(ts.URL + "/"); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	if err := page.WaitLoad(); err != nil {
		t.Fatalf("wait load: %v", err)
	}

	// Verify manifest link exists and install banner is visible on first visit
	visible, err := page.Eval(`() => !document.getElementById('install-banner').hidden`)
	if err != nil || !visible.Value.Bool() {
		t.Fatalf("expected #install-banner visible on first iOS Safari visit (err=%v)", err)
	}

	// Click dismiss and verify banner hides and persists in localStorage
	if _, err := page.Eval(`() => document.getElementById('btn-dismiss-install').click()`); err != nil {
		t.Fatal(err)
	}
	persisted, err := page.Eval(`() => document.getElementById('install-banner').hidden && localStorage.getItem('hx_install_dismissed') === '1'`)
	if err != nil || !persisted.Value.Bool() {
		t.Fatalf("expected #install-banner hidden and persisted after dismiss")
	}

	// Reload page and confirm banner NEVER returns
	if err := page.Reload(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if err := page.WaitLoad(); err != nil {
		t.Fatalf("wait load after reload: %v", err)
	}
	stillHidden, err := page.Eval(`() => document.getElementById('install-banner').hidden`)
	if err != nil || !stillHidden.Value.Bool() {
		t.Fatalf("install banner reappeared after reload!")
	}
}
