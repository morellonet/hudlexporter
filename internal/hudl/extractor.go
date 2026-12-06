package hudl

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/morellonet/hudlexporter/internal/browser"
	"github.com/morellonet/hudlexporter/internal/config"
	"github.com/morellonet/hudlexporter/internal/ui"
)

const EnvNonInteractive = "HUDLEXPORTER_NONINTERACTIVE"

// ExtractOptions configures how Hudl pages and clips are extracted.
type ExtractOptions struct {
	BrowserPath    string
	Angle          string // Optional camera angle name (e.g. "Tactical", "Left", "Center", "Right", or "all")
	ShowBrowser    bool
	NonInteractive bool
	Quiet          bool
	Verbose        bool
	DebugDump      bool
	Timeout        time.Duration
	LogWriter      io.Writer
	UI             *ui.UI
}

type interceptedMedia struct {
	URL     string
	Format  string // "hls" or "mp4"
	Headers map[string]string
	Order   int
}

type pendingJSON struct {
	RequestID proto.NetworkRequestID
	URL       string
}

type capturedJSON struct {
	URL  string
	Body []byte
}

// Extract loads a Hudl URL using the persisted authenticated browser session and discovers
// downloadable video/clip streams (HLS .m3u8 or direct .mp4).
// If the user is not signed in (or their session expired), it automatically opens a visible
// browser window for one-time Hudl sign-in and then continues extraction.
func Extract(ctx context.Context, parsed *ParsedURL, opts ExtractOptions) (*ExtractResult, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = 25 * time.Second
	}
	if opts.LogWriter == nil {
		opts.LogWriter = os.Stderr
	}
	if opts.UI == nil {
		opts.UI = ui.New(os.Stdout, opts.LogWriter, false)
	}

	res, needsLogin, err := extractOnce(ctx, parsed, opts, !opts.ShowBrowser)
	if err != nil {
		return nil, err
	}
	if !needsLogin {
		return res, nil
	}

	nonInteractive := opts.NonInteractive || strings.TrimSpace(os.Getenv(EnvNonInteractive)) == "1" || strings.EqualFold(strings.TrimSpace(os.Getenv(EnvNonInteractive)), "true")
	if nonInteractive {
		return nil, ErrAuthRequired
	}

	// Seamless interactive login fallback: open visible browser directly to the target URL
	// so Hudl redirects through identity.hudl.com and lands right back on the video/library page.
	fmt.Fprintf(opts.LogWriter, "%s Hudl sign-in required for this page.\n", opts.UI.TagAuth())
	if _, err := browser.InteractiveLogin(ctx, parsed.Normalized, browser.LaunchOptions{
		BrowserPath: opts.BrowserPath,
		Verbose:     opts.Verbose,
		LogWriter:   opts.LogWriter,
		UI:          opts.UI,
	}, 5*time.Minute); err != nil {
		return nil, err
	}

	fmt.Fprintf(opts.LogWriter, "%s Resuming extraction with saved session...\n", opts.UI.TagExtract())
	res, needsLogin, err = extractOnce(ctx, parsed, opts, !opts.ShowBrowser)
	if err != nil {
		return nil, err
	}
	if needsLogin {
		return nil, fmt.Errorf("still redirected to Hudl sign-in after login; verify your account has access to this video or try 'hudlexporter login'")
	}
	return res, nil
}

