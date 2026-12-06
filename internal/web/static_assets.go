package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

type cachedAsset struct {
	raw         []byte
	gz          []byte
	etag        string
	contentType string
	cacheHeader string
}

// buildStaticAssets preloads embedded static files with content-hash ETags and
// pre-compressed gzip payloads so page loads require zero disk I/O or per-request CPU.
func buildStaticAssets(fsys fs.FS) map[string]*cachedAsset {
	assets := make(map[string]*cachedAsset)
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return assets
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		etag := `"` + hex.EncodeToString(sum[:8]) + `"`

		var gzBuf bytes.Buffer
		if gw, err := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression); err == nil {
			_, _ = gw.Write(raw)
			_ = gw.Close()
		}

		ct := mime.TypeByExtension(filepath.Ext(name))
		if ct == "" {
			ct = http.DetectContentType(raw)
		}
		cacheHeader := "public, max-age=3600, stale-while-revalidate=86400"
		if name == "index.html" {
			cacheHeader = "no-cache"
		}

		assets["/"+name] = &cachedAsset{
			raw:         raw,
			gz:          gzBuf.Bytes(),
			etag:        etag,
			contentType: ct,
			cacheHeader: cacheHeader,
		}
	}
	if idx, ok := assets["/index.html"]; ok {
		assets["/"] = idx
	}
	return assets
}

func serveCachedAsset(w http.ResponseWriter, r *http.Request, a *cachedAsset) {
	w.Header().Set("Content-Type", a.contentType)
	w.Header().Set("Cache-Control", a.cacheHeader)
	w.Header().Set("ETag", a.etag)
	w.Header().Add("Vary", "Accept-Encoding")

	if inm := r.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, a.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	if len(a.gz) > 0 && len(a.gz) < len(a.raw) && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(a.gz)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(a.gz)
		}
		return
	}

	w.Header().Set("Content-Length", strconv.Itoa(len(a.raw)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(a.raw)
	}
}
