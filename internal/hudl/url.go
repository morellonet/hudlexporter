package hudl

import (
	"fmt"
	"net/url"
	"strings"
)

// URLType classifies the kind of Hudl URL pasted by the user.
type URLType string

const (
	URLTypeVideo   URLType = "video"
	URLTypeWatch   URLType = "watch"
	URLTypeLibrary URLType = "library"
	URLTypeOther   URLType = "other"
)

// ParsedURL holds the validated and normalized Hudl URL and parsed hints.
type ParsedURL struct {
	Raw        string
	Normalized string
	Host       string
	Path       string
	Type       URLType
	IDHint     string
	ClipHint   string
}

// ParseURL cleans, normalizes, and validates a Hudl URL pasted from a browser address bar.
func ParseURL(input string) (*ParsedURL, error) {
	cleaned := strings.TrimSpace(input)
	cleaned = strings.Trim(cleaned, `"'<>`)
	cleaned = strings.TrimSpace(cleaned)

	if cleaned == "" {
		return nil, fmt.Errorf("empty URL")
	}

	if !strings.Contains(cleaned, "://") {
		cleaned = "https://" + cleaned
	}

	u, err := url.Parse(cleaned)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", input, err)
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q (expected http or https)", u.Scheme)
	}

	host := strings.ToLower(u.Hostname())
	if host != "hudl.com" && !strings.HasSuffix(host, ".hudl.com") {
		return nil, fmt.Errorf("URL host %q is not a hudl.com address", host)
	}

	if host == "identity.hudl.com" {
		return nil, fmt.Errorf("that looks like a Hudl login URL (%s); please paste the video or library page URL instead", host)
	}

	// Prefer HTTPS
	u.Scheme = "https"

	pathLower := strings.ToLower(u.Path)
	segments := nonEmptySegments(u.Path)

	urlType := URLTypeOther
	idHint := ""

	switch {
	case strings.HasPrefix(pathLower, "/video/") || strings.HasPrefix(pathLower, "/v/"):
		urlType = URLTypeVideo
		if len(segments) > 0 {
			idHint = segments[len(segments)-1]
		}
	case strings.Contains(pathLower, "/watch"):
		urlType = URLTypeWatch
		if len(segments) > 0 {
			idHint = segments[len(segments)-1]
		}
	case strings.Contains(pathLower, "/library"):
		urlType = URLTypeLibrary
		if len(segments) > 0 {
			idHint = segments[len(segments)-1]
		}
	default:
		if len(segments) > 0 {
			idHint = segments[len(segments)-1]
		}
	}

	q := u.Query()
	clipHint := firstNonEmpty(q.Get("clip"), q.Get("clipId"), q.Get("clip_id"), q.Get("moment"), q.Get("m"))
	if idHint == "" || idHint == "watch" || idHint == "library" {
		if qid := firstNonEmpty(q.Get("v"), q.Get("video"), q.Get("videoId"), q.Get("playlist"), q.Get("id")); qid != "" {
			idHint = qid
		}
	}

	return &ParsedURL{
		Raw:        input,
		Normalized: u.String(),
		Host:       host,
		Path:       u.Path,
		Type:       urlType,
		IDHint:     idHint,
		ClipHint:   clipHint,
	}, nil
}

func nonEmptySegments(path string) []string {
	raw := strings.Split(path, "/")
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