func extractOnce(ctx context.Context, parsed *ParsedURL, opts ExtractOptions, headless bool) (*ExtractResult, bool, error) {
	logf := func(format string, args ...any) {
		if opts.Verbose && opts.LogWriter != nil {
			fmt.Fprintf(opts.LogWriter, "[extract] "+format+"\n", args...)
		}
	}

	sess, err := browser.Launch(ctx, browser.LaunchOptions{
		Headless:    headless,
		BrowserPath: opts.BrowserPath,
		Verbose:     opts.Verbose,
		LogWriter:   opts.LogWriter,
	})
	if err != nil {
		return nil, false, err
	}
	defer sess.Close()

	// Create blank tab first so we can attach CDP network listeners before navigating.
	page, err := sess.Browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		return nil, false, fmt.Errorf("create browser tab: %w", err)
	}

	if err := (proto.NetworkEnable{}).Call(page); err != nil {
		return nil, false, fmt.Errorf("enable network monitoring: %w", err)
	}

	var (
		mu             sync.Mutex
		mediaByURL     = make(map[string]*interceptedMedia)
		reqHeaders     = make(map[proto.NetworkRequestID]map[string]string)
		jsonPending    = make(map[proto.NetworkRequestID]string)
		jsonCompleted  []pendingJSON
		jsonPayloads   []capturedJSON
		mediaSeq       int
	)

	stopEvents := page.EachEvent(
		func(e *proto.NetworkRequestWillBeSent) {
			rawURL := e.Request.URL
			hdrs := normalizeHeaders(e.Request.Headers)

			mu.Lock()
			reqHeaders[e.RequestID] = hdrs
			if format, ok := classifyMediaURL(rawURL, ""); ok {
				if _, exists := mediaByURL[rawURL]; !exists {
					mediaSeq++
					mediaByURL[rawURL] = &interceptedMedia{
						URL:     rawURL,
						Format:  format,
						Headers: hdrs,
						Order:   mediaSeq,
					}
					logf("captured %s request: %s", format, redactURL(rawURL))
				}
			}
			mu.Unlock()
		},
		func(e *proto.NetworkResponseReceived) {
			rawURL := e.Response.URL
			mime := strings.ToLower(e.Response.MIMEType)

			mu.Lock()
			defer mu.Unlock()

			if format, ok := classifyMediaURL(rawURL, mime); ok {
				if _, exists := mediaByURL[rawURL]; !exists {
					mediaSeq++
					mediaByURL[rawURL] = &interceptedMedia{
						URL:     rawURL,
						Format:  format,
						Headers: reqHeaders[e.RequestID],
						Order:   mediaSeq,
					}
					logf("captured %s response (%s): %s", format, mime, redactURL(rawURL))
				}
				return
			}

			if e.Response.Status >= 200 && e.Response.Status < 300 && isInterestingJSONResponse(rawURL, mime) {
				jsonPending[e.RequestID] = rawURL
			}
		},
		func(e *proto.NetworkLoadingFinished) {
			mu.Lock()
			u, ok := jsonPending[e.RequestID]
			if ok {
				delete(jsonPending, e.RequestID)
				jsonCompleted = append(jsonCompleted, pendingJSON{
					RequestID: e.RequestID,
					URL:       u,
				})
			}
			mu.Unlock()
		},
	)
	eventDone := make(chan struct{})
	go func() {
		defer close(eventDone)
		stopEvents()
	}()
	defer func() {
		// Closing session/page terminates EachEvent cleanly.
	}()

	var spin *ui.Spinner
	if opts.Verbose {
		fmt.Fprintf(opts.LogWriter, "%s Loading %s\n", opts.UI.TagExtract(), parsed.Normalized)
	} else if !opts.Quiet {
		spin = opts.UI.StartSpinner(fmt.Sprintf("%s Loading %s", opts.UI.TagExtract(), opts.UI.Dim(parsed.Normalized)))
	}
	defer func() {
		if spin != nil {
			spin.Stop("")
		}
	}()

	if err := page.Navigate(parsed.Normalized); err != nil {
		return nil, false, fmt.Errorf("navigate to %s: %w", parsed.Normalized, err)
	}

	// Wait for page + player + XHR responses to load, checking along the way for auth redirects.
	deadline := time.Now().Add(opts.Timeout)
	playClicked := false
	firstMediaAt := time.Time{}

	for time.Now().Before(deadline) {
		info, err := page.Info()
		if err != nil {
			if ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
			return nil, false, fmt.Errorf("browser tab closed unexpectedly: %w", err)
		}

		if browser.IsLoginURL(info.URL) {
			logf("redirected to login URL: %s", info.URL)
			return nil, true, nil
		}

		mu.Lock()
		mediaCount := len(mediaByURL)
		jsonCount := len(jsonCompleted)
		mu.Unlock()

		if mediaCount > 0 && firstMediaAt.IsZero() {
			firstMediaAt = time.Now()
		}

		// Once we have media (or several API JSON payloads) and 3 seconds have passed for
		// sibling playlist/clip API requests to finish, we can stop waiting early.
		if !firstMediaAt.IsZero() && time.Since(firstMediaAt) >= 3*time.Second {
			break
		}

		// If nothing has triggered playback after 6 seconds, gently try triggering the player.
		if !playClicked && mediaCount == 0 && time.Until(deadline) < opts.Timeout-6*time.Second {
			playClicked = true
			logf("no media request yet (json responses: %d); attempting to trigger video player...", jsonCount)
			triggerVideoPlayer(page)
		}

		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}

	// Final auth redirect check (handles delayed client-side SPA redirects to identity.hudl.com).
	finalInfo, err := page.Info()
	if err != nil {
		return nil, false, fmt.Errorf("read final page info: %w", err)
	}
	if browser.IsLoginURL(finalInfo.URL) {
		return nil, true, nil
	}

	// Fetch completed JSON response bodies over CDP.
	mu.Lock()
	completedCopy := append([]pendingJSON(nil), jsonCompleted...)
	mu.Unlock()

	for _, item := range completedCopy {
		bodyRes, bErr := proto.NetworkGetResponseBody{RequestID: item.RequestID}.Call(page)
		if bErr != nil {
			continue
		}
		var raw []byte
		if bodyRes.Base64Encoded {
			raw, _ = base64.StdEncoding.DecodeString(bodyRes.Body)
		} else {
			raw = []byte(bodyRes.Body)
		}
		if len(raw) > 0 && looksLikeMediaJSON(raw) {
			jsonPayloads = append(jsonPayloads, capturedJSON{URL: item.URL, Body: raw})
			logf("inspected media JSON: %s (%d bytes)", redactURL(item.URL), len(raw))
		}
	}

	// Inspect DOM for title, <video>/<source> elements, og:video, and embedded JSON state.
	pageTitle := extractPageTitle(page, parsed)
	domVideoSrcs := extractDOMMediaURLs(page)
	userAgent := extractUserAgent(page)

	// Pull cookies from the browser so downloader / ffmpeg can authenticate CDN requests.
	allCookies := fetchAllCookies(page)

	// Build clip list from structured JSON payloads first (best for multi-clip games & library playlists).
	defaultHeaders := map[string]string{
		"Referer":    finalInfo.URL,
		"Origin":     originOf(finalInfo.URL),
		"User-Agent": userAgent,
	}

	gqlTitle, clips, err := extractHudlGraphQL(jsonPayloads, opts.Angle, defaultHeaders)
	if err != nil {
		return nil, false, err
	}
	if gqlTitle != "" {
		pageTitle = gqlTitle
	}
	if len(clips) == 0 {
		clips = extractClipsFromJSONPayloads(jsonPayloads, defaultHeaders)
	}

	// Merge / fall back to intercepted network media requests and DOM sources.
	mu.Lock()
	netMedia := make([]*interceptedMedia, 0, len(mediaByURL))
	for _, m := range mediaByURL {
		netMedia = append(netMedia, m)
	}
	mu.Unlock()
	sort.Slice(netMedia, func(i, j int) bool { return netMedia[i].Order < netMedia[j].Order })

	clips = mergeNetworkAndDOMMedia(clips, netMedia, domVideoSrcs, pageTitle, defaultHeaders)

	// Attach matching cookies and finalize 1-based clip numbering.
	for i := range clips {
		clips[i].Index = i + 1
		if clips[i].Title == "" {
			if len(clips) == 1 {
				clips[i].Title = pageTitle
			} else {
				clips[i].Title = fmt.Sprintf("Clip %03d", clips[i].Index)
			}
		}
		if clips[i].Headers == nil {
			clips[i].Headers = copyHeaders(defaultHeaders)
		}
		if clips[i].Headers["User-Agent"] == "" && userAgent != "" {
			clips[i].Headers["User-Agent"] = userAgent
		}
		if clips[i].Headers["Referer"] == "" {
			clips[i].Headers["Referer"] = finalInfo.URL
		}
		if clips[i].Headers["Origin"] == "" {
			clips[i].Headers["Origin"] = originOf(finalInfo.URL)
		}
		clips[i].Cookies = cookieHeaderForURL(allCookies, clips[i].StreamURL)
	}

	// Update LastUsedAt in session metadata if present.
	if meta, err := config.LoadSessionMeta(); err == nil && meta != nil {
		meta.LastUsedAt = time.Now().UTC()
		meta.LastURL = finalInfo.URL
		_ = config.SaveSessionMeta(meta)
	}

	result := &ExtractResult{
		Title:     pageTitle,
		SourceURL: parsed.Normalized,
		FinalURL:  finalInfo.URL,
		URLType:   parsed.Type,
		Clips:     clips,
	}

	if opts.DebugDump {
		debugInfo := &DebugInfo{
			DOMVideoSrcs: domVideoSrcs,
		}
		for _, m := range netMedia {
			debugInfo.InterceptedMedia = append(debugInfo.InterceptedMedia, fmt.Sprintf("[%s] %s", m.Format, redactURL(m.URL)))
		}
		for _, p := range jsonPayloads {
			ru := redactURL(p.URL)
			debugInfo.JSONEndpoints = append(debugInfo.JSONEndpoints, fmt.Sprintf("%s (%d bytes)", ru, len(p.Body)))
			var parsedBody any
			if json.Unmarshal(p.Body, &parsedBody) == nil {
				debugInfo.JSONPayloads = append(debugInfo.JSONPayloads, DebugPayload{
					URL:  ru,
					Body: parsedBody,
				})
			}
		}
		result.Debug = debugInfo
	}

	if len(clips) == 0 {
		if opts.DebugDump {
			_ = writeDebugDump("debug-extract.json", result)
		}
		return result, false, fmt.Errorf(
			"no downloadable video streams found on %s (try running with --show-browser to verify playback, or --debug-dump to inspect captured endpoints)",
			finalInfo.URL,
		)
	}

	if opts.DebugDump {
		if err := writeDebugDump("debug-extract.json", result); err == nil {
			fmt.Fprintf(opts.LogWriter, "[debug] Wrote redacted extraction diagnostics to debug-extract.json\n")
		}
	}

	return result, false, nil
}

