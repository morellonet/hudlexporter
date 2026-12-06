package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	AppName      = "hudlexporter"
	EnvConfigDir = "HUDLEXPORTER_CONFIG_DIR"
)

// SessionMeta stores non-sensitive metadata about the persisted browser session.
// Passwords are never handled or stored; browser session state lives in ProfileDir.
type SessionMeta struct {
	LoggedInAt  time.Time `json:"logged_in_at"`
	LastUsedAt  time.Time `json:"last_used_at,omitempty"`
	BrowserName string    `json:"browser_name,omitempty"`
	BrowserPath string    `json:"browser_path,omitempty"`
	LastURL     string    `json:"last_url,omitempty"`
}

// Dir returns the platform-standard application data directory for hudlexporter:
//   - macOS:   ~/Library/Application Support/hudlexporter
//   - Windows: %AppData%\hudlexporter
//   - Linux:   ~/.config/hudlexporter (or $XDG_CONFIG_HOME/hudlexporter)
func Dir() (string, error) {
	if custom := os.Getenv(EnvConfigDir); custom != "" {
		return custom, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(base, AppName), nil
}

// EnsureDir ensures the config directory exists with restrictive permissions (0700).
func EnsureDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create config directory %q: %w", dir, err)
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

// ProfileDir returns the path to the persistent Chromium user-data directory.
func ProfileDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "browser-profile"), nil
}

// EnsureProfileDir creates the persistent browser profile directory with 0700 permissions.
func EnsureProfileDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return EnsureProfileDirIn(dir)
}

// EnsureProfileDirIn creates <baseDir>/browser-profile with restrictive 0700 permissions.
func EnsureProfileDirIn(baseDir string) (string, error) {
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return "", fmt.Errorf("create config directory %q: %w", baseDir, err)
	}
	_ = os.Chmod(baseDir, 0o700)
	profile := filepath.Join(baseDir, "browser-profile")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return "", fmt.Errorf("create browser profile directory %q: %w", profile, err)
	}
	_ = os.Chmod(profile, 0o700)
	return profile, nil
}

// MetaPath returns the path to session.json.
func MetaPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "session.json"), nil
}

// LoadSessionMeta loads session.json if it exists. Returns (nil, nil) if not found.
func LoadSessionMeta() (*SessionMeta, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	return LoadSessionMetaIn(dir)
}

// LoadSessionMetaIn loads <baseDir>/session.json if it exists. Returns (nil, nil) if not found.
func LoadSessionMetaIn(baseDir string) (*SessionMeta, error) {
	path := filepath.Join(baseDir, "session.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read session metadata: %w", err)
	}
	var meta SessionMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("parse session metadata: %w", err)
	}
	return &meta, nil
}

// SaveSessionMeta persists session.json with restrictive 0600 permissions.
func SaveSessionMeta(meta *SessionMeta) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return SaveSessionMetaIn(dir, meta)
}

// SaveSessionMetaIn persists <baseDir>/session.json with restrictive 0600 permissions.
func SaveSessionMetaIn(baseDir string, meta *SessionMeta) error {
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return fmt.Errorf("create config directory %q: %w", baseDir, err)
	}
	_ = os.Chmod(baseDir, 0o700)
	path := filepath.Join(baseDir, "session.json")
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal session metadata: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write session metadata: %w", err)
	}
	return nil
}

// ClearSession removes both the browser profile and session metadata.
func ClearSession() error {
	profile, err := ProfileDir()
	if err != nil {
		return err
	}
	meta, err := MetaPath()
	if err != nil {
		return err
	}
	var firstErr error
	if err := os.RemoveAll(profile); err != nil {
		firstErr = fmt.Errorf("remove browser profile: %w", err)
	}
	if err := os.Remove(meta); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
		firstErr = fmt.Errorf("remove session metadata: %w", err)
	}
	return firstErr
}
