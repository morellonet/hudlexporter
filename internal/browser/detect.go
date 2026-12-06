package browser

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/go-rod/rod/lib/launcher"
)

const EnvBrowserPath = "HUDLEXPORTER_BROWSER"

// BrowserInfo describes a discovered Chromium-based browser binary.
type BrowserInfo struct {
	Name       string
	Path       string
	Managed    bool // true when falling back to go-rod's auto-downloaded Chromium
}

// DetectBrowser finds a usable Chromium-based browser binary.
// If overridePath is provided (or HUDLEXPORTER_BROWSER is set), it validates and returns that path.
// If no system browser is found, it returns BrowserInfo{Managed: true} so go-rod can download Chromium automatically.
func DetectBrowser(overridePath string) (BrowserInfo, error) {
	if overridePath == "" {
		overridePath = strings.TrimSpace(os.Getenv(EnvBrowserPath))
	}
	if overridePath != "" {
		resolved, err := resolveExecutable(overridePath)
		if err != nil {
			return BrowserInfo{}, fmt.Errorf("specified browser %q is not usable: %w", overridePath, err)
		}
		return BrowserInfo{
			Name: filepath.Base(resolved),
			Path: resolved,
		}, nil
	}

	for _, candidate := range platformBrowserCandidates() {
		if resolved, err := resolveExecutable(candidate.Path); err == nil {
			return BrowserInfo{
				Name: candidate.Name,
				Path: resolved,
			}, nil
		}
	}

	if found, ok := launcher.LookPath(); ok && found != "" {
		return BrowserInfo{
			Name: filepath.Base(found),
			Path: found,
		}, nil
	}

	return BrowserInfo{
		Name:    "Chromium (auto-downloaded)",
		Managed: true,
	}, nil
}

type browserCandidate struct {
	Name string
	Path string
}

func platformBrowserCandidates() []browserCandidate {
	switch runtime.GOOS {
	case "darwin":
		home, _ := os.UserHomeDir()
		apps := []browserCandidate{
			{Name: "Google Chrome", Path: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
			{Name: "Brave Browser", Path: "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser"},
			{Name: "Microsoft Edge", Path: "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"},
			{Name: "Chromium", Path: "/Applications/Chromium.app/Contents/MacOS/Chromium"},
			{Name: "Arc", Path: "/Applications/Arc.app/Contents/MacOS/Arc"},
			{Name: "Vivaldi", Path: "/Applications/Vivaldi.app/Contents/MacOS/Vivaldi"},
		}
		if home != "" {
			apps = append(apps,
				browserCandidate{Name: "Google Chrome", Path: filepath.Join(home, "Applications/Google Chrome.app/Contents/MacOS/Google Chrome")},
				browserCandidate{Name: "Brave Browser", Path: filepath.Join(home, "Applications/Brave Browser.app/Contents/MacOS/Brave Browser")},
				browserCandidate{Name: "Microsoft Edge", Path: filepath.Join(home, "Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge")},
				browserCandidate{Name: "Chromium", Path: filepath.Join(home, "Applications/Chromium.app/Contents/MacOS/Chromium")},
			)
		}
		return apps

	case "windows":
		pf := os.Getenv("ProgramFiles")
		pf86 := os.Getenv("ProgramFiles(x86)")
		localApp := os.Getenv("LocalAppData")
		var candidates []browserCandidate
		add := func(name string, parts ...string) {
			if parts[0] == "" {
				return
			}
			candidates = append(candidates, browserCandidate{Name: name, Path: filepath.Join(parts...)})
		}
		add("Google Chrome", pf, "Google", "Chrome", "Application", "chrome.exe")
		add("Google Chrome", pf86, "Google", "Chrome", "Application", "chrome.exe")
		add("Google Chrome", localApp, "Google", "Chrome", "Application", "chrome.exe")
		add("Microsoft Edge", pf86, "Microsoft", "Edge", "Application", "msedge.exe")
		add("Microsoft Edge", pf, "Microsoft", "Edge", "Application", "msedge.exe")
		add("Brave Browser", pf, "BraveSoftware", "Brave-Browser", "Application", "brave.exe")
		add("Brave Browser", localApp, "BraveSoftware", "Brave-Browser", "Application", "brave.exe")
		add("Vivaldi", localApp, "Vivaldi", "Application", "vivaldi.exe")
		return candidates

	default: // linux and other unixes
		return []browserCandidate{
			{Name: "Google Chrome", Path: "google-chrome"},
			{Name: "Google Chrome", Path: "google-chrome-stable"},
			{Name: "Brave Browser", Path: "brave-browser"},
			{Name: "Microsoft Edge", Path: "microsoft-edge"},
			{Name: "Chromium", Path: "chromium"},
			{Name: "Chromium", Path: "chromium-browser"},
			{Name: "Vivaldi", Path: "vivaldi"},
		}
	}
}

func resolveExecutable(path string) (string, error) {
	if filepath.IsAbs(path) {
		info, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return "", fmt.Errorf("path is a directory")
		}
		return path, nil
	}
	return exec.LookPath(path)
}

// DetectFFmpeg locates ffmpeg on PATH or in standard platform install locations.
func DetectFFmpeg() (string, error) {
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p, nil
	}

	var fallbacks []string
	switch runtime.GOOS {
	case "darwin":
		fallbacks = []string{
			"/opt/homebrew/bin/ffmpeg",
			"/usr/local/bin/ffmpeg",
			"/opt/local/bin/ffmpeg",
		}
	case "linux":
		fallbacks = []string{
			"/usr/bin/ffmpeg",
			"/usr/local/bin/ffmpeg",
			"/snap/bin/ffmpeg",
		}
	case "windows":
		fallbacks = []string{
			`C:\ffmpeg\bin\ffmpeg.exe`,
			`C:\ProgramData\chocolatey\bin\ffmpeg.exe`,
		}
	}

	for _, candidate := range fallbacks {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}

	return "", fmt.Errorf("ffmpeg not found (install with 'brew install ffmpeg' on macOS, 'winget install Gyan.FFmpeg' on Windows, or your Linux package manager)")
}