func writeDebugDump(path string, result *ExtractResult) error {
	// Shallow-copy clips with sensitive header values redacted before writing to disk.
	safe := *result
	safe.Clips = make([]Clip, len(result.Clips))
	for i, c := range result.Clips {
		c.Cookies = ""
		if len(c.Headers) > 0 {
			redacted := make(map[string]string, len(c.Headers))
			for k, v := range c.Headers {
				kl := strings.ToLower(k)
				if kl == "authorization" || kl == "cookie" || strings.Contains(kl, "token") {
					redacted[k] = "<redacted>"
				} else {
					redacted[k] = v
				}
			}
			c.Headers = redacted
		}
		safe.Clips[i] = c
	}
	data, err := json.MarshalIndent(safe, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

func classifyMediaURL(rawURL, mime string) (string, bool) {
	lower := strings.ToLower(rawURL)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return "", false
	}

	// Ignore individual HLS/DASH segments, images, sprites, subtitles, and analytics beacons.
	pathOnly := lower
	if idx := strings.IndexAny(pathOnly, "?#"); idx != -1 {
		pathOnly = pathOnly[:idx]
	}
	ignoredExts := []string{".ts", ".m4s", ".vtt", ".srt", ".jpg", ".jpeg", ".png", ".webp", ".gif", ".svg", ".css", ".js", ".woff", ".woff2"}
	for _, ext := range ignoredExts {
		if strings.HasSuffix(pathOnly, ext) {
			return "", false
		}
	}
	if strings.Contains(lower, "sprite") || strings.Contains(lower, "thumbnail") || strings.Contains(lower, "thumb_") || strings.Contains(lower, "poster") {
		return "", false
	}

	if strings.HasSuffix(pathOnly, ".m3u8") ||
		strings.Contains(lower, ".m3u8?") ||
		strings.Contains(mime, "mpegurl") {
		return "hls", true
	}

	if strings.HasSuffix(pathOnly, ".mp4") ||
		strings.Contains(lower, ".mp4?") ||
		strings.HasSuffix(pathOnly, ".m4v") ||
		strings.Contains(mime, "video/mp4") {
		return "mp4", true
	}

	return "", false
}

func isInterestingJSONResponse(rawURL, mime string) bool {
	if !strings.Contains(mime, "json") {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host != "hudl.com" && !strings.HasSuffix(host, ".hudl.com") {
		return false
	}
	lower := strings.ToLower(rawURL)
	// Skip obvious telemetry/analytics/logging/i18n endpoints
	for _, noise := range []string{"analytics", "telemetry", "sentry", "datadog", "launchdarkly", "segment", "metrics", "notifications", "/i18n/", "translation-sets", "localization"} {
		if strings.Contains(lower, noise) {
			return false
		}
	}
	return true
}

func looksLikeMediaJSON(raw []byte) bool {
	s := strings.ToLower(string(raw))
	return strings.Contains(s, ".m3u8") ||
		strings.Contains(s, ".mp4") ||
		strings.Contains(s, "videourl") ||
		strings.Contains(s, "hlsurl") ||
		strings.Contains(s, "fileurl") ||
		strings.Contains(s, "streamurl") ||
		strings.Contains(s, "playlist") ||
		strings.Contains(s, "clips") ||
		strings.Contains(s, "moments") ||
		strings.Contains(s, "starttime") ||
		strings.Contains(s, "endtime") ||
		strings.Contains(s, "ondemand")
}

// extractHudlGraphQL parses Hudl's modern GraphQL playlist and video responses
// (used by app.hudl.com/watch/.../analyze), accurately preserving clip time ranges
// (startTimeMs / endTimeMs) and multi-angle streams (Tactical, Left, Center, Right, etc.).
func extractHudlGraphQL(payloads []capturedJSON, anglePref string, defaultHeaders map[string]string) (string, []Clip, error) {
	type gqlStream struct {
		ID                  string `json:"id"`
		Name                string `json:"name"`
		AbsolutePlaybackURI string `json:"absolutePlaybackUri"`
		AlignedPlaybackURL  string `json:"alignedPlaybackUrl"`
		PlaybackURI         string `json:"playbackUri"`
		Status              string `json:"status"`
	}
	type gqlVideoRef struct {
		ID         string  `json:"id"`
		Title      string  `json:"title"`
		Name       string  `json:"name"`
		DurationMs float64 `json:"durationMs"`
	}
	type gqlPlaylistClip struct {
		ID              string      `json:"id"`
		InternalID      string      `json:"internalId"`
		Title           string      `json:"title"`
		Description     string      `json:"description"`
		StartTimeMs     float64     `json:"startTimeMs"`
		EndTimeMs       float64     `json:"endTimeMs"`
		DefaultStreamID string      `json:"defaultStreamId"`
		Streams         []gqlStream `json:"streams"`
		Video           gqlVideoRef `json:"video"`
	}
	type gqlPlaylist struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Clips struct {
			Items []gqlPlaylistClip `json:"items"`
		} `json:"clips"`
	}
	type gqlVideo struct {
		ID              string      `json:"id"`
		Title           string      `json:"title"`
		Name            string      `json:"name"`
		DurationMs      float64     `json:"durationMs"`
		DefaultStreamID string      `json:"defaultStreamId"`
		Streams         []gqlStream `json:"streams"`
	}
	type gqlEnvelope struct {
		Data struct {
			PlaylistsByIDs []gqlPlaylist `json:"playlistsByIds"`
			Playlist       *gqlPlaylist  `json:"playlist"`
			VideosByIDs    []gqlVideo    `json:"videosByIds"`
			Video          *gqlVideo     `json:"video"`
		} `json:"data"`
	}

	pickStreams := func(streams []gqlStream, defaultID string) ([]AngleStream, []AngleStream, []string, error) {
		var ready []AngleStream
		var names []string
		for _, s := range streams {
			if s.Status != "" && !strings.EqualFold(s.Status, "Ready") {
				continue
			}
			rawURI := firstNonEmpty(s.AbsolutePlaybackURI, s.AlignedPlaybackURL)
			cleanURI := normalizeMediaStreamURL(rawURI)
			format, ok := classifyMediaURL(cleanURI, "")
			if !ok {
				continue
			}
			name := strings.TrimSpace(s.Name)
			if name == "" {
				name = fmt.Sprintf("Angle %d", len(ready)+1)
			}
			ready = append(ready, AngleStream{
				ID:        s.ID,
				Name:      name,
				StreamURL: cleanURI,
				Format:    format,
				Default:   defaultID != "" && s.ID == defaultID,
			})
			names = append(names, name)
		}
		if len(ready) == 0 {
			return nil, nil, nil, nil
		}

		pref := strings.TrimSpace(anglePref)
		if strings.EqualFold(pref, "all") {
			return ready, ready, names, nil
		}
		if pref != "" {
			for _, st := range ready {
				if strings.EqualFold(st.Name, pref) {
					return []AngleStream{st}, ready, names, nil
				}
			}
			return nil, ready, names, fmt.Errorf("camera angle %q not found (available: %s)", pref, strings.Join(names, ", "))
		}

		// Default: prefer defaultStreamId, else first ready stream.
		for _, st := range ready {
			if st.Default {
				return []AngleStream{st}, ready, names, nil
			}
		}
		return []AngleStream{ready[0]}, ready, names, nil
	}

	// Pass 1: Playlists (explicit user clips with startTimeMs / endTimeMs)
	for _, p := range payloads {
		var env gqlEnvelope
		if err := json.Unmarshal(p.Body, &env); err != nil {
			continue
		}

		playlists := env.Data.PlaylistsByIDs
		if env.Data.Playlist != nil {
			playlists = append(playlists, *env.Data.Playlist)
		}

		for _, pl := range playlists {
			if len(pl.Clips.Items) == 0 {
				continue
			}
			var clips []Clip
			for _, item := range pl.Clips.Items {
				chosen, allStreams, allAngles, err := pickStreams(item.Streams, item.DefaultStreamID)
				if err != nil {
					return "", nil, err
				}
				if len(chosen) == 0 {
					continue
				}

				startSec := item.StartTimeMs / 1000.0
				endSec := item.EndTimeMs / 1000.0
				// Fallback: inspect #startOffsetMs=...&durationMs=... fragment if startTimeMs/endTimeMs were omitted.
				if endSec <= startSec && len(item.Streams) > 0 {
					if fStart, fDur, ok := parseMediaFragment(item.Streams[0].AbsolutePlaybackURI); ok {
						startSec = fStart
						endSec = fStart + fDur
					}
				}
				durSec := 0.0
				if endSec > startSec {
					durSec = endSec - startSec
				} else if item.Video.DurationMs > 0 {
					durSec = item.Video.DurationMs / 1000.0
				}

				for _, st := range chosen {
					clipTitle := strings.TrimSpace(item.Title)
					if clipTitle == "" {
						clipTitle = strings.TrimSpace(item.Description)
					}
					clips = append(clips, Clip{
						ID:              firstNonEmpty(item.InternalID, item.ID),
						Title:           clipTitle,
						Description:     strings.TrimSpace(item.Description),
						Angle:           st.Name,
						AvailableAngles: allAngles,
						AllStreams:      allStreams,
						StartTime:       startSec,
						EndTime:         endSec,
						Duration:        durSec,
						StreamURL:       st.StreamURL,
						Format:          st.Format,
						Resolution:      inferResolution(st.StreamURL, nil),
						Headers:         copyHeaders(defaultHeaders),
					})
				}
			}
			if len(clips) > 0 {
				return strings.TrimSpace(pl.Title), clips, nil
			}
		}
	}

	// Pass 2: Full-game / single video GraphQL objects (videosByIds / video)
	for _, p := range payloads {
		var env gqlEnvelope
		if err := json.Unmarshal(p.Body, &env); err != nil {
			continue
		}

		videos := env.Data.VideosByIDs
		if env.Data.Video != nil {
			videos = append(videos, *env.Data.Video)
		}

		for _, v := range videos {
			if len(v.Streams) == 0 {
				continue
			}
			chosen, allStreams, allAngles, err := pickStreams(v.Streams, v.DefaultStreamID)
			if err != nil {
				return "", nil, err
			}
			if len(chosen) == 0 {
				continue
			}
			title := firstNonEmpty(v.Title, v.Name)
			durSec := v.DurationMs / 1000.0
			var clips []Clip
			for _, st := range chosen {
				clips = append(clips, Clip{
					ID:              v.ID,
					Title:           title,
					Angle:           st.Name,
					AvailableAngles: allAngles,
					AllStreams:      allStreams,
					Duration:        durSec,
					StreamURL:       st.StreamURL,
					Format:          st.Format,
					Resolution:      inferResolution(st.StreamURL, nil),
					Headers:         copyHeaders(defaultHeaders),
				})
			}
			if len(clips) > 0 {
				return title, clips, nil
			}
		}
	}

	return "", nil, nil
}

// normalizeMediaStreamURL strips URL fragments (like #startOffsetMs=...) and redundant :443/:80 ports.
func normalizeMediaStreamURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		if idx := strings.IndexByte(rawURL, '#'); idx != -1 {
			return rawURL[:idx]
		}
		return rawURL
	}
	u.Fragment = ""
	if u.Scheme == "https" && strings.HasSuffix(u.Host, ":443") {
		u.Host = strings.TrimSuffix(u.Host, ":443")
	} else if u.Scheme == "http" && strings.HasSuffix(u.Host, ":80") {
		u.Host = strings.TrimSuffix(u.Host, ":80")
	}
	return u.String()
}

