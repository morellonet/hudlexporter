package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseUsersFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "users.txt")
	content := `# comment line
coach1                   pa#ss123        rw   # inline comment
coach2                   otherpass       ro
coach@example.com        google          rw
oldcoach                 oldpass         rw   disabled
offcoach                 offpass         rw   off
#commented@example.com   google          rw
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	set, err := parseUsersFile(path)
	if err != nil {
		t.Fatalf("parseUsersFile: %v", err)
	}
	if len(set.byName) != 3 {
		t.Fatalf("expected 3 active users, got %d", len(set.byName))
	}
	if u := set.lookup("coach1"); u == nil || u.Secret != "pa#ss123" || u.Role != "rw" || u.Google {
		t.Fatalf("unexpected coach1: %+v", u)
	}
	if u := set.lookup("COACH@EXAMPLE.COM"); u == nil || !u.Google || u.Role != "rw" {
		t.Fatalf("unexpected google user: %+v", u)
	}
	if set.lookup("oldcoach") != nil || set.lookup("offcoach") != nil {
		t.Fatalf("disabled users must not be loaded")
	}
}

func TestPasswordLoginAndGoogleOAuthFlow(t *testing.T) {
	dir := t.TempDir()
	usersPath := filepath.Join(dir, "users.txt")
	if err := os.WriteFile(usersPath, []byte(`
coach                    s3cret-pass     rw
coach@example.com        google          rw
`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Mock Google token endpoint returning an ID token with matching nonce.
	var capturedNonce string
	mockGoogle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		email := "coach@example.com"
		if r.FormValue("code") == "unlisted-code" {
			email = "stranger@example.com"
		}
		claims := googleIDClaims{
			Iss:           "https://accounts.google.com",
			Aud:           "test-client-id",
			Exp:           time.Now().Add(time.Hour).Unix(),
			Nonce:         capturedNonce,
			Email:         email,
			EmailVerified: true,
		}
		payload, _ := json.Marshal(claims)
		idToken := "eyJhbGciOiJSUzI1NiJ9." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": idToken})
	}))
	defer mockGoogle.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := NewServer(ctx, Config{
		DataDir:            t.TempDir(),
		TmpDir:             t.TempDir(),
		CLIBin:             "/bin/echo",
		UsersFile:          usersPath,
		SessionKey:         "test-session-key-32bytes-minimum!!",
		BaseURL:            "https://hudl.example.com",
		GoogleClientID:     "test-client-id",
		GoogleClientSecret: "test-client-secret",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	srv.auth.googleTokenURL = mockGoogle.URL

	// 1. Unauthenticated /api/inspect must fail with LOGIN_REQUIRED
	unauth := httptest.NewRequest(http.MethodPost, "/api/inspect", strings.NewReader(`{"url":"https://www.hudl.com/video/1"}`))
	unauthRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unauthRec, unauth)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when users.txt active and not signed in, got %d", unauthRec.Code)
	}

	// 2. Manual password login works and sets hx_session cookie
	pwReq := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"name":"coach","password":"s3cret-pass"}`))
	pwRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(pwRec, pwReq)
	if pwRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid password login, got %d (%s)", pwRec.Code, pwRec.Body.String())
	}

	// 3. Google OAuth start sets hx_oauth cookie and redirects to accounts.google.com
	startReq := httptest.NewRequest(http.MethodGet, "/auth/google/start", nil)
	startRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusFound {
		t.Fatalf("expected 302 from /auth/google/start, got %d", startRec.Code)
	}
	loc, _ := url.Parse(startRec.Header().Get("Location"))
	stateVal := loc.Query().Get("state")
	capturedNonce = loc.Query().Get("nonce")
	oauthCookies := startRec.Result().Cookies()

	// 4. Google callback with listed email succeeds and sets hx_session
	cbReq := httptest.NewRequest(http.MethodGet, "/auth/google/callback?state="+url.QueryEscape(stateVal)+"&code=good-code", nil)
	for _, c := range oauthCookies {
		cbReq.AddCookie(c)
	}
	cbRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusFound || cbRec.Header().Get("Location") != "/" {
		t.Fatalf("expected redirect to /, got %d -> %s", cbRec.Code, cbRec.Header().Get("Location"))
	}

	var sessionCookieFound bool
	for _, c := range cbRec.Result().Cookies() {
		if c.Name == appSessionCookie && c.Value != "" {
			sessionCookieFound = true
		}
	}
	if !sessionCookieFound {
		t.Fatalf("expected hx_session cookie after Google OAuth callback")
	}

	// 5. Google callback with unlisted email is rejected with notallowed
	cbBad := httptest.NewRequest(http.MethodGet, "/auth/google/callback?state="+url.QueryEscape(stateVal)+"&code=unlisted-code", nil)
	for _, c := range oauthCookies {
		cbBad.AddCookie(c)
	}
	cbBadRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(cbBadRec, cbBad)
	if !strings.Contains(cbBadRec.Header().Get("Location"), "auth_error=notallowed") {
		t.Fatalf("expected notallowed redirect for unlisted google user, got %s", cbBadRec.Header().Get("Location"))
	}
}
