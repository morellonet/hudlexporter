package cli

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/morellonet/hudlexporter/internal/progress"
	"github.com/morellonet/hudlexporter/internal/ui"
)

// ExitCodeAuthRequired is returned when --non-interactive extraction requires Hudl authentication.
const ExitCodeAuthRequired = 3

// Version is set at build time via -ldflags.
var Version = "dev"

// Options holds all parsed CLI options.
type Options struct {
	Output         string
	OutputDir      string
	Clips          string
	Angle          string
	ListClips      bool
	Merge          bool
	KeepParts      bool
	Quality        string
	Overwrite      bool
	BrowserPath    string
	ShowBrowser    bool
	NoColor        bool
	JSONOutput     bool
	SaveExtract    string
	FromJSON       string
	ProgressJSON   bool
	NonInteractive bool
	Verbose        bool
	DebugDump      bool
	Verify         bool
	TimeoutSec     int
	ShowHelp       bool
	ShowVersion    bool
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
	u := ui.New(stdout, stderr, opts.NoColor || opts.JSONOutput || opts.ProgressJSON)
	prog := progress.New(stderr, opts.ProgressJSON)

	if err != nil {
		emitError(u, prog, err)
		if !opts.ProgressJSON {
			fmt.Fprintf(stderr, "  %s\n", u.Dim("Run 'hudlexporter --help' for usage."))
		}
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

	if len(positional) == 0 && opts.FromJSON == "" {
		PrintUsage(stderr)
		return 2
	}

	cmd := ""
	if len(positional) > 0 {
		cmd = strings.ToLower(strings.TrimSpace(positional[0]))
	}
	switch cmd {
	case "help":
		PrintUsage(stdout)
		return 0
	case "version":
		fmt.Fprintf(stdout, "hudlexporter %s\n", Version)
		return 0
	case "login":
		if err := runLogin(ctx, opts, u); err != nil {
			emitError(u, prog, err)
			return 1
		}
		return 0
	case "logout":
		if err := runLogout(u); err != nil {
			emitError(u, prog, err)
			return 1
		}
		return 0
	case "status":
		if err := runStatus(ctx, opts, u); err != nil {
			emitError(u, prog, err)
			return 1
		}
		return 0
	default:
		if err := runExport(ctx, positional, opts, u, prog); err != nil {
			emitError(u, prog, err)
			if errors.Is(err, hudl.ErrAuthRequired) {
				return ExitCodeAuthRequired
			}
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
		"--clips":        true,
		"--angle":        true,
		"-q": true, "--quality": true,
		"--browser":      true,
		"--save-extract": true,
		"--from-json":    true,
		"--timeout":      true,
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
	fs.BoolVar(&opts.NoColor, "no-color", false, "")
	fs.BoolVar(&opts.JSONOutput, "json", false, "")
	fs.StringVar(&opts.SaveExtract, "save-extract", "", "")
	fs.StringVar(&opts.FromJSON, "from-json", "", "")
	fs.BoolVar(&opts.ProgressJSON, "progress-json", false, "")
	fs.BoolVar(&opts.NonInteractive, "non-interactive", false, "")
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

func runLogin(ctx context.Context, opts Options, u *ui.UI) error {
	_, err := browser.InteractiveLogin(ctx, browser.HudlLoginURL, browser.LaunchOptions{
		BrowserPath: opts.BrowserPath,
		Verbose:     opts.Verbose,
		LogWriter:   u.Err,
		UI:          u,
	}, 5*time.Minute)
	return err
}

func runLogout(u *ui.UI) error {
	if err := config.ClearSession(); err != nil {
		return err
	}
	fmt.Fprintln(u.Out, u.GreenB("✓ Cleared saved Hudl session."))
	return nil
}

func runStatus(ctx context.Context, opts Options, u *ui.UI) error {
	cfgDir, _ := config.Dir()
	profileDir, _ := config.ProfileDir()
	meta, err := config.LoadSessionMeta()
	if err != nil {
		return err
	}

	fmt.Fprintf(u.Out, "%s %s\n", u.Bold("hudlexporter"), u.Dim(Version))
	fmt.Fprintf(u.Out, "%s  %s\n", u.Dim("Config dir:"), cfgDir)

	if meta == nil {
		if _, statErr := os.Stat(profileDir); statErr == nil {
			fmt.Fprintf(u.Out, "%s     %s\n", u.Dim("Session:"), u.Yellow("Profile exists (run 'hudlexporter login' if needed)"))
		} else {
			fmt.Fprintf(u.Out, "%s     %s\n", u.Dim("Session:"), u.Yellow("Not signed in (run 'hudlexporter login')"))
		}
	} else {
		fmt.Fprintf(u.Out, "%s     %s %s\n", u.Dim("Session:"), u.Green("Saved"), u.Dim("(signed in "+meta.LoggedInAt.Local().Format(time.RFC1123)+")"))
		if !meta.LastUsedAt.IsZero() {
			fmt.Fprintf(u.Out, "%s   %s\n", u.Dim("Last used:"), meta.LastUsedAt.Local().Format(time.RFC1123))
		}
	}

	if bInfo, bErr := browser.DetectBrowser(opts.BrowserPath); bErr != nil {
		fmt.Fprintf(u.Out, "%s     %s\n", u.Dim("Browser:"), u.RedB(fmt.Sprintf("Error (%v)", bErr)))
	} else if bInfo.Managed {
		fmt.Fprintf(u.Out, "%s     %s\n", u.Dim("Browser:"), u.Cyan(bInfo.Name))
	} else {
		fmt.Fprintf(u.Out, "%s     %s %s\n", u.Dim("Browser:"), u.Green(bInfo.Name), u.Dim("("+bInfo.Path+")"))
	}

	if ffmpegPath, fErr := browser.DetectFFmpeg(); fErr != nil {
		fmt.Fprintf(u.Out, "%s      %s\n", u.Dim("FFmpeg:"), u.RedB("Not found")+" "+u.Dim("("+fErr.Error()+")"))
	} else {
		fmt.Fprintf(u.Out, "%s      %s\n", u.Dim("FFmpeg:"), u.Green(ffmpegPath))
	}

	if opts.Verify {
		spin := u.StartSpinner(fmt.Sprintf("%s Verifying live Hudl session...", u.TagAuth()))
		ok, finalURL, vErr := browser.VerifySession(ctx, browser.LaunchOptions{
			BrowserPath: opts.BrowserPath,
			Verbose:     opts.Verbose,
			LogWriter:   u.Err,
			UI:          u,
		})
		spin.Stop("")
		if vErr != nil {
			return fmt.Errorf("verify session: %w", vErr)
		}
		if ok {
			fmt.Fprintf(u.Out, "%s  %s %s\n", u.Dim("Live check:"), u.GreenB("✓ Authenticated"), u.Dim("("+finalURL+")"))
		} else {
			fmt.Fprintf(u.Out, "%s  %s %s\n", u.Dim("Live check:"), u.Yellow("Expired or not signed in"), u.Dim("— run 'hudlexporter login'"))
		}
	}

	return nil
}

func runExport(ctx context.Context, urls []string, opts Options, u *ui.UI, prog *progress.Emitter) error {
	if opts.FromJSON != "" {
		res, err := hudl.LoadExtractSnapshot(opts.FromJSON)
		if err != nil {
			return err
		}
		if opts.Angle != "" {
			res, err = hudl.ApplyAngleSelection(res, opts.Angle)
			if err != nil {
				return err
			}
		}
		return processExtractResult(ctx, res, opts, u, prog)
	}

	for _, rawURL := range urls {
		parsed, err := hudl.ParseURL(rawURL)
		if err != nil {
			return err
		}

		prog.Emit(progress.Event{Event: "extract_start", URL: parsed.Normalized})
		result, err := hudl.Extract(ctx, parsed, hudl.ExtractOptions{
			BrowserPath:    opts.BrowserPath,
			Angle:          opts.Angle,
			ShowBrowser:    opts.ShowBrowser,
			NonInteractive: opts.NonInteractive,
			Quiet:          opts.JSONOutput || opts.ProgressJSON,
			Verbose:        opts.Verbose,
			DebugDump:      opts.DebugDump,
			Timeout:        time.Duration(opts.TimeoutSec) * time.Second,
			LogWriter:      u.Err,
			UI:             u,
		})
		if err != nil {
			return err
		}

		if opts.SaveExtract != "" {
			if err := hudl.SaveExtractSnapshot(opts.SaveExtract, result); err != nil {
				return err
			}
		}

		prog.Emit(progress.Event{Event: "extract_done", Title: result.Title, Clips: len(result.Clips)})

		if err := processExtractResult(ctx, result, opts, u, prog); err != nil {
			return err
		}
	}

	return nil
}

func processExtractResult(ctx context.Context, result *hudl.ExtractResult, opts Options, u *ui.UI, prog *progress.Emitter) error {
	if opts.ListClips && opts.JSONOutput {
		enc := json.NewEncoder(u.Out)
		enc.SetEscapeHTML(false)
		return enc.Encode(result)
	}

	if !opts.ProgressJSON {
		fmt.Fprintf(u.Out, "\n%s %s %s\n",
			u.Bold("Title:"),
			u.Bold(result.Title),
			u.Dim(fmt.Sprintf("(%d clip%s found)", len(result.Clips), plural(len(result.Clips)))),
		)
	}

	if opts.ListClips {
		printClipTable(u, result.Clips)
		return nil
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
		LogWriter: u.Err,
		UI:        u,
		Progress:  prog,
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

	if !opts.ProgressJSON {
		fmt.Fprintln(u.Err)
	}
	for i, clip := range selected {
		dlOpts.ClipStepIndex = i + 1
		dlOpts.ClipStepTotal = len(selected)

		if prog.Enabled() {
			prog.Emit(progress.Event{
				Event:     "clip_start",
				Index:     i + 1,
				Total:     len(selected),
				ClipIndex: clip.Index,
				Title:     clip.Title,
				Angle:     clip.Angle,
				Duration:  clip.EffectiveDuration(),
			})
		} else {
			timing := ""
			if clip.IsTimeSliced() {
				timing = u.Dim(fmt.Sprintf(" (%s -> %s · %.1fs)", formatDuration(clip.StartTime), formatDuration(clip.EndTime), clip.EffectiveDuration()))
			} else if d := clip.EffectiveDuration(); d > 0 {
				timing = u.Dim(fmt.Sprintf(" (%s)", formatDuration(d)))
			}
			angleTag := ""
			if clip.Angle != "" {
				angleTag = " " + u.Dim("["+clip.Angle+"]")
			}
			fmt.Fprintf(u.Err, "%s %s%s%s\n", u.TagStep(i+1, len(selected)), u.Bold(clip.Title), angleTag, timing)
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

	var finalFiles []string
	if opts.Merge && len(downloadedFiles) > 1 {
		mergedPath := resolveMergedOutputPath(opts.OutputDir, opts.Output, result.Title)
		if err := downloader.MergeClips(ctx, downloadedFiles, mergedPath, dlOpts); err != nil {
			return err
		}
		finalFiles = []string{mergedPath}
		if !opts.ProgressJSON {
			fmt.Fprintln(u.Out)
			fmt.Fprintf(u.Out, "%s\n", u.GreenB(fmt.Sprintf("✓ Exported %s%s", mergedPath, fileSizeSuffix(mergedPath))))
		}
	} else {
		finalFiles = downloadedFiles
		if !opts.ProgressJSON {
			fmt.Fprintln(u.Out)
			if len(downloadedFiles) == 1 {
				fmt.Fprintf(u.Out, "%s\n", u.GreenB(fmt.Sprintf("✓ Exported %s%s", downloadedFiles[0], fileSizeSuffix(downloadedFiles[0]))))
			} else {
				fmt.Fprintf(u.Out, "%s\n", u.GreenB(fmt.Sprintf("✓ Exported %d clips.", len(downloadedFiles))))
			}
		}
	}

	if prog.Enabled() {
		var totalBytes int64
		for _, f := range finalFiles {
			if info, err := os.Stat(f); err == nil {
				totalBytes += info.Size()
			}
		}
		prog.Emit(progress.Event{
			Event: "done",
			Files: finalFiles,
			Bytes: totalBytes,
		})
	}

	return nil
}

func emitError(u *ui.UI, prog *progress.Emitter, err error) {
	if prog.Enabled() {
		code := "ERROR"
		if errors.Is(err, hudl.ErrAuthRequired) {
			code = "AUTH_REQUIRED"
		}
		prog.Emit(progress.Event{
			Event:   "error",
			Code:    code,
			Message: err.Error(),
		})
		return
	}
	printError(u, err)
}

func fileSizeSuffix(path string) string {
	info, err := os.Stat(path)
	if err != nil || info.Size() <= 0 {
		return ""
	}
	return fmt.Sprintf(" (%s)", ui.FormatBytes(info.Size()))
}

func printError(u *ui.UI, err error) {
	msg := err.Error()
	fmt.Fprintf(u.Err, "\n%s %s\n", u.RedB("✗ Error:"), msg)

	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "ffmpeg not found"):
		fmt.Fprintf(u.Err, "  %s\n", u.Dim("Install ffmpeg: 'brew install ffmpeg' (Mac) or 'winget install Gyan.FFmpeg' (Windows)."))
	case strings.Contains(lower, "not a hudl.com"):
		fmt.Fprintf(u.Err, "  %s\n", u.Dim("Open the video or playlist in your browser and copy the full hudl.com address."))
	case strings.Contains(lower, "camera angle"):
		fmt.Fprintf(u.Err, "  %s\n", u.Dim("Run with --list-clips first to see the exact camera angle names."))
	}
}

func resolveMergedOutputPath(outputDir, template, gameTitle string) string {
	tmpl := template
	if tmpl == "" {
		tmpl = downloader.DefaultSingleTemplate
	}
	dummy := hudl.Clip{Index: 1, Title: gameTitle}
	return downloader.ResolveOutputPath(outputDir, tmpl, gameTitle, dummy, 1)
}

func printClipTable(u *ui.UI, clips []hudl.Clip) {
	fmt.Fprintf(u.Out, "\n%s\n", u.Dim(fmt.Sprintf("%-4s %-6s %-10s %-19s %-10s %s", "#", "FMT", "DURATION", "RANGE", "ANGLE", "TITLE")))
	fmt.Fprintf(u.Out, "%s\n", u.Dim(fmt.Sprintf("%-4s %-6s %-10s %-19s %-10s %s", "---", "----", "--------", "-----------------", "--------", "-----")))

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
		idxStr := u.Cyan(fmt.Sprintf("%-4d", c.Index))
		fmt.Fprintf(u.Out, "%s %-6s %-10s %-19s %-10s %s\n", idxStr, strings.ToUpper(c.Format), dur, rng, angle, c.Title)
	}
	if len(angleHint) > 1 {
		fmt.Fprintf(u.Out, "\n%s %s %s\n",
			u.Dim("Available camera angles:"),
			strings.Join(angleHint, ", "),
			u.Dim("(use --angle <name> or --angle all)"),
		)
	}
	fmt.Fprintln(u.Out)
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
      --no-color        Disable colored terminal output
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
