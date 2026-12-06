package progress

import (
	"encoding/json"
	"io"
	"sync"
)

// Event represents a structured NDJSON progress event emitted when --progress-json is enabled.
type Event struct {
	Event     string   `json:"event"`
	URL       string   `json:"url,omitempty"`
	Title     string   `json:"title,omitempty"`
	Clips     int      `json:"clips,omitempty"`
	Index     int      `json:"index,omitempty"`
	Total     int      `json:"total,omitempty"`
	ClipIndex int      `json:"clip_index,omitempty"`
	Angle     string   `json:"angle,omitempty"`
	Duration  float64  `json:"duration,omitempty"`
	Percent   float64  `json:"percent,omitempty"`
	Bytes     int64    `json:"bytes,omitempty"`
	TotalByte int64    `json:"total_bytes,omitempty"`
	Speed     string   `json:"speed,omitempty"`
	Output    string   `json:"output,omitempty"`
	Files     []string `json:"files,omitempty"`
	Message   string   `json:"message,omitempty"`
	Code      string   `json:"code,omitempty"`
}

// Emitter writes thread-safe newline-delimited JSON progress events.
type Emitter struct {
	mu      sync.Mutex
	w       io.Writer
	enabled bool
}

// New creates a progress emitter. When enabled is false, Emit is a no-op.
func New(w io.Writer, enabled bool) *Emitter {
	return &Emitter{w: w, enabled: enabled && w != nil}
}

// Enabled reports whether structured progress emission is active.
func (e *Emitter) Enabled() bool {
	return e != nil && e.enabled
}

// Emit writes a single Event as one JSON line.
func (e *Emitter) Emit(ev Event) {
	if e == nil || !e.enabled {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	enc := json.NewEncoder(e.w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(ev)
}