// parseMediaFragment extracts startOffsetMs and durationMs from Hudl URL fragments
// like "#startOffsetMs=6035283&durationMs=50894".
func parseMediaFragment(rawURL string) (startSec, durSec float64, ok bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Fragment == "" {
		return 0, 0, false
	}
	vals, err := url.ParseQuery(u.Fragment)
	if err != nil {
		return 0, 0, false
	}
	startMs, err1 := strconv.ParseFloat(vals.Get("startOffsetMs"), 64)
	durMs, err2 := strconv.ParseFloat(vals.Get("durationMs"), 64)
	if err1 != nil || err2 != nil || durMs <= 0 {
		return 0, 0, false
	}
	return startMs / 1000.0, durMs / 1000.0, true
}

// extractClipsFromJSONPayloads recursively scans captured Hudl JSON API payloads for structured
// video/clip objects containing HLS (.m3u8) or MP4 (.mp4) URLs.
func extractClipsFromJSONPayloads(payloads []capturedJSON, defaultHeaders map[string]string) []Clip {
	var candidates []Clip
	seenURL := make(map[string]struct{})

	for _, p := range payloads {
		var parsed any
		if err := json.Unmarshal(p.Body, &parsed); err != nil {
			continue
		}
		walkJSONForClips(parsed, defaultHeaders, &candidates, seenURL)
	}

	// Group by clip ID (if multiple renditions/resolutions exist for the same clip) and pick best.
	return deduplicateBestClips(candidates)
}

