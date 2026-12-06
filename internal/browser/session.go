package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/morellonet/hudlexporter/internal/config"
	"github.com/morellonet/hudlexporter/internal/ui"
)

const (
	HudlLoginURL = "https://www.hudl.com/login"
	HudlHomeURL  = "https://www.hudl.com/home"
	EnvNoSandbox = "HUDLEXPORTER_NO_SANDBOX"
)

// LaunchOptions controls how the persistent Hudl browser session is started.
type LaunchOptions struct {
	Headless    bool
	BrowserPath string
	ProfileDir  string // Optional override for isolated per-user browser profiles
	NoSandbox   bool
	Verbose     bool
	LogWriter   io.Writer
	UI          *ui.UI
}

// Session wraps a running Chromium instance backed by hudlexporter's persistent profile.
type Session struct {
	Browser     *rod.Browser
	Launcher    *launcher.Launcher
	BrowserInfo BrowserInfo
	ProfileDir  string
}

// Launch starts a Chromium-based browser using hudlexporter's persistent user-data directory.
// Closing the returned Session flushes cookies and localStorage to disk without deleting the profile.
func Launch(ctx context.Context, opts LaunchOptions) (*Session, error) {
	profileDir := strings.TrimSpace(opts.ProfileDir)
	if profileDir == "" {
		var err error
		profileDir, err = config.EnsureProfileDir()
		if err != nil {
			return nil, err
		}
	} else {
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			return nil, fmt.Errorf("create browser profile directory %q: %w", profileDir, err)
		}
		_ = os.Chmod(profileDir, 0o700)
	}

	info, err := DetectBrowser(opts.BrowserPath)
	if err != nil {
		return nil, err
	}

	logf := func(format string, args ...any) {
		if opts.Verbose && opts.LogWriter != nil {
			fmt.Fprintf(opts.LogWriter, "[browser] "+format+"\n", args...)
		}
	}

	if info.Managed {
		if opts.LogWriter != nil {
			fmt.Fprintf(opts.LogWriter, "[browser] No Chrome/Brave/Edge installation detected; downloading standalone Chromium (one-time)...\n")
		}
	} else {
		logf("using %s (%s)", info.Name, info.Path)
	}

	noSandbox := opts.NoSandbox || isTruthyEnv(os.Getenv(EnvNoSandbox))

	l := launcher.New().
		UserDataDir(profileDir).
		Headless(opts.Headless).
		Leakless(false). // Avoid triggering macOS Gatekeeper / Windows Defender false positives
		NoSandbox(noSandbox)

	if info.Path != "" {
		l = l.Bin(info.Path)
	}

	// Keep interactive login windows clean and natural for Auth0/SSO.
	l = l.Delete("enable-automation").
		Set("disable-blink-features", "AutomationControlled").
		Set("no-first-run").
		Set("no-default-browser-check").
		Set("disable-dev-shm-usage")

	if noSandbox {
		l = l.Set("disable-gpu")
	}

	if !opts.Headless {
		l = l.Set("window-size", "1280,860")
	}

	controlURL, err := l.Context(ctx).Launch()
	if err != nil {
		return nil, fmt.Errorf("launch %s: %w (if a previous hudlexporter browser window is still open, close it and retry)", info.Name, err)
	}

	b := rod.New().ControlURL(controlURL).Context(ctx)
	if err := b.Connect(); err != nil {
		l.Kill()
		return nil, fmt.Errorf("connect to browser DevTools: %w", err)
	}

	return &Session{
		Browser:     b,
		Launcher:    l,
		BrowserInfo: info,
		ProfileDir:  profileDir,
	}, nil
}

// Close gracefully shuts down the browser so cookies and localStorage flush cleanly to disk.
// Importantly, it does NOT call Launcher.Cleanup(), which would delete the persistent UserDataDir.
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	var closeErr error
	if s.Browser != nil {
		closeErr = s.Browser.Close()
	}
	if closeErr != nil && s.Launcher != nil {
		s.Launcher.Kill()
	}
	return closeErr
}

// IsLoginURL reports whether rawURL appears to be a Hudl / Auth0 sign-in page.
func IsLoginURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(u.Path)

	if host == "identity.hudl.com" || strings.HasSuffix(host, ".auth0.com") || host == "auth0.com" {
		return true
	}
	if strings.HasSuffix(host, "hudl.com") {
		if path == "/login" || strings.HasPrefix(path, "/login/") ||
			path == "/signin" || strings.HasPrefix(path, "/signin/") ||
			path == "/u/login" || strings.HasPrefix(path, "/u/login/") ||
			path == "/authorize" || strings.HasPrefix(path, "/oauth/") {
			return true
		}
	}
	return false
}

