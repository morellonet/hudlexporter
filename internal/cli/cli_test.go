package cli

import (
	"reflect"
	"testing"
)

func TestParseArgsFlexibleOrdering(t *testing.T) {
	// Flags AFTER URL (just like yt-dlp users commonly type)
	opts, pos, err := ParseArgs([]string{
		"https://www.hudl.com/video/3/123/456",
		"-o", "game.mp4",
		"-P", "/tmp/hudl",
		"--clips", "1,3-5",
		"--merge",
		"-q", "720p",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(pos, []string{"https://www.hudl.com/video/3/123/456"}) {
		t.Fatalf("positional = %v", pos)
	}
	if opts.Output != "game.mp4" || opts.OutputDir != "/tmp/hudl" || opts.Clips != "1,3-5" || !opts.Merge || opts.Quality != "720p" {
		t.Fatalf("unexpected opts: %+v", opts)
	}

	// Flags BEFORE URL with = syntax
	opts2, pos2, err := ParseArgs([]string{
		"--list-clips",
		"--timeout=40",
		"https://www.hudl.com/library/999",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !opts2.ListClips || opts2.TimeoutSec != 40 || len(pos2) != 1 {
		t.Fatalf("unexpected opts2=%+v pos2=%v", opts2, pos2)
	}
}
