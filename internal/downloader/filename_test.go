package downloader

import (
	"path/filepath"
	"testing"

	"github.com/morellonet/hudlexporter/internal/hudl"
)

func TestSanitizePathSegment(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"Varsity vs. Central: 10/12/2026", "Varsity vs. Central- 10-12-2026"},
		{"  hello   world...  ", "hello world"},
		{"..", "untitled"},
		{"", "untitled"},
		{`a<b>c:d"e/f\g|h?i*j`, "a-b-c-d-e-f-g-h-i-j"},
	}

	for _, tc := range tests {
		if got := SanitizePathSegment(tc.in); got != tc.want {
			t.Errorf("SanitizePathSegment(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolveOutputPath(t *testing.T) {
	clip := hudl.Clip{Index: 3, ID: "abc", Title: "Q2 Pass Play", Angle: "Sideline"}

	single := ResolveOutputPath("/tmp/out", "", "Varsity Game", clip, 1)
	wantSingle := filepath.Join("/tmp/out", "Varsity Game.mp4")
	if single != wantSingle {
		t.Errorf("single = %q, want %q", single, wantSingle)
	}

	multi := ResolveOutputPath("/tmp/out", "", "Varsity Game", clip, 5)
	wantMulti := filepath.Join("/tmp/out", "Varsity Game", "003 - Q2 Pass Play.mp4")
	if multi != wantMulti {
		t.Errorf("multi = %q, want %q", multi, wantMulti)
	}

	// Literal filename with multiple clips automatically gets _003 suffix to avoid overwriting.
	multiLiteral := ResolveOutputPath("", "mygame.mp4", "Varsity Game", clip, 5)
	if multiLiteral != "mygame_003.mp4" {
		t.Errorf("multiLiteral = %q, want %q", multiLiteral, "mygame_003.mp4")
	}
}
