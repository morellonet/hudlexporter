package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/morellonet/hudlexporter/internal/cli"
	"github.com/morellonet/hudlexporter/internal/web"
)

func main() {
	var cfg web.Config

	flag.StringVar(&cfg.ListenAddr, "listen", envStr("HUDLEXPORTER_LISTEN", ":8080"), "HTTP listen address")
	flag.StringVar(&cfg.CLIBin, "cli-bin", envStr("HUDLEXPORTER_BIN", ""), "Path to hudlexporter CLI binary")
	flag.StringVar(&cfg.DataDir, "data-dir", envStr("HUDLEXPORTER_DATA_DIR", "/data"), "Persistent directory for per-user Hudl sessions")
	flag.StringVar(&cfg.TmpDir, "tmp-dir", envStr("HUDLEXPORTER_TMP_DIR", "/tmp/hudlexporter"), "Temporary workspace directory (ideally tmpfs)")
	flag.StringVar(&cfg.BrowserPath, "browser", envStr("HUDLEXPORTER_BROWSER", ""), "Chromium binary path")
	flag.StringVar(&cfg.AccessCode, "access-code", envStr("HUDLEXPORTER_ACCESS_CODE", ""), "Optional shared access passcode (disabled when empty)")
	flag.StringVar(&cfg.UsersFile, "users-file", envStr("USERS_FILE", "/config/users.txt"), "Path to optional users.txt allowlist file")
	flag.StringVar(&cfg.SessionKey, "session-key", envStr("SESSION_KEY", ""), "HMAC key for signing session and OAuth cookies")
	flag.StringVar(&cfg.BaseURL, "base-url", envStr("BASE_URL", ""), "External base URL for Google OAuth callbacks (e.g. https://hudl.example.com)")
	flag.StringVar(&cfg.GoogleClientID, "google-client-id", envStr("GOOGLE_CLIENT_ID", ""), "Google OAuth 2.0 Client ID")
	flag.StringVar(&cfg.GoogleClientSecret, "google-client-secret", envStr("GOOGLE_CLIENT_SECRET", ""), "Google OAuth 2.0 Client Secret")
	flag.StringVar(&cfg.TrustedProxies, "trusted-proxies", envStr("TRUSTED_PROXIES", ""), "Comma-separated trusted proxy CIDRs for X-Real-IP")
	flag.IntVar(&cfg.MaxConcurrent, "max-concurrent", envInt("HUDLEXPORTER_MAX_CONCURRENT", 2), "Max concurrent export jobs")
	flag.IntVar(&cfg.MaxLoginSessions, "max-logins", envInt("HUDLEXPORTER_MAX_LOGIN_SESSIONS", 3), "Max concurrent remote Hudl login sessions")
	flag.BoolVar(&cfg.NoSandbox, "no-sandbox", envBool("HUDLEXPORTER_NO_SANDBOX", false), "Pass --no-sandbox to Chromium (for Linux containers)")
	flag.BoolVar(&cfg.Verbose, "verbose", envBool("HUDLEXPORTER_VERBOSE", false), "Enable verbose logging")
	sessionTTL := flag.Duration("session-ttl", envDur("HUDLEXPORTER_SESSION_TTL", 24*time.Hour), "Idle TTL before per-user Hudl sessions are cleaned up")
	jobTTL := flag.Duration("job-ttl", envDur("HUDLEXPORTER_JOB_TTL", 30*time.Minute), "Retention TTL for completed export files")
	flag.Parse()

	cfg.SessionTTL = *sessionTTL
	cfg.JobTTL = *jobTTL

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, err := web.NewServer(ctx, cfg)
	if err != nil {
		log.Fatalf("initialize hudlexporter-web: %v", err)
	}

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutCtx)
	}()

	authMode := "open access"
	if cfg.UsersFile != "" {
		if _, err := os.Stat(cfg.UsersFile); err == nil {
			authMode = "users.txt (" + cfg.UsersFile + ")"
			if cfg.GoogleClientID != "" && cfg.GoogleClientSecret != "" {
				authMode += " + Google OAuth"
			}
		}
	}
	if authMode == "open access" && cfg.AccessCode != "" {
		authMode = "shared passcode"
	}
	log.Printf("hudlexporter-web %s listening on %s (max_concurrent=%d, auth=%s)",
		cli.Version, cfg.ListenAddr, cfg.MaxConcurrent, authMode)

	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server error: %v", err)
	}
}

func envStr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes":
		return true
	case "0", "false", "no":
		return false
	default:
		return fallback
	}
}

func envDur(key string, fallback time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return fallback
}