// extractClipsFromJSON is kept as a helper for unit tests and map-based callers.
func extractClipsFromJSON(jsonBodies map[string][]byte, defaultHeaders map[string]string) []Clip {
	endpoints := make([]string, 0, len(jsonBodies))
	for u := range jsonBodies {
		endpoints = append(endpoints, u)
	}
	sort.Strings(endpoints)

	payloads := make([]capturedJSON, 0, len(endpoints))
	for _, u := range endpoints {
		payloads = append(payloads, capturedJSON{URL: u, Body: jsonBodies[u]})
	}
	return extractClipsFromJSONPayloads(payloads, defaultHeaders)
}

func walkJSONForClips(node any, defaultHeaders map[string]string, out *[]Clip, seenURL map[string]struct{}) {
	switch v := node.(type) {
	case []any:
		for _, elem := range v {
			walkJSONForClips(elem, defaultHeaders, out, seenURL)
		}
	case map[string]any:
		// Check if this object directly describes a clip/video with a media URL.
		if clip, ok := extractClipFromObject(v, defaultHeaders); ok {
			if _, exists := seenURL[clip.StreamURL]; !exists {
				seenURL[clip.StreamURL] = struct{}{}
				*out = append(*out, clip)
			}
		}
		// Continue walking child structures (sorted keys for deterministic clip order).
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			walkJSONForClips(v[k], defaultHeaders, out, seenURL)
		}
	}
}

