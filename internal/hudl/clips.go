package hudl

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// ErrAuthRequired indicates that the target Hudl page requires an authenticated Hudl session.
var ErrAuthRequired = errors.New("hudl authentication required")

// AngleStream represents one camera angle stream available for a clip or full game.
type AngleStream struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	StreamURL string `json:"stream_url"`
	Format    string `json:"format"` // "hls" or "mp4"
	Default   bool   `json:"default,omitempty"`
}

// Clip represents a downloadable Hudl video or individual clip within a game/playlist.
type Clip struct {
	Index           int               `json:"index"` // 1-based clip index
	ID              string            `json:"id,omitempty"`
	Title           string            `json:"title"`
	Description     string            `json:"description,omitempty"`
	Angle           string            `json:"angle,omitempty"`
	AvailableAngles []string          `json:"available_angles,omitempty"`
	AllStreams      []AngleStream     `json:"all_streams,omitempty"`
	StartTime       float64           `json:"start_time_seconds,omitempty"`
	EndTime         float64           `json:"end_time_seconds,omitempty"`
	Duration        float64           `json:"duration_seconds,omitempty"`
	StreamURL       string            `json:"stream_url"`
	Format          string            `json:"format"` // "hls" or "mp4"
	Resolution      int               `json:"resolution,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	Cookies         string            `json:"-"` // Sensitive: never serialized to stdout/debug dumps
}

// IsTimeSliced reports whether this clip represents a time range inside a longer stream.
func (c Clip) IsTimeSliced() bool {
	return c.EndTime > c.StartTime
}

// EffectiveDuration returns the clip duration in seconds (EndTime-StartTime if sliced, else Duration).
func (c Clip) EffectiveDuration() float64 {
	if c.EndTime > c.StartTime {
		return c.EndTime - c.StartTime
	}
	return c.Duration
}

// ExtractResult holds the discovered media metadata for a Hudl URL.
type ExtractResult struct {
	Title     string     `json:"title"`
	SourceURL string     `json:"source_url"`
	FinalURL  string     `json:"final_url"`
	URLType   URLType    `json:"url_type"`
	Clips     []Clip     `json:"clips"`
	Debug     *DebugInfo `json:"debug,omitempty"`
}

// DebugPayload stores a redacted API JSON response for troubleshooting.
type DebugPayload struct {
	URL  string `json:"url"`
	Body any    `json:"body"`
}

// DebugInfo stores redacted diagnostic info when --debug-dump is enabled.
type DebugInfo struct {
	InterceptedMedia []string       `json:"intercepted_media"`
	JSONEndpoints    []string       `json:"json_endpoints"`
	JSONPayloads     []DebugPayload `json:"json_payloads,omitempty"`
	DOMVideoSrcs     []string       `json:"dom_video_srcs"`
}

// ParseClipSelection parses a user-friendly 1-based clip selection spec such as:
//   - "" or "all"   -> all clips 1..total
//   - "3"           -> [3]
//   - "1,3,5"       -> [1, 3, 5]
//   - "2-5"         -> [2, 3, 4, 5]
//   - "1,4-6,9-"    -> [1, 4, 5, 6, 9..total]
//   - "-3"          -> [1, 2, 3]
func ParseClipSelection(spec string, total int) ([]int, error) {
	if total <= 0 {
		return nil, fmt.Errorf("no clips available to select")
	}

	spec = strings.TrimSpace(strings.ToLower(spec))
	if spec == "" || spec == "all" {
		all := make([]int, total)
		for i := 0; i < total; i++ {
			all[i] = i + 1
		}
		return all, nil
	}

	selected := make(map[int]struct{})
	parts := strings.Split(spec, ",")

	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		if strings.Contains(part, "-") {
			bounds := strings.Split(part, "-")
			if len(bounds) != 2 {
				return nil, fmt.Errorf("invalid clip range %q", part)
			}
			startStr := strings.TrimSpace(bounds[0])
			endStr := strings.TrimSpace(bounds[1])

			start := 1
			end := total
			var err error

			if startStr != "" {
				start, err = strconv.Atoi(startStr)
				if err != nil {
					return nil, fmt.Errorf("invalid clip number %q in range %q", startStr, part)
				}
			}
			if endStr != "" {
				end, err = strconv.Atoi(endStr)
				if err != nil {
					return nil, fmt.Errorf("invalid clip number %q in range %q", endStr, part)
				}
			}

			if start < 1 || end < 1 || start > total || end > total {
				return nil, fmt.Errorf("clip range %q is out of bounds (available: 1-%d)", part, total)
			}
			if start > end {
				return nil, fmt.Errorf("invalid clip range %q: start (%d) is greater than end (%d)", part, start, end)
			}

			for i := start; i <= end; i++ {
				selected[i] = struct{}{}
			}
		} else {
			n, err := strconv.Atoi(part)
			if err != nil {
				return nil, fmt.Errorf("invalid clip number %q", part)
			}
			if n < 1 || n > total {
				return nil, fmt.Errorf("clip %d is out of bounds (available: 1-%d)", n, total)
			}
			selected[n] = struct{}{}
		}
	}

	if len(selected) == 0 {
		return nil, fmt.Errorf("clip selection %q matched no clips", spec)
	}

	result := make([]int, 0, len(selected))
	for idx := range selected {
		result = append(result, idx)
	}
	sort.Ints(result)
	return result, nil
}

// snapshotClip mirrors Clip with Cookies included for private server-side --save-extract / --from-json files.
type snapshotClip struct {
	Clip
	SavedCookies string `json:"cookies,omitempty"`
}

type extractSnapshot struct {
	Title     string         `json:"title"`
	SourceURL string         `json:"source_url"`
	FinalURL  string         `json:"final_url"`
	URLType   URLType        `json:"url_type"`
	Clips     []snapshotClip `json:"clips"`
}

// SaveExtractSnapshot persists an ExtractResult (including per-clip cookies) to a private 0600 file
// so subsequent --from-json exports can skip relaunching Chromium.
func SaveExtractSnapshot(path string, res *ExtractResult) error {
	if res == nil {
		return fmt.Errorf("nil extract result")
	}
	snap := extractSnapshot{
		Title:     res.Title,
		SourceURL: res.SourceURL,
		FinalURL:  res.FinalURL,
		URLType:   res.URLType,
		Clips:     make([]snapshotClip, len(res.Clips)),
	}
	for i, c := range res.Clips {
		snap.Clips[i] = snapshotClip{Clip: c, SavedCookies: c.Cookies}
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("marshal extract snapshot: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write extract snapshot %q: %w", path, err)
	}
	return nil
}

// LoadExtractSnapshot reads a previously saved ExtractResult snapshot from disk.
func LoadExtractSnapshot(path string) (*ExtractResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read extract snapshot %q: %w", path, err)
	}
	var snap extractSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("parse extract snapshot %q: %w", path, err)
	}
	res := &ExtractResult{
		Title:     snap.Title,
		SourceURL: snap.SourceURL,
		FinalURL:  snap.FinalURL,
		URLType:   snap.URLType,
		Clips:     make([]Clip, len(snap.Clips)),
	}
	for i, sc := range snap.Clips {
		c := sc.Clip
		c.Cookies = sc.SavedCookies
		if c.Index <= 0 {
			c.Index = i + 1
		}
		res.Clips[i] = c
	}
	return res, nil
}

// ApplyAngleSelection re-applies an --angle preference ("", "Left", "all") to a loaded ExtractResult
// using each clip's stored AllStreams without needing to relaunch the browser.
func ApplyAngleSelection(res *ExtractResult, anglePref string) (*ExtractResult, error) {
	pref := strings.TrimSpace(anglePref)
	if res == nil || pref == "" {
		return res, nil
	}

	out := *res
	out.Clips = make([]Clip, 0, len(res.Clips))

	for _, c := range res.Clips {
		if len(c.AllStreams) == 0 {
			out.Clips = append(out.Clips, c)
			continue
		}
		if strings.EqualFold(pref, "all") {
			for _, st := range c.AllStreams {
				clone := c
				clone.Angle = st.Name
				clone.StreamURL = st.StreamURL
				clone.Format = st.Format
				out.Clips = append(out.Clips, clone)
			}
			continue
		}
		matched := false
		for _, st := range c.AllStreams {
			if strings.EqualFold(st.Name, pref) {
				clone := c
				clone.Angle = st.Name
				clone.StreamURL = st.StreamURL
				clone.Format = st.Format
				out.Clips = append(out.Clips, clone)
				matched = true
				break
			}
		}
		if !matched {
			return nil, fmt.Errorf("camera angle %q not found (available: %s)", pref, strings.Join(c.AvailableAngles, ", "))
		}
	}

	for i := range out.Clips {
		out.Clips[i].Index = i + 1
	}
	return &out, nil
}
