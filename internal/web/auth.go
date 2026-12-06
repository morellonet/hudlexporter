package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	appSessionCookie      = "hx_session"
	googleOAuthCookie     = "hx_oauth"
	defaultGoogleTokenURL = "https://oauth2.googleapis.com/token"
	appSessionTTL         = 180 * 24 * time.Hour

	failsPerAddress = 10
	failsPerAccount = 20
)

// Principal describes the authenticated web application user.
type Principal struct {
	Name      string `json:"name"`
	Role      string `json:"role"` // rw | ro
	Via       string `json:"via"`  // password | google | anonymous
	Anonymous bool   `json:"anonymous"`
}

type authCtxKey int

const principalCtxKey authCtxKey = 0

func principalFrom(r *http.Request) *Principal {
	p, _ := r.Context().Value(principalCtxKey).(*Principal)
	return p
}

type appSessionClaims struct {
	User   string `json:"u"`
	Via    string `json:"v"`
	Secret string `json:"s"` // HMAC fingerprint of password so changing password revokes sessions
	Issued int64  `json:"i"`
	Exp    int64  `json:"e"`
}

type oauthState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Next     string `json:"next"`
	Exp      int64  `json:"exp"`
}

type loginLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{hits: make(map[string][]time.Time)}
}

func (l *loginLimiter) blocked(key string, limit int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := time.Now().Add(-15 * time.Minute)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	l.hits[key] = kept
	return len(kept) >= limit
}

func (l *loginLimiter) fail(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for _, k := range keys {
		l.hits[k] = append(l.hits[k], now)
	}
}

// AuthService manages users.txt authentication and Google OpenID Connect (PKCE) login.
type AuthService struct {
	users          *Users
	sessionKey     []byte
	baseURL        string
	googleID       string
	googleSecret   string
	secureCookies  bool
	trustedProxies []*net.IPNet
	limits         *loginLimiter
	googleTokenURL string // overridable in tests
}

// NewAuthService constructs an AuthService. If sessionKey is empty, a random per-boot key is generated.
func NewAuthService(cfg Config, users *Users) *AuthService {
	key := []byte(strings.TrimSpace(cfg.SessionKey))
	if len(key) == 0 {
		key = []byte(generateRandomHex(32))
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	secure := strings.HasPrefix(strings.ToLower(baseURL), "https://")
	proxies := cfg.TrustedProxies
	if proxies == "" {
		proxies = "172.16.0.0/12,10.89.0.0/24,127.0.0.0/8,::1/128"
	}

	return &AuthService{
		users:          users,
		sessionKey:     key,
		baseURL:        baseURL,
		googleID:       strings.TrimSpace(cfg.GoogleClientID),
		googleSecret:   strings.TrimSpace(cfg.GoogleClientSecret),
		secureCookies:  secure,
		trustedProxies: parseCIDRs(proxies),
		limits:         newLoginLimiter(),
		googleTokenURL: defaultGoogleTokenURL,
	}
}

func parseCIDRs(list string) []*net.IPNet {
	var out []*net.IPNet
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, n, err := net.ParseCIDR(item); err == nil {
			out = append(out, n)
		} else {
			log.Printf("auth: ignoring invalid TRUSTED_PROXIES entry %q", item)
		}
	}
	return out
}

func (a *AuthService) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" && net.ParseIP(ip) != nil {
		if peer := net.ParseIP(host); peer != nil {
			for _, n := range a.trustedProxies {
				if n.Contains(peer) {
					return ip
				}
			}
		}
	}
	return host
}

// Enabled reports whether users.txt account authentication is active.
func (a *AuthService) Enabled() bool {
	if a == nil || a.users == nil {
		return false
	}
	return a.users.current().fileExists
}

// GoogleEnabled reports whether Google OAuth credentials are configured.
func (a *AuthService) GoogleEnabled() bool {
	return a != nil && a.googleID != "" && a.googleSecret != ""
}

// PasswordLoginEnabled reports whether at least one password-based account exists in users.txt.
func (a *AuthService) PasswordLoginEnabled() bool {
	if a == nil || a.users == nil {
		return false
	}
	for _, u := range a.users.current().byName {
		if !u.oauthOnly() {
			return true
		}
	}
	return false
}

