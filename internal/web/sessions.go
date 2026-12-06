package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/morellonet/hudlexporter/internal/config"
)

const sessionCookieName = "hudlexporter_sid"

var validSIDRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// SessionManager manages isolated per-user Hudl browser profiles on disk.
type SessionManager struct {
	rootDir    string
	ttl        time.Duration
	mu         sync.Mutex
	locks      map[string]*sync.Mutex
	lastActive map[string]time.Time
}

// NewSessionManager creates a session manager storing isolated user profiles under <dataDir>/sessions.
func NewSessionManager(dataDir string, ttl time.Duration) (*SessionManager, error) {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	root := filepath.Join(dataDir, "sessions")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	return &SessionManager{
		rootDir:    root,
		ttl:        ttl,
		locks:      make(map[string]*sync.Mutex),
		lastActive: make(map[string]time.Time),
	}, nil
}

// EnsureSession returns an existing validated session ID from the request cookie,
// or creates a new cryptographically random session ID and sets the HttpOnly cookie.
func (sm *SessionManager) EnsureSession(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil && validSIDRe.MatchString(c.Value) {
		sm.touch(c.Value)
		return c.Value
	}

	sid := generateRandomHex(32)
	sm.touch(sid)

	isSecure := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sid,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecure,
		MaxAge:   int(sm.ttl.Seconds()),
	})
	return sid
}

// ConfigDir returns the isolated HUDLEXPORTER_CONFIG_DIR path for a session.
func (sm *SessionManager) ConfigDir(sid string) string {
	return filepath.Join(sm.rootDir, sid)
}

// ProfileDir returns the isolated Chromium profile directory for a session.
func (sm *SessionManager) ProfileDir(sid string) string {
	return filepath.Join(sm.ConfigDir(sid), "browser-profile")
}

// EnsureConfigDir creates the session directory with 0700 permissions.
func (sm *SessionManager) EnsureConfigDir(sid string) (string, error) {
	dir := sm.ConfigDir(sid)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

// LockProfile acquires a per-session mutex so Chromium never opens the same profile twice concurrently.
func (sm *SessionManager) LockProfile(sid string) func() {
	sm.mu.Lock()
	m, ok := sm.locks[sid]
	if !ok {
		m = &sync.Mutex{}
		sm.locks[sid] = m
	}
	sm.lastActive[sid] = time.Now()
	sm.mu.Unlock()

	m.Lock()
	return func() {
		m.Unlock()
	}
}

// SessionStatus returns whether this user's isolated session has saved Hudl login metadata.
func (sm *SessionManager) SessionStatus(sid string) (bool, *config.SessionMeta) {
	metaPath := filepath.Join(sm.ConfigDir(sid), "session.json")
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return false, nil
	}
	var meta config.SessionMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return false, nil
	}
	return !meta.LoggedInAt.IsZero(), &meta
}

// SaveSessionMeta writes session.json inside the user's isolated session directory.
func (sm *SessionManager) SaveSessionMeta(sid string, meta *config.SessionMeta) error {
	dir, err := sm.EnsureConfigDir(sid)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "session.json"), append(data, '\n'), 0o600)
}

// ClearSession wipes the user's isolated Hudl browser profile and session metadata.
func (sm *SessionManager) ClearSession(sid string) error {
	unlock := sm.LockProfile(sid)
	defer unlock()

	dir := sm.ConfigDir(sid)
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// CleanupExpired removes idle session directories older than sm.ttl.
func (sm *SessionManager) CleanupExpired() {
	cutoff := time.Now().Add(-sm.ttl)
	entries, err := os.ReadDir(sm.rootDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !validSIDRe.MatchString(entry.Name()) {
			continue
		}
		sid := entry.Name()
		sm.mu.Lock()
		last, tracked := sm.lastActive[sid]
		sm.mu.Unlock()

		if tracked && last.After(cutoff) {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}

		sm.mu.Lock()
		m, ok := sm.locks[sid]
		if !ok {
			m = &sync.Mutex{}
			sm.locks[sid] = m
		}
		sm.mu.Unlock()

		if m.TryLock() {
			_ = os.RemoveAll(filepath.Join(sm.rootDir, sid))
			m.Unlock()
			sm.mu.Lock()
			delete(sm.lastActive, sid)
			delete(sm.locks, sid)
			sm.mu.Unlock()
		}
	}
}

func (sm *SessionManager) touch(sid string) {
	sm.mu.Lock()
	sm.lastActive[sid] = time.Now()
	sm.mu.Unlock()
}

func generateRandomHex(numBytes int) string {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
