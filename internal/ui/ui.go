package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	ansiReset   = "\033[0m"
	ansiBold    = "\033[1m"
	ansiDim     = "\033[2m"
	ansiRed     = "\033[31m"
	ansiGreen   = "\033[32m"
	ansiYellow  = "\033[33m"
	ansiBlue    = "\033[34m"
	ansiMagenta = "\033[35m"
	ansiCyan    = "\033[36m"
	ansiPurple  = "\033[95m"
	ansiBrightB = "\033[94m"
	ansiBrightG = "\033[92m"
	ansiBrightC = "\033[96m"
	ansiGray    = "\033[90m"
)

// UI manages colorized terminal output, progress bars, and spinners with safe TTY/NO_COLOR fallbacks.
type UI struct {
	Out         io.Writer
	Err         io.Writer
	Color       bool
	Interactive bool
}

// New constructs a UI bound to stdout and stderr.
// Colors and interactive spinners are automatically disabled when piped, when TERM=dumb,
// when NO_COLOR is set, or when noColor is true.
func New(stdout, stderr io.Writer, noColor bool) *UI {
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}

	interactive := EnableANSI(stderr) || EnableANSI(stdout)
	color := interactive

	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		color = false
		interactive = false
	}
	if os.Getenv("NO_COLOR") != "" || noColor {
		color = false
	}
	if os.Getenv("FORCE_COLOR") != "" && !noColor {
		color = true
	}

	return &UI{
		Out:         stdout,
		Err:         stderr,
		Color:       color,
		Interactive: interactive,
	}
}

func (u *UI) wrap(code, s string) string {
	if u == nil || !u.Color || s == "" {
		return s
	}
	return code + s + ansiReset
}

func (u *UI) Bold(s string) string    { return u.wrap(ansiBold, s) }
func (u *UI) Dim(s string) string     { return u.wrap(ansiGray, s) }
func (u *UI) Green(s string) string   { return u.wrap(ansiBrightG, s) }
func (u *UI) GreenB(s string) string  { return u.wrap(ansiBold+ansiBrightG, s) }
func (u *UI) Yellow(s string) string  { return u.wrap(ansiYellow, s) }
func (u *UI) Cyan(s string) string    { return u.wrap(ansiBrightC, s) }
func (u *UI) Blue(s string) string    { return u.wrap(ansiBrightB, s) }
func (u *UI) Purple(s string) string  { return u.wrap(ansiPurple, s) }
func (u *UI) Magenta(s string) string { return u.wrap(ansiMagenta, s) }
func (u *UI) RedB(s string) string    { return u.wrap(ansiBold+ansiRed, s) }

// Semantic tags matching the visual hierarchy.
func (u *UI) TagAuth() string     { return u.Yellow("[auth]") }
func (u *UI) TagExtract() string  { return u.Cyan("[extract]") }
func (u *UI) TagMerge() string    { return u.Magenta("[merge]") }
func (u *UI) TagStep(i, n int) string {
	return u.Purple(fmt.Sprintf("[%d/%d]", i, n))
}

// ProgressBar renders a clean visual bar like "██████████████░░░░░░░░  64%".
func (u *UI) ProgressBar(fraction float64, width int) string {
	if width <= 0 {
		width = 22
	}
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}
	filled := int(fraction*float64(width) + 0.5)
	if filled > width {
		filled = width
	}
	pct := int(fraction*100 + 0.5)

	fillStr := strings.Repeat("█", filled)
	emptyStr := strings.Repeat("░", width-filled)
	if u != nil && u.Color {
		return u.Cyan(fillStr) + u.Dim(emptyStr) + fmt.Sprintf(" %s", u.Bold(fmt.Sprintf("%3d%%", pct)))
	}
	return fmt.Sprintf("[%s%s] %3d%%", strings.Repeat("#", filled), strings.Repeat("-", width-filled), pct)
}

// ClearLine returns the carriage return + erase-to-end-of-line sequence on interactive TTYs.
func (u *UI) ClearLine() string {
	if u != nil && u.Interactive {
		return "\r\033[K"
	}
	return "\r"
}

// Spinner runs an animated spinner on stderr until Stop() is called.
type Spinner struct {
	ui     *UI
	label  string
	done   chan struct{}
	closed chan struct{}
	once   sync.Once
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// StartSpinner starts a live spinner in interactive terminals, or prints one plain line otherwise.
func (u *UI) StartSpinner(label string) *Spinner {
	s := &Spinner{
		ui:     u,
		label:  label,
		done:   make(chan struct{}),
		closed: make(chan struct{}),
	}
	if u == nil || !u.Interactive {
		if u != nil && u.Err != nil {
			fmt.Fprintf(u.Err, "%s\n", label)
		}
		close(s.closed)
		return s
	}

	go func() {
		defer close(s.closed)
		ticker := time.NewTicker(90 * time.Millisecond)
		defer ticker.Stop()
		idx := 0
		for {
			frame := u.Cyan(spinnerFrames[idx%len(spinnerFrames)])
			fmt.Fprintf(u.Err, "\r\033[K%s %s", frame, label)
			idx++
			select {
			case <-s.done:
				fmt.Fprint(u.Err, "\r\033[K")
				return
			case <-ticker.C:
			}
		}
	}()
	return s
}

// Stop terminates the spinner cleanly and optionally prints a final status line.
func (s *Spinner) Stop(finalLine string) {
	if s == nil {
		return
	}
	s.once.Do(func() {
		close(s.done)
		<-s.closed
		if finalLine != "" && s.ui != nil && s.ui.Err != nil {
			fmt.Fprintln(s.ui.Err, finalLine)
		}
	})
}

// FormatBytes formats a byte count into human-readable units.
func FormatBytes(b int64) string {
	const (
		kiB = 1024
		miB = 1024 * kiB
		giB = 1024 * miB
	)
	switch {
	case b >= giB:
		return fmt.Sprintf("%.2f GiB", float64(b)/giB)
	case b >= miB:
		return fmt.Sprintf("%.1f MiB", float64(b)/miB)
	case b >= kiB:
		return fmt.Sprintf("%.1f KiB", float64(b)/kiB)
	default:
		return fmt.Sprintf("%d B", b)
	}
}