func (a *AuthService) sign(payload []byte) string {
	m := hmac.New(sha256.New, a.sessionKey)
	m.Write(payload)
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (a *AuthService) verify(token string) ([]byte, bool) {
	p, s, ok := strings.Cut(token, ".")
	if !ok {
		return nil, false
	}
	payload, err1 := base64.RawURLEncoding.DecodeString(p)
	sig, err2 := base64.RawURLEncoding.DecodeString(s)
	if err1 != nil || err2 != nil {
		return nil, false
	}
	m := hmac.New(sha256.New, a.sessionKey)
	m.Write(payload)
	return payload, hmac.Equal(sig, m.Sum(nil))
}

func (a *AuthService) fingerprint(u *UserEntry) string {
	m := hmac.New(sha256.New, a.sessionKey)
	m.Write([]byte("pw:" + u.Secret))
	return hex.EncodeToString(m.Sum(nil))[:12]
}

func (a *AuthService) isSecureRequest(r *http.Request) bool {
	return a.secureCookies || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (a *AuthService) setSessionCookie(w http.ResponseWriter, r *http.Request, u *UserEntry, via string) {
	now := time.Now()
	c := appSessionClaims{
		User:   u.Name,
		Via:    via,
		Secret: a.fingerprint(u),
		Issued: now.Unix(),
		Exp:    now.Add(appSessionTTL).Unix(),
	}
	b, _ := json.Marshal(c)
	http.SetCookie(w, &http.Cookie{
		Name:     appSessionCookie,
		Value:    a.sign(b),
		Path:     "/",
		Expires:  now.Add(appSessionTTL),
		HttpOnly: true,
		Secure:   a.isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *AuthService) clearCookie(w http.ResponseWriter, r *http.Request, name, path string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// Middleware resolves the caller's Principal from hx_session (or anonymous when allowed)
// and slides active sessions forward once per day.
func (a *AuthService) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		set := a.users.current()
		var p *Principal

		if set.fileExists {
			if c, err := r.Cookie(appSessionCookie); err == nil {
				if payload, ok := a.verify(c.Value); ok {
					var sc appSessionClaims
					if json.Unmarshal(payload, &sc) == nil && time.Now().Unix() < sc.Exp {
						if u := set.lookup(sc.User); u != nil && u.allowsVia(sc.Via) && (sc.Via != "password" || sc.Secret == a.fingerprint(u)) {
							p = &Principal{Name: u.Name, Role: u.Role, Via: sc.Via}
							if time.Since(time.Unix(sc.Issued, 0)) > 24*time.Hour {
								a.setSessionCookie(w, r, u, sc.Via)
							}
						}
					}
				}
				if p == nil {
					a.clearCookie(w, r, appSessionCookie, "/")
				}
			}
			if p == nil && set.anonymous {
				p = &Principal{Name: "Guest", Role: "ro", Via: "anonymous", Anonymous: true}
			}
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalCtxKey, p)))
	})
}

func (a *AuthService) handlePasswordLogin(w http.ResponseWriter, r *http.Request) {
	if !a.Enabled() {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Account login is not configured"})
		return
	}
	ip := a.clientIP(r)
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid request"})
		return
	}
	name := strings.TrimSpace(in.Name)
	acctKey := "account:" + strings.ToLower(name)
	if a.limits.blocked("ip:"+ip, failsPerAddress) || a.limits.blocked(acctKey, failsPerAccount) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Too many failed logins. Try again in 15 minutes."})
		return
	}

	u := a.users.current().lookup(name)
	if u == nil || u.oauthOnly() || subtle.ConstantTimeCompare([]byte(u.Secret), []byte(in.Password)) != 1 {
		a.limits.fail("ip:"+ip, acctKey)
		log.Printf("auth: failed password login for %q from %s", name, ip)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Wrong username or password."})
		return
	}

	a.setSessionCookie(w, r, u, "password")
	log.Printf("auth: %s logged in with password from %s", u.Name, ip)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"user": Principal{Name: u.Name, Role: u.Role, Via: "password"},
	})
}