func extractClipFromObject(obj map[string]any, defaultHeaders map[string]string) (Clip, bool) {
	// Look for direct URL string fields in this object, preferring HLS master playlists over MP4.
	var bestURL, bestFormat string
	var bestRes int

	urlFields := []string{
		"hlsUrl", "hls_url", "hls", "masterUrl", "manifestUrl", "playlistUrl",
		"videoUrl", "video_url", "streamUrl", "stream_url", "mediaUrl", "media_url",
		"fileUrl", "file_url", "mp4Url", "mp4_url", "mp4", "url", "src", "uri", "file",
	}

	// Case-insensitive lookup map for the object.
	lowerMap := make(map[string]any, len(obj))
	for k, val := range obj {
		lowerMap[strings.ToLower(k)] = val
	}

	for _, field := range urlFields {
		val, ok := lowerMap[strings.ToLower(field)]
		if !ok {
			continue
		}
		str, ok := val.(string)
		if !ok || str == "" {
			continue
		}
		format, isMedia := classifyMediaURL(str, "")
		if !isMedia {
			continue
		}
		res := inferResolution(str, lowerMap)
		if bestURL == "" || preferStream(format, res, bestFormat, bestRes) {
			bestURL = str
			bestFormat = format
			bestRes = res
		}
	}

	if bestURL == "" {
		return Clip{}, false
	}

	clip := Clip{
		ID:         stringField(lowerMap, "clipid", "clip_id", "momentid", "moment_id", "videoid", "video_id", "id"),
		Title:      stringField(lowerMap, "title", "name", "clipname", "clip_name", "displayname", "display_name", "label", "description"),
		Angle:      stringField(lowerMap, "anglename", "angle_name", "angle", "camera", "viewname"),
		Duration:   floatField(lowerMap, "duration", "durationseconds", "duration_seconds", "length"),
		StreamURL:  bestURL,
		Format:     bestFormat,
		Resolution: bestRes,
		Headers:    copyHeaders(defaultHeaders),
	}

	return clip, true
}