// IsAuthenticatedHudlURL reports whether rawURL is a logged-in Hudl application page
// (as opposed to the marketing homepage, blank tab, or Auth0 login flow).
func IsAuthenticatedHudlURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(strings.TrimRight(u.Path, "/"))

	if host != "hudl.com" && !strings.HasSuffix(host, ".hudl.com") {
		return false
	}
	if IsLoginURL(rawURL) {
		return false
	}
	if host == "app.hudl.com" {
		return true
	}
	// Logged-in destinations on www.hudl.com / hudl.com
	authenticatedPrefixes := []string{
		"/home",
		"/library",
		"/video",
		"/watch",
		"/team",
		"/teams",
		"/profile",
		"/v/",
		"/manage",
		"/highlights",
		"/inbox",
		"/notifications",
	}
	for _, prefix := range authenticatedPrefixes {
		if path == strings.TrimRight(prefix, "/") || strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// InteractiveLogin opens a visible browser window to startURL (defaults to HudlLoginURL)
// and waits for the user to complete authentication (including SSO / MFA).
// Once logged in, cookies and storage are persisted in the user-data directory.
func InteractiveLogin(ctx context.Context, startURL string, opts LaunchOptions, timeout time.Duration) (*config.SessionMeta, error) {
	if startURL == "" {
		startURL = HudlLoginURL
	}
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}

	opts.Headless = false
	sess, err := Launch(ctx, opts)
	if err != nil {
		return nil, err
	}
	defer sess.Close()

	out := opts.LogWriter
	if out == nil {
		out = os.Stderr
	}
	u := opts.UI
	if u == nil {
		u = ui.New(os.Stdout, out, false)
	}

	fmt.Fprintf(out, "%s Opening %s for Hudl sign-in...\n", u.TagAuth(), u.Bold(sess.BrowserInfo.Name))
	fmt.Fprintf(out, "%s Sign in to your Hudl account in the browser window.\n", u.TagAuth())
	fmt.Fprintf(out, "%s %s\n", u.TagAuth(), u.Dim("The window will close automatically once sign-in finishes."))

	page, err := sess.Browser.Page(proto.TargetCreateTarget{URL: startURL})
	if err != nil {
		return nil, fmt.Errorf("open login page: %w", err)
	}

	finalURL, err := WaitForLoginCompletion(ctx, page, timeout)
	if err != nil {
		return nil, err
	}

	// Allow Auth0/SPA a brief moment to finish writing cookies and localStorage.
	select {
	case <-time.After(2 * time.Second):
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	meta := &config.SessionMeta{
		LoggedInAt:  time.Now().UTC(),
		LastUsedAt:  time.Now().UTC(),
		BrowserName: sess.BrowserInfo.Name,
		BrowserPath: sess.BrowserInfo.Path,
		LastURL:     finalURL,
	}
	if err := config.SaveSessionMeta(meta); err != nil {
		return nil, err
	}

	fmt.Fprintf(out, "%s %s\n", u.TagAuth(), u.GreenB("✓ Sign-in successful! Session saved for future runs."))
	return meta, nil
}

// WaitForLoginCompletion polls an open page until it reaches an authenticated Hudl URL
// (and is no longer on identity.hudl.com or /login).
func WaitForLoginCompletion(ctx context.Context, page *rod.Page, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	seenLoginPage := false

	for {
		if time.Now().After(deadline) {
			return "", fmt.Errorf("timed out waiting for Hudl sign-in after %s", timeout.Round(time.Second))
		}

		info, err := page.Info()
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", errors.New("browser window was closed before sign-in completed")
		}

		currentURL := info.URL
		if IsLoginURL(currentURL) {
			seenLoginPage = true
		} else if IsAuthenticatedHudlURL(currentURL) {
			// If we saw the login page, or if the user was already authenticated and redirected straight into Hudl,
			// verify we have at least one Hudl cookie so we don't exit prematurely mid-redirect.
			cookies, cErr := proto.NetworkGetCookies{Urls: []string{"https://www.hudl.com", "https://app.hudl.com"}}.Call(page)
			if cErr == nil && len(cookies.Cookies) > 0 {
				if seenLoginPage || hasHudlSessionCookie(cookies.Cookies) {
					return currentURL, nil
				}
			}
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
		}
	}
}

func hasHudlSessionCookie(cookies []*proto.NetworkCookie) bool {
	for _, c := range cookies {
		name := strings.ToLower(c.Name)
		if strings.Contains(name, "ident") ||
			strings.Contains(name, "session") ||
			strings.Contains(name, "auth") ||
			strings.Contains(name, "token") ||
			strings.Contains(name, "hudl") ||
			name == "uid" {
			return true
		}
	}
	return len(cookies) >= 3
}

// VerifySession checks in headless mode whether the saved browser profile is still logged in to Hudl.
func VerifySession(ctx context.Context, opts LaunchOptions) (bool, string, error) {
	opts.Headless = true
	sess, err := Launch(ctx, opts)
	if err != nil {
		return false, "", err
	}
	defer sess.Close()

	page, err := sess.Browser.Page(proto.TargetCreateTarget{URL: HudlHomeURL})
	if err != nil {
		return false, "", fmt.Errorf("open Hudl home: %w", err)
	}

	// Wait up to 12 seconds for redirects to settle.
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		info, err := page.Info()
		if err != nil {
			return false, "", err
		}
		if IsLoginURL(info.URL) {
			return false, info.URL, nil
		}
		if IsAuthenticatedHudlURL(info.URL) {
			// Give JS a moment in case SPA initiates a client-side redirect to identity.hudl.com
			time.Sleep(2 * time.Second)
			info2, err2 := page.Info()
			if err2 == nil && IsLoginURL(info2.URL) {
				return false, info2.URL, nil
			}
			if err2 == nil {
				return true, info2.URL, nil
			}
			return true, info.URL, nil
		}
		select {
		case <-ctx.Done():
			return false, "", ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}

	info, err := page.Info()
	if err != nil {
		return false, "", err
	}
	return IsAuthenticatedHudlURL(info.URL), info.URL, nil
}

func isTruthyEnv(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