func (a *AuthService) handleAppLogout(w http.ResponseWriter, r *http.Request) {
	a.clearCookie(w, r, appSessionCookie, "/")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Google OpenID Connect (Authorization Code + PKCE S256) ---

func (a *AuthService) googleRedirectURI(r *http.Request) string {
	if a.baseURL != "" {
		return a.baseURL + "/auth/google/callback"
	}
	scheme := "http"
	if a.isSecureRequest(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/auth/google/callback"
}

func randOAuthToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (a *AuthService) handleGoogleStart(w http.ResponseWriter, r *http.Request) {
	if !a.Enabled() || !a.GoogleEnabled() {
		http.NotFound(w, r)
		return
	}
	st := oauthState{
		State:    randOAuthToken(18),
		Nonce:    randOAuthToken(18),
		Verifier: randOAuthToken(48),
		Next:     safeNext(r.URL.Query().Get("next")),
		Exp:      time.Now().Add(10 * time.Minute).Unix(),
	}
	b, _ := json.Marshal(st)
	http.SetCookie(w, &http.Cookie{
		Name:     googleOAuthCookie,
		Value:    a.sign(b),
		Path:     "/auth/google",
		MaxAge:   600,
		HttpOnly: true,
		Secure:   a.isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})

	sum := sha256.Sum256([]byte(st.Verifier))
	q := url.Values{
		"client_id":             {a.googleID},
		"redirect_uri":          {a.googleRedirectURI(r)},
		"response_type":         {"code"},
		"scope":                 {"openid email profile"},
		"state":                 {st.State},
		"nonce":                 {st.Nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"prompt":                {"select_account"},
	}
	http.Redirect(w, r, "https://accounts.google.com/o/oauth2/v2/auth?"+q.Encode(), http.StatusFound)
}

func (a *AuthService) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	fail := func(code string, err error) {
		log.Printf("auth: google login failed (%s): %v", code, err)
		a.clearCookie(w, r, googleOAuthCookie, "/auth/google")
		http.Redirect(w, r, "/?auth_error="+url.QueryEscape(code), http.StatusFound)
	}
	if !a.Enabled() || !a.GoogleEnabled() {
		http.NotFound(w, r)
		return
	}

	c, err := r.Cookie(googleOAuthCookie)
	if err != nil {
		fail("expired", err)
		return
	}
	payload, ok := a.verify(c.Value)
	var st oauthState
	if !ok || json.Unmarshal(payload, &st) != nil || time.Now().Unix() > st.Exp {
		fail("expired", errors.New("bad or expired state cookie"))
		return
	}

	q := r.URL.Query()
	if q.Get("error") != "" {
		fail("cancelled", errors.New(q.Get("error")))
		return
	}
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(st.State)) != 1 {
		fail("expired", errors.New("state mismatch"))
		return
	}

	claims, err := a.exchangeGoogleCode(r.Context(), q.Get("code"), st.Verifier, a.googleRedirectURI(r))
	if err != nil {
		fail("google", err)
		return
	}
	if claims.Nonce != st.Nonce {
		fail("google", errors.New("nonce mismatch"))
		return
	}
	if !claims.EmailVerified || claims.Email == "" {
		fail("notallowed", fmt.Errorf("email %q is not verified", claims.Email))
		return
	}

	u := a.users.current().lookup(claims.Email)
	if u == nil || !u.Google {
		fail("notallowed", fmt.Errorf("%s is not listed as a google user in users.txt", claims.Email))
		return
	}

	a.clearCookie(w, r, googleOAuthCookie, "/auth/google")
	a.setSessionCookie(w, r, u, "google")
	log.Printf("auth: %s logged in with Google from %s", u.Name, a.clientIP(r))
	http.Redirect(w, r, st.Next, http.StatusFound)
}

type googleIDClaims struct {
	Iss           string `json:"iss"`
	Aud           string `json:"aud"`
	Exp           int64  `json:"exp"`
	Nonce         string `json:"nonce"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
}

func (a *AuthService) exchangeGoogleCode(ctx context.Context, code, verifier, redirectURI string) (*googleIDClaims, error) {
	if code == "" {
		return nil, errors.New("missing authorization code")
	}
	form := url.Values{
		"code":          {code},
		"client_id":     {a.googleID},
		"client_secret": {a.googleSecret},
		"redirect_uri":  {redirectURI},
		"grant_type":    {"authorization_code"},
		"code_verifier": {verifier},
	}

	tokenURL := a.googleTokenURL
	if tokenURL == "" {
		tokenURL = defaultGoogleTokenURL
	}

	tCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(tCtx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var tok struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
		Desc    string `json:"error_description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || tok.IDToken == "" {
		return nil, fmt.Errorf("token endpoint %d: %s %s", resp.StatusCode, tok.Error, tok.Desc)
	}

	parts := strings.Split(tok.IDToken, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed id_token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var cl googleIDClaims
	if err := json.Unmarshal(raw, &cl); err != nil {
		return nil, err
	}
	if cl.Iss != "https://accounts.google.com" && cl.Iss != "accounts.google.com" {
		return nil, fmt.Errorf("unexpected issuer %q", cl.Iss)
	}
	if cl.Aud != a.googleID {
		return nil, errors.New("audience mismatch")
	}
	if time.Now().Unix() > cl.Exp {
		return nil, errors.New("id_token expired")
	}
	return &cl, nil
}

func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, `/\`) {
		return "/"
	}
	return next
}
