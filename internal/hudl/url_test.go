package hudl

import (
	"reflect"
	"testing"
)

func TestParseURL(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantType URLType
		wantHost string
		wantID   string
		wantClip string
		wantErr  bool
	}{
		{
			name:     "standard video url",
			input:    "https://www.hudl.com/video/3/123456/65a1b2c3d4e5f6",
			wantType: URLTypeVideo,
			wantHost: "www.hudl.com",
			wantID:   "65a1b2c3d4e5f6",
		},
		{
			name:     "url without scheme and with quotes",
			input:    `  "www.hudl.com/library/999888?clip=42"  `,
			wantType: URLTypeLibrary,
			wantHost: "www.hudl.com",
			wantID:   "999888",
			wantClip: "42",
		},
		{
			name:     "app hudl watch url",
			input:    "https://app.hudl.com/team/v3/12345/watch/playlist-abc",
			wantType: URLTypeWatch,
			wantHost: "app.hudl.com",
			wantID:   "playlist-abc",
		},
		{
			name:    "reject non-hudl domain",
			input:   "https://youtube.com/watch?v=abc",
			wantErr: true,
		},
		{
			name:    "reject identity login domain",
			input:   "https://identity.hudl.com/u/login",
			wantErr: true,
		},
		{
			name:    "reject empty input",
			input:   "   ",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseURL(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %+v", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.input, err)
			}
			if got.Type != tc.wantType {
				t.Errorf("Type = %q, want %q", got.Type, tc.wantType)
			}
			if got.Host != tc.wantHost {
				t.Errorf("Host = %q, want %q", got.Host, tc.wantHost)
			}
			if got.IDHint != tc.wantID {
				t.Errorf("IDHint = %q, want %q", got.IDHint, tc.wantID)
			}
			if got.ClipHint != tc.wantClip {
				t.Errorf("ClipHint = %q, want %q", got.ClipHint, tc.wantClip)
			}
		})
	}
}

func TestParseClipSelection(t *testing.T) {
	tests := []struct {
		spec    string
		total   int
		want    []int
		wantErr bool
	}{
		{"", 4, []int{1, 2, 3, 4}, false},
		{"all", 3, []int{1, 2, 3}, false},
		{"2", 5, []int{2}, false},
		{"1,3-5,3", 6, []int{1, 3, 4, 5}, false},
		{"-2,5-", 6, []int{1, 2, 5, 6}, false},
		{"0", 5, nil, true},
		{"6", 5, nil, true},
		{"4-2", 5, nil, true},
		{"abc", 5, nil, true},
	}

	for _, tc := range tests {
		got, err := ParseClipSelection(tc.spec, tc.total)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseClipSelection(%q, %d): expected error, got %v", tc.spec, tc.total, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseClipSelection(%q, %d): unexpected error: %v", tc.spec, tc.total, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ParseClipSelection(%q, %d) = %v, want %v", tc.spec, tc.total, got, tc.want)
		}
	}
}

func TestExtractClipsFromJSON(t *testing.T) {
	payload := []byte(`{
		"playlist": {
			"title": "Varsity vs Central",
			"clips": [
				{
					"clipId": "c1",
					"title": "Q1 Kickoff",
					"duration": 18.5,
					"mp4Url": "https://vi.hudl.com/c1_720p.mp4",
					"hlsUrl": "https://vi.hudl.com/c1/master.m3u8"
				},
				{
					"clipId": "c2",
					"title": "Q1 Touchdown",
					"duration": 24.0,
					"videoUrl": "https://vi.hudl.com/c2_1080p.mp4"
				}
			]
		}
	}`)

	clips := extractClipsFromJSON(map[string][]byte{
		"https://www.hudl.com/api/v3/playlist/123": payload,
	}, map[string]string{"Referer": "https://www.hudl.com/library/123"})

	if len(clips) != 2 {
		t.Fatalf("expected 2 clips, got %d: %+v", len(clips), clips)
	}
	if clips[0].Format != "hls" || clips[0].Title != "Q1 Kickoff" {
		t.Errorf("clip 0 mismatch: %+v", clips[0])
	}
	if clips[1].Format != "mp4" || clips[1].Resolution != 1080 || clips[1].Title != "Q1 Touchdown" {
		t.Errorf("clip 1 mismatch: %+v", clips[1])
	}
}

