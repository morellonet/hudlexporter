package downloader

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/morellonet/hudlexporter/internal/hudl"
)

const (
	DefaultSingleTemplate = "%(title)s.%(ext)s"
	DefaultMultiTemplate  = "%(title)s/%(clip_number)03d - %(clip_title)s.%(ext)s"
)

// TemplateData holds values for yt-dlp-style output path templates.
type TemplateData struct {
	Title      string
	ClipTitle  string
	ClipNumber int
	ID         string
	Angle      string
	Ext        string
}

var (
	placeholderRe = regexp.MustCompile(`%\(([a-zA-Z0-9_]+)\)([0-9]*[sd])`)
	multiSpaceRe  = regexp.MustCompile(`\s+`)
)

// ResolveOutputPath renders an output path for a clip given the user's outputDir (-P) and template (-o).
func ResolveOutputPath(outputDir, template string, gameTitle string, clip hudl.Clip, totalClips int) string {
	ext := "mp4"

	if template == "" {
		if totalClips > 1 {
			template = DefaultMultiTemplate
		} else {
			template = DefaultSingleTemplate
		}
	}

	// If the user gave a literal filename (no clip-specific placeholders) while exporting multiple clips,
	// automatically suffix with the 3-digit clip number so clips don't overwrite each other.
	hasClipVar := strings.Contains(template, "%(clip_number)") ||
		strings.Contains(template, "%(clip_title)") ||
		strings.Contains(template, "%(id)")
	if totalClips > 1 && !hasClipVar {
		extPart := filepath.Ext(template)
		base := strings.TrimSuffix(template, extPart)
		if extPart == "" {
			extPart = ".%(ext)s"
		}
		template = fmt.Sprintf("%s_%%(clip_number)03d%s", base, extPart)
	}

	clipTitle := clip.Title
	if clipTitle == "" {
		clipTitle = fmt.Sprintf("Clip %03d", clip.Index)
	}
	if gameTitle == "" {
		gameTitle = clipTitle
	}

	data := TemplateData{
		Title:      SanitizePathSegment(gameTitle),
		ClipTitle:  SanitizePathSegment(clipTitle),
		ClipNumber: clip.Index,
		ID:         SanitizePathSegment(clip.ID),
		Angle:      SanitizePathSegment(clip.Angle),
		Ext:        ext,
	}

	rendered := RenderTemplate(template, data)

	// Ensure a file extension exists if the template omitted one.
	if filepath.Ext(rendered) == "" {
		rendered += "." + ext
	}

	if outputDir != "" && !filepath.IsAbs(rendered) {
		rendered = filepath.Join(outputDir, rendered)
	}

	return filepath.Clean(rendered)
}

// RenderTemplate substitutes yt-dlp-style placeholders like %(title)s and %(clip_number)03d.
func RenderTemplate(tmpl string, data TemplateData) string {
	return placeholderRe.ReplaceAllStringFunc(tmpl, func(match string) string {
		sub := placeholderRe.FindStringSubmatch(match)
		if len(sub) != 3 {
			return match
		}
		key := sub[1]
		verb := sub[2]

		switch key {
		case "title":
			return data.Title
		case "clip_title":
			return data.ClipTitle
		case "clip_number":
			if strings.HasSuffix(verb, "d") {
				return fmt.Sprintf("%"+verb, data.ClipNumber)
			}
			return fmt.Sprintf("%d", data.ClipNumber)
		case "id":
			if data.ID == "" {
				return fmt.Sprintf("%d", data.ClipNumber)
			}
			return data.ID
		case "angle":
			return data.Angle
		case "ext":
			if data.Ext == "" {
				return "mp4"
			}
			return data.Ext
		default:
			return match
		}
	})
}

// SanitizePathSegment cleans a string so it is safe as a single filename or folder name
// on macOS, Windows, and Linux.
func SanitizePathSegment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "untitled"
	}

	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}

	cleaned := multiSpaceRe.ReplaceAllString(b.String(), " ")
	cleaned = strings.Trim(cleaned, " .")

	// Guard against path traversal or empty results.
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "untitled"
	}

	// Keep segment lengths well below filesystem 255-byte limits.
	const maxRunes = 120
	runes := []rune(cleaned)
	if len(runes) > maxRunes {
		cleaned = strings.TrimRight(string(runes[:maxRunes]), " .")
	}

	return cleaned
}
