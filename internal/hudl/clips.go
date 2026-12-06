package hudl

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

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
	StartTime       float64           `json:"start_time_seconds,omitempty"`
	EndTime         float64           `json:"end_time_seconds,omitempty"`
	Duration        float64           `json:"duration_seconds,omitempty"`
	StreamURL       string            `json:"stream_url"`
	Format          string            `json:"format"` // "hls" or "mp4"
	Resolution      int               `json:"resolution,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	Cookies         string            `json:"-"` // Sensitive: never serialized to debug dumps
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