func TestExtractHudlGraphQLPlaylist(t *testing.T) {
	payload := []byte(`{
		"data": {
			"playlistsByIds": [
				{
					"id": "Playlist1",
					"title": "Jake",
					"clips": {
						"items": [
							{
								"id": "Clip1",
								"internalId": "abc1",
								"title": "Clip at 1:40:35",
								"description": "Varsity Soccer",
								"startTimeMs": 6035283,
								"endTimeMs": 6086177,
								"defaultStreamId": "S1",
								"streams": [
									{
										"id": "S1",
										"name": "Tactical",
										"status": "Ready",
										"absolutePlaybackUri": "https://vi.hudl.com:443/81471/246854/d27/vid1/video.ondemand.m3u8?v=1#startOffsetMs=6035283&durationMs=50894"
									},
									{
										"id": "S2",
										"name": "Left",
										"status": "Ready",
										"absolutePlaybackUri": "https://vi.hudl.com:443/81471/246854/d28/vid2/video.ondemand.m3u8?v=2#startOffsetMs=6035283&durationMs=50894"
									}
								]
							}
						]
					}
				}
			]
		}
	}`)

	title, clips, err := extractHudlGraphQL([]capturedJSON{{URL: "https://www.hudl.com/api/graphql/query", Body: payload}}, "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if title != "Jake" {
		t.Errorf("title = %q, want Jake", title)
	}
	if len(clips) != 1 {
		t.Fatalf("expected 1 clip, got %d", len(clips))
	}
	c := clips[0]
	if c.Angle != "Tactical" {
		t.Errorf("angle = %q, want Tactical", c.Angle)
	}
	if !c.IsTimeSliced() {
		t.Errorf("expected IsTimeSliced() == true")
	}
	if c.StartTime < 6035 || c.StartTime > 6036 || c.EffectiveDuration() < 50.8 || c.EffectiveDuration() > 51.0 {
		t.Errorf("unexpected timing: start=%v end=%v dur=%v", c.StartTime, c.EndTime, c.EffectiveDuration())
	}
	if c.StreamURL != "https://vi.hudl.com/81471/246854/d27/vid1/video.ondemand.m3u8?v=1" {
		t.Errorf("StreamURL = %q (expected fragment and :443 stripped)", c.StreamURL)
	}

	// Selecting a specific camera angle
	_, leftClips, err := extractHudlGraphQL([]capturedJSON{{URL: "https://www.hudl.com/api/graphql/query", Body: payload}}, "left", nil)
	if err != nil || len(leftClips) != 1 || leftClips[0].Angle != "Left" {
		t.Fatalf("angle=left failed: err=%v clips=%+v", err, leftClips)
	}

	// Selecting all camera angles
	_, allClips, err := extractHudlGraphQL([]capturedJSON{{URL: "https://www.hudl.com/api/graphql/query", Body: payload}}, "all", nil)
	if err != nil || len(allClips) != 2 {
		t.Fatalf("angle=all failed: err=%v clips=%+v", err, allClips)
	}
}

func TestFilterRedundantVariantPlaylistsOndemand(t *testing.T) {
	media := []*interceptedMedia{
		{URL: "https://vi.hudl.com/81471/246854/d27/abc/video.ondemand.m3u8?v=1", Format: "hls"},
		{URL: "https://vi.hudl.com/81471/246854/d27/abc/abc_125.ondemand.m3u8?v=2", Format: "hls"},
	}
	filtered := filterRedundantVariantPlaylists(media)
	if len(filtered) != 1 || filtered[0].URL != media[0].URL {
		t.Fatalf("expected only master ondemand playlist, got %+v", filtered)
	}
}

func TestExtractSnapshotAndAngleReselection(t *testing.T) {
	orig := &ExtractResult{
		Title:     "Varsity Soccer",
		SourceURL: "https://app.hudl.com/watch/team/1/analyze?v=abc",
		Clips: []Clip{
			{
				Index:           1,
				Title:           "Goal 1",
				Angle:           "Tactical",
				AvailableAngles: []string{"Tactical", "Left"},
				AllStreams: []AngleStream{
					{Name: "Tactical", StreamURL: "https://vi.hudl.com/tactical.m3u8", Format: "hls", Default: true},
					{Name: "Left", StreamURL: "https://vi.hudl.com/left.m3u8", Format: "hls"},
				},
				StreamURL: "https://vi.hudl.com/tactical.m3u8",
				Format:    "hls",
				Cookies:   "session=secret-cookie",
			},
		},
	}

	snapPath := t.TempDir() + "/snap.json"
	if err := SaveExtractSnapshot(snapPath, orig); err != nil {
		t.Fatalf("SaveExtractSnapshot: %v", err)
	}

	loaded, err := LoadExtractSnapshot(snapPath)
	if err != nil {
		t.Fatalf("LoadExtractSnapshot: %v", err)
	}
	if loaded.Clips[0].Cookies != "session=secret-cookie" {
		t.Fatalf("expected cookies to survive private snapshot round-trip, got %q", loaded.Clips[0].Cookies)
	}

	leftOnly, err := ApplyAngleSelection(loaded, "left")
	if err != nil || len(leftOnly.Clips) != 1 || leftOnly.Clips[0].StreamURL != "https://vi.hudl.com/left.m3u8" {
		t.Fatalf("ApplyAngleSelection(left) failed: err=%v clips=%+v", err, leftOnly)
	}

	allAngles, err := ApplyAngleSelection(loaded, "all")
	if err != nil || len(allAngles.Clips) != 2 {
		t.Fatalf("ApplyAngleSelection(all) failed: err=%v clips=%+v", err, allAngles)
	}
}