func preferStream(newFmt string, newRes int, curFmt string, curRes int) bool {
	if newFmt == "hls" && curFmt != "hls" {
		return true
	}
	if newFmt == curFmt && newRes > curRes {
		return true
	}
	return false
}

var resolutionRe = regexp.MustCompile(`(?i)(?:^|[^0-9])(2160|1440|1080|720|540|480|360)p?(?:$|[^0-9])`)

func inferResolution(rawURL string, lowerMap map[string]any) int {
	for _, key := range []string{"height", "resolution", "verticalresolution", "videoheight"} {
		if v, ok := lowerMap[key]; ok {
			switch n := v.(type) {
			case float64:
				if n > 0 {
					return int(n)
				}
			case string:
				if m := resolutionRe.FindStringSubmatch(n); len(m) == 2 {
					if parsed, err := strconv.Atoi(m[1]); err == nil {
						return parsed
					}
				}
			}
		}
	}
	if m := resolutionRe.FindStringSubmatch(rawURL); len(m) == 2 {
		if parsed, err := strconv.Atoi(m[1]); err == nil {
			return parsed
		}
	}
	return 0
}

func deduplicateBestClips(candidates []Clip) []Clip {
	if len(candidates) == 0 {
		return nil
	}

	// Keep order of first appearance; if two entries share the same non-empty ID+Angle, pick the best stream.
	type key struct {
		id    string
		angle string
	}
	byKey := make(map[key]int)
	var result []Clip

	for _, c := range candidates {
		if c.ID != "" {
			k := key{id: c.ID, angle: strings.ToLower(c.Angle)}
			if idx, exists := byKey[k]; exists {
				if preferStream(c.Format, c.Resolution, result[idx].Format, result[idx].Resolution) {
					if c.Title == "" {
						c.Title = result[idx].Title
					}
					if c.Duration == 0 {
						c.Duration = result[idx].Duration
					}
					result[idx] = c
				}
				continue
			}
			byKey[k] = len(result)
		}
		result = append(result, c)
	}
	return result
}

func mergeNetworkAndDOMMedia(
	jsonClips []Clip,
	netMedia []*interceptedMedia,
	domSrcs []string,
	pageTitle string,
	defaultHeaders map[string]string,
) []Clip {
	// Filter out HLS variant/sub-playlists if we already have a master playlist from the same directory.
	filteredNet := filterRedundantVariantPlaylists(netMedia)

	if len(jsonClips) > 0 {
		// Enrich JSON clips with captured request headers if an exact URL match was seen on the network.
		netByURL := make(map[string]*interceptedMedia, len(filteredNet))
		for _, m := range filteredNet {
			netByURL[m.URL] = m
		}
		for i := range jsonClips {
			if m, ok := netByURL[jsonClips[i].StreamURL]; ok && len(m.Headers) > 0 {
				jsonClips[i].Headers = mergeHeaders(defaultHeaders, m.Headers)
			}
		}
		return jsonClips
	}

	seen := make(map[string]struct{})
	var clips []Clip

	for _, m := range filteredNet {
		if _, ok := seen[m.URL]; ok {
			continue
		}
		seen[m.URL] = struct{}{}
		clips = append(clips, Clip{
			Title:      pageTitle,
			StreamURL:  m.URL,
			Format:     m.Format,
			Resolution: inferResolution(m.URL, nil),
			Headers:    mergeHeaders(defaultHeaders, m.Headers),
		})
	}

	for _, src := range domSrcs {
		format, ok := classifyMediaURL(src, "")
		if !ok {
			continue
		}
		if _, exists := seen[src]; exists {
			continue
		}
		seen[src] = struct{}{}
		clips = append(clips, Clip{
			Title:      pageTitle,
			StreamURL:  src,
			Format:     format,
			Resolution: inferResolution(src, nil),
			Headers:    copyHeaders(defaultHeaders),
		})
	}

	return clips
}

// filterRedundantVariantPlaylists avoids returning both a master .m3u8 (e.g. master.m3u8, video.ondemand.m3u8)
// and its child rendition playlists (e.g. 6d27_125.ondemand.m3u8) as separate clips.
func filterRedundantVariantPlaylists(media []*interceptedMedia) []*interceptedMedia {
	isMasterHLS := func(rawURL string) bool {
		u, err := url.Parse(rawURL)
		pathLower := strings.ToLower(rawURL)
		if err == nil {
			pathLower = strings.ToLower(u.Path)
		}
		base := pathLower
		if idx := strings.LastIndex(base, "/"); idx != -1 {
			base = base[idx+1:]
		}
		return strings.Contains(base, "master") ||
			base == "index.m3u8" ||
			base == "playlist.m3u8" ||
			base == "video.ondemand.m3u8" ||
			base == "video.ondemand.aligned.m3u8"
	}

	masterDirs := make(map[string]bool)
	for _, m := range media {
		if m.Format != "hls" {
			continue
		}
		if isMasterHLS(m.URL) {
			masterDirs[urlDir(m.URL)] = true
		}
	}

	if len(masterDirs) == 0 {
		return media
	}

	out := make([]*interceptedMedia, 0, len(media))
	for _, m := range media {
		if m.Format == "hls" && !isMasterHLS(m.URL) && masterDirs[urlDir(m.URL)] {
			continue
		}
		out = append(out, m)
	}
	return out
}

