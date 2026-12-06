package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/morellonet/hudlexporter/internal/browser"
	"github.com/morellonet/hudlexporter/internal/config"
	"github.com/morellonet/hudlexporter/internal/downloader"
	"github.com/morellonet/hudlexporter/internal/hudl"
)

// Version is set at build time via -ldflags.
var Version = "dev"

// Options holds all parsed CLI options.
type Options struct {
	Output      string
	OutputDir   string
	Clips       string
	Angle       string
	ListClips   bool
	Merge       bool
	KeepParts   bool
	Quality     string
	Overwrite   bool
	BrowserPath string
	ShowBrowser bool
	Verbose     bool
	DebugDump   bool
	Verify      bool
	TimeoutSec  int
	ShowHelp    bool
	ShowVersion bool
}

// Run executes the hudlexporter CLI and returns an exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}

	opts, positional, err := ParseArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n\nRun 'hudlexporter --help' for usage.\n", err)
		return 2
	}

	if opts.ShowHelp {
		PrintUsage(stdout)
		return 0
	}
	if opts.ShowVersion {
		fmt.Fprintf(stdout, "hudlexporter %s\n", Version)
		return 0
	}

	if len(positional) == 0 {
		PrintUsage(stderr)
		return 2
	}

	cmd := strings.ToLower(strings.TrimSpace(positional[0]))
	switch cmd {
	case "help":
		PrintUsage(stdout)
		return 0
	case "version":
		fmt.Fprintf(stdout, "hudlexporter %s\n", Version)
		return 0
	case "login":
		if err := runLogin(ctx, opts, stderr); err != nil {
			fmt.Fprintf(stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	case "logout":
		if err := runLogout(stdout); err != nil {
			fmt.Fprintf(stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	case "status":
		if err := runStatus(ctx, opts, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	default:
		if err := runExport(ctx, positional, opts, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	}
}

// ParseArgs parses CLI arguments while allowing flags before OR after positional URLs
// (matching yt-dlp ergonomics rather than Go's default stop-at-first-positional behavior).
func ParseArgs(args []string) (Options, []string, error) {
	var opts Options
	opts.Quality = "best"
	opts.TimeoutSec = 25

	valueFlags := map[string]bool{
		"-o": true, "--output": true,
		"-P": true, "--paths": true,
		"--clips":   true,
		"--angle":   true,
		"-q": true, "--quality": true,
		"--browser": true,
		"--timeout": true,
	}

	// Reorder arguments so flags come before positional arguments, unless separated by "--".
	var flagArgs, posArgs []string
	afterDoubleDash := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if afterDoubleDash {
			posArgs = append(posArgs, arg)
			continue
		}
		if arg == "--" {
			afterDoubleDash = true
			continue
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flagArgs = append(flagArgs, arg)
			// If it's a value flag without "=", consume the next argument as its value.
			if !strings.Contains(arg, "=") && valueFlags[arg] && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
		} else {
			posArgs = append(posArgs, arg)
		}
	}

	fs := flag.NewFlagSet("hudlexporter", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	fs.StringVar(&opts.Output, "o", "", "")
	fs.StringVar(&opts.Output, "output", "", "")
	fs.StringVar(&opts.OutputDir, "P", "", "")
	fs.StringVar(&opts.OutputDir, "paths", "", "")
	fs.StringVar(&opts.Clips, "clips", "", "")
	fs.StringVar(&opts.Angle, "angle", "", "")
	fs.BoolVar(&opts.ListClips, "list-clips", false, "")
	fs.BoolVar(&opts.Merge, "merge", false, "")
	fs.BoolVar(&opts.KeepParts, "keep-parts", false, "")
	fs.StringVar(&opts.Quality, "q", "best", "")
	fs.StringVar(&opts.Quality, "quality", "best", "")
	fs.BoolVar(&opts.Overwrite, "force", false, "")
	fs.BoolVar(&opts.Overwrite, "overwrite", false, "")
	fs.StringVar(&opts.BrowserPath, "browser", "", "")
	fs.BoolVar(&opts.ShowBrowser, "show-browser", false, "")
	fs.BoolVar(&opts.Verbose, "v", false, "")
	fs.BoolVar(&opts.Verbose, "verbose", false, "")
	fs.BoolVar(&opts.DebugDump, "debug-dump", false, "")
	fs.BoolVar(&opts.Verify, "verify", false, "")
	fs.IntVar(&opts.TimeoutSec, "timeout", 25, "")
	fs.BoolVar(&opts.ShowHelp, "h", false, "")
	fs.BoolVar(&opts.ShowHelp, "help", false, "")
	fs.BoolVar(&opts.ShowVersion, "V", false, "")
	fs.BoolVar(&opts.ShowVersion, "version", false, "")

	if err := fs.Parse(flagArgs); err != nil {
		return opts, nil, err
	}

	posArgs = append(posArgs, fs.Args()...)
	return opts, posArgs, nil
}

func runLogin(ctx context.Context, opts Options, stderr io.Writer) error {
	_, err := browser.InteractiveLogin(ctx, browser.HudlLoginURL, browser.LaunchOptions{
		BrowserPath: opts.BrowserPath,
		Verbose:     opts.Verbose,
		LogWriter:   stderr,
	}, 5*time.Minute)
	return err
}

func runLogout(stdout io.Writer) error {
	if err := config.ClearSession(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Cleared saved Hudl session.")
	return nil
}

func runStatus(ctx context.Context, opts Options, stdout, stderr io.Writer) error {
	cfgDir, _ := config.Dir()
	profileDir, _ := config.ProfileDir()
	meta, err := config.LoadSessionMeta()
	if err != nil {
		return err
	}

	fmt.Fprintf(stdout, "hudlexporter %s\n", Version)
	fmt.Fprintf(stdout, "Config dir:  %s\n", cfgDir)

	if meta == nil {
		if _, statErr := os.Stat(profileDir); statErr == nil {
			fmt.Fprintln(stdout, "Session:     Profile directory exists (no metadata); run 'hudlexporter login' if needed")
		} else {
			fmt.Fprintln(stdout, "Session:     Not signed in (run 'hudlexporter login')")
		}
	} else {
		fmt.Fprintf(stdout, "Session:     Saved (signed in %s)\n", meta.LoggedInAt.Local().Format(time.RFC1123))
		if !meta.LastUsedAt.IsZero() {
			fmt.Fprintf(stdout, "Last used:   %s\n", meta.LastUsedAt.Local().Format(time.RFC1123))
		}
	}

	if bInfo, bErr := browser.DetectBrowser(opts.BrowserPath); bErr != nil {
		fmt.Fprintf(stdout, "Browser:     Error (%v)\n", bErr)
	} else if bInfo.Managed {
		fmt.Fprintf(stdout, "Browser:     %s\n", bInfo.Name)
	} else {
		fmt.Fprintf(stdout, "Browser:     %s (%s)\n", bInfo.Name, bInfo.Path)
	}

	if ffmpegPath, fErr := browser.DetectFFmpeg(); fErr != nil {
		fmt.Fprintf(stdout, "FFmpeg:      Not found (%v)\n", fErr)
	} else {
		fmt.Fprintf(stdout, "FFmpeg:      %s\n", ffmpegPath)
	}

	if opts.Verify {
		fmt.Fprintln(stderr, "[auth] Verifying live Hudl session...")
		ok, finalURL, vErr := browser.VerifySession(ctx, browser.LaunchOptions{
			BrowserPath: opts.BrowserPath,
			Verbose:     opts.Verbose,
			LogWriter:   stderr,
		})
		if vErr != nil {
			return fmt.Errorf("verify session: %w", vErr)
		}
		if ok {
			fmt.Fprintf(stdout, "Live check:  Authenticated (%s)\n", finalURL)
		} else {
			fmt.Fprintf(stdout, "Live check:  Expired or not signed in (redirected to %s) — run 'hudlexporter login'\n", finalURL)
		}
	}

	return nil
}

func runExport(ctx context.Context, urls []string, opts Options, stdout, stderr io.Writer) error {
	for _, rawURL := range urls {
		parsed, err := hudl.ParseURL(rawURL)
		if err != nil {
			return err
		}

		result, err := hudl.Extract(ctx, parsed, hudl.ExtractOptions{
			BrowserPath: opts.BrowserPath,
			Angle:       opts.Angle,
			ShowBrowser: opts.ShowBrowser,
			Verbose:     opts.Verbose,
			DebugDump:   opts.DebugDump,
			Timeout:     time.Duration(opts.TimeoutSec) * time.Second,
			LogWriter:   stderr,
		})
		if err != nil {
			return err
		}

		fmt.Fprintf(stdout, "Title: %s (%d clip%s found)\n", result.Title, len(result.Clips), plural(len(result.Clips)))

		if opts.ListClips {
			printClipTable(stdout, result.Clips)
			continue
		}

		indices, err := hudl.ParseClipSelection(opts.Clips, len(result.Clips))
		if err != nil {
			return err
		}

		selected := make([]hudl.Clip, 0, len(indices))
		for _, idx := range indices {
			selected = append(selected, result.Clips[idx-1])
		}

		dlOpts := downloader.Options{
			OutputDir: opts.OutputDir,
			Template:  opts.Output,
			Quality:   opts.Quality,
			Overwrite: opts.Overwrite,
			Merge:     opts.Merge,
			KeepParts: opts.KeepParts,
			Verbose:   opts.Verbose,
			LogWriter: stderr,
		}

		var downloadedFiles []string
		var tempMergeDir string

		if opts.Merge && len(selected) > 1 && !opts.KeepParts {
			var tErr error
			tempMergeDir, tErr = os.MkdirTemp("", "hudlexporter-clips-*")
			if tErr != nil {
				return fmt.Errorf("create temp clip directory: %w", tErr)
			}
			defer os.RemoveAll(tempMergeDir)
		}

		for i, clip := range selected {
			if len(selected) > 1 {
				fmt.Fprintf(stderr, "[hudl] Downloading clip %d/%d (#%d: %s)\n", i+1, len(selected), clip.Index, clip.Title)
			}

			var destPath string
			if tempMergeDir != "" {
				destPath = filepath.Join(tempMergeDir, fmt.Sprintf("clip_%04d.mp4", clip.Index))
			} else {
				destPath = downloader.ResolveOutputPath(opts.OutputDir, opts.Output, result.Title, clip, len(selected))
			}

			if err := downloader.DownloadClip(ctx, clip, destPath, dlOpts); err != nil {
				return fmt.Errorf("clip #%d (%s): %w", clip.Index, clip.Title, err)
			}
			downloadedFiles = append(downloadedFiles, destPath)
		}

		if opts.Merge && len(downloadedFiles) > 1 {
			mergedPath := resolveMergedOutputPath(opts.OutputDir, opts.Output, result.Title)
			if err := downloader.MergeClips(ctx, downloadedFiles, mergedPath, dlOpts); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Exported merged video: %s\n", mergedPath)
		} else if len(downloadedFiles) == 1 {
			fmt.Fprintf(stdout, "Exported: %s\n", downloadedFiles[0])
		} else {
			fmt.Fprintf(stdout, "Exported %d clips.\n", len(downloadedFiles))
		}
	}

	return nil
}

func resolveMergedOutputPath(outputDir, template, gameTitle string) string {
	tmpl := template
	if tmpl == "" {
		tmpl = downloader.DefaultSingleTemplate
	}
	dummy := hudl.Clip{Index: 1, Title: gameTitle}
	return downloader.ResolveOutputPath(outputDir, tmpl, gameTitle, dummy, 1)
}

func printClipTable(w io.Writer, clips []hudl.Clip) {
	fmt.Fprintf(w, "\n%-4s %-6s %-10s %-19s %-10s %s\n", "#", "FMT", "DURATION", "RANGE", "ANGLE", "TITLE")
	fmt.Fprintf(w, "%-4s %-6s %-10s %-19s %-10s %s\n", "---", "----", "--------", "-----------------", "--------", "-----")

	var angleHint []string
	for _, c := range clips {
		dur := "-"
		if dSec := c.EffectiveDuration(); dSec > 0 {
			dur = formatDuration(dSec)
		}
		rng := "full"
		if c.IsTimeSliced() {
			rng = fmt.Sprintf("%s-%s", formatDuration(c.StartTime), formatDuration(c.EndTime))
		}
		angle := c.Angle
		if angle == "" {
			angle = "-"
		}
		if len(angleHint) == 0 && len(c.AvailableAngles) > 1 {
			angleHint = c.AvailableAngles
		}
		fmt.Fprintf(w, "%-4d %-6s %-10s %-19s %-10s %s\n", c.Index, strings.ToUpper(c.Format), dur, rng, angle, c.Title)
	}
	if len(angleHint) > 1 {
		fmt.Fprintf(w, "\nAvailable camera angles: %s (use --angle <name> or --angle all)\n", strings.Join(angleHint, ", "))
	}
	fmt.Fprintln(w)
}

func formatDuration(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	total := int(sec + 0.5)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// PrintUsage writes yt-dlp-style help output.
func PrintUsage(w io.Writer) {
	fmt.Fprintf(w, `hudlexporter %s — Export games and clips from Hudl (yt-dlp-style CLI)

Usage:
  hudlexporter <hudl-url> [options]
  hudlexporter <command> [options]

Commands:
  login                 Open a browser window for one-time Hudl sign-in
  logout                Clear saved Hudl session
  status [--verify]     Show session, browser, and ffmpeg status
  version               Print version

Options:
  -o, --output TEMPLATE Output file or template (e.g. "%%(title)s.%%(ext)s")
  -P, --paths DIR       Output directory (default: current directory)
      --list-clips      List discovered clips without downloading
      --clips SPEC      Export specific clips (e.g. "1", "1,3-5", "2-", "all")
      --angle NAME      Camera angle (e.g. "Tactical", "Left", "Center", "Right", or "all")
      --merge           Merge multiple selected clips into a single MP4
      --keep-parts      Keep individual clip files when using --merge
  -q, --quality LEVEL   Stream quality: best (default), 1080p, 720p, 480p, worst
      --force           Overwrite existing output files
      --browser PATH    Path to Chrome/Brave/Edge/Chromium binary
      --show-browser    Show the browser window while loading the Hudl page
      --timeout SECS    Page extraction timeout in seconds (default: 25)
      --debug-dump      Write redacted debug-extract.json for troubleshooting
  -v, --verbose         Print detailed diagnostic logs
  -h, --help            Show this help message
  -V, --version         Show version

Examples:
  # One-time sign-in (also happens automatically on first download):
  hudlexporter login

  # Export a Hudl video or full game by pasting the browser URL:
  hudlexporter "https://www.hudl.com/video/..."

  # See all clips in a game/playlist before downloading:
  hudlexporter --list-clips "https://www.hudl.com/library/..."

  # Export only clips 1, 3 through 5, and merge them into one MP4:
  hudlexporter --clips 1,3-5 --merge -o "Highlights.mp4" "https://www.hudl.com/library/..."

  # Save into ~/Movies/Hudl:
  hudlexporter -P ~/Movies/Hudl "https://www.hudl.com/video/..."
`, Version)
}