func urlDir(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	idx := strings.LastIndex(u.Path, "/")
	if idx == -1 {
		return u.Host
	}
	return u.Host + u.Path[:idx]
}

func triggerVideoPlayer(page *rod.Page) {
	_, _ = page.Eval(`() => {
		const selectors = [
			'button[aria-label*="Play" i]',
			'button[title*="Play" i]',
			'[data-qa-id*="play" i]',
			'.vjs-big-play-button',
			'.play-button',
			'video'
		];
		for (const sel of selectors) {
			const el = document.querySelector(sel);
			if (el) {
				if (el.tagName === 'VIDEO' && typeof el.play === 'function') {
					el.muted = true;
					el.play().catch(() => {});
				} else {
					el.click();
				}
				return true;
			}
		}
		return false;
	}`)
}

func extractPageTitle(page *rod.Page, parsed *ParsedURL) string {
	res, err := page.Eval(`() => {
		const og = document.querySelector('meta[property="og:title"]');
		if (og && og.content && og.content.trim()) return og.content.trim();
		const h1 = document.querySelector('h1');
		if (h1 && h1.textContent && h1.textContent.trim()) return h1.textContent.trim();
		return document.title || '';
	}`)
	if err == nil {
		title := strings.TrimSpace(res.Value.Str())
		for _, suffix := range []string{" • Hudl", " · Hudl", " - Hudl", " | Hudl", " - Hudl Video", " | Hudl Video"} {
			title = strings.TrimSuffix(title, suffix)
		}
		title = strings.TrimSpace(title)
		if title != "" && !strings.EqualFold(title, "Hudl") {
			return title
		}
	}
	if parsed.IDHint != "" {
		return "hudl-" + parsed.IDHint
	}
	return "hudl-video"
}

func extractDOMMediaURLs(page *rod.Page) []string {
	res, err := page.Eval(`() => {
		const urls = new Set();
		document.querySelectorAll('video, source').forEach(el => {
			if (el.currentSrc && el.currentSrc.startsWith('http')) urls.add(el.currentSrc);
			if (el.src && el.src.startsWith('http')) urls.add(el.src);
		});
		document.querySelectorAll('meta[property="og:video"], meta[property="og:video:url"], meta[property="og:video:secure_url"]').forEach(el => {
			if (el.content && el.content.startsWith('http')) urls.add(el.content);
		});
		return Array.from(urls);
	}`)
	if err != nil {
		return nil
	}
	arr := res.Value.Arr()
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s := strings.TrimSpace(item.Str()); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func extractUserAgent(page *rod.Page) string {
	res, err := page.Eval(`() => navigator.userAgent || ''`)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(res.Value.Str())
}

func fetchAllCookies(page *rod.Page) []*proto.NetworkCookie {
	res, err := (proto.NetworkGetAllCookies{}).Call(page)
	if err != nil || res == nil {
		return nil
	}
	return res.Cookies
}

func cookieHeaderForURL(cookies []*proto.NetworkCookie, targetURL string) string {
	u, err := url.Parse(targetURL)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	var parts []string
	for _, c := range cookies {
		domain := strings.ToLower(strings.TrimPrefix(c.Domain, "."))
		if domain == "" {
			continue
		}
		if host == domain || strings.HasSuffix(host, "."+domain) {
			parts = append(parts, c.Name+"="+c.Value)
		}
	}
	return strings.Join(parts, "; ")
}

func normalizeHeaders(raw proto.NetworkHeaders) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		val := strings.TrimSpace(v.Str())
		if val == "" {
			continue
		}
		switch strings.ToLower(k) {
		case "referer", "origin", "user-agent", "authorization":
			out[canonicalHeaderKey(k)] = val
		}
	}
	return out
}

func canonicalHeaderKey(k string) string {
	switch strings.ToLower(k) {
	case "referer":
		return "Referer"
	case "origin":
		return "Origin"
	case "user-agent":
		return "User-Agent"
	case "authorization":
		return "Authorization"
	default:
		return k
	}
}

func copyHeaders(src map[string]string) map[string]string {
	if len(src) == 0 {
		return make(map[string]string)
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func mergeHeaders(base, override map[string]string) map[string]string {
	out := copyHeaders(base)
	for k, v := range override {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

func originOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "https://www.hudl.com"
	}
	return u.Scheme + "://" + u.Host
}

func redactURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := u.Query()
	for k := range q {
		kl := strings.ToLower(k)
		if strings.Contains(kl, "sig") || strings.Contains(kl, "token") || strings.Contains(kl, "key") || strings.Contains(kl, "policy") || strings.Contains(kl, "auth") {
			q.Set(k, "<redacted>")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func stringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch s := v.(type) {
			case string:
				if strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			case float64:
				if s != 0 {
					return strconv.FormatInt(int64(s), 10)
				}
			}
		}
	}
	return ""
}

func floatField(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch n := v.(type) {
			case float64:
				if n > 0 {
					return n
				}
			case string:
				if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil && f > 0 {
					return f
				}
			}
		}
	}
	return 0
}
