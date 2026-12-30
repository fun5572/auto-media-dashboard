package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

//go:embed watch.html
var watchHTML []byte

//go:embed watch.webmanifest
var watchManifest []byte

//go:embed watch_icon.png
var watchIcon []byte

type cachedAsset struct {
	contentType string
	raw         []byte
	gz          []byte
	etag        string
	immutable   bool
}

type Handler struct {
	assets map[string]*cachedAsset
}

func NewHandler() *Handler {
	h := &Handler{
		assets: make(map[string]*cachedAsset),
	}
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return h
	}
	_ = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(sub, p)
		if err != nil {
			return nil
		}
		ext := path.Ext(p)
		ctype := mime.TypeByExtension(ext)
		if ctype == "" {
			switch ext {
			case ".js", ".mjs":
				ctype = "application/javascript; charset=utf-8"
			case ".css":
				ctype = "text/css; charset=utf-8"
			case ".svg":
				ctype = "image/svg+xml"
			case ".html":
				ctype = "text/html; charset=utf-8"
			default:
				ctype = "application/octet-stream"
			}
		}

		var gzBuf bytes.Buffer
		if len(data) > 256 {
			gw, _ := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression)
			if gw != nil {
				_, _ = gw.Write(data)
				_ = gw.Close()
			}
		}

		sum := sha256.Sum256(data)
		etag := `"` + hex.EncodeToString(sum[:8]) + `"`
		cleanPath := "/" + strings.TrimPrefix(p, "/")

		h.assets[cleanPath] = &cachedAsset{
			contentType: ctype,
			raw:         data,
			gz:          gzBuf.Bytes(),
			etag:        etag,
			immutable:   strings.HasPrefix(cleanPath, "/assets/"),
		}
		return nil
	})
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch p {
	case "/watch", "/watch/", "/watch/index.html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(watchHTML)
		return
	case "/watch/manifest.webmanifest":
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(watchManifest)
		return
	case "/watch/icon.png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=604800")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(watchIcon)
		return
	}
	if p == "/" || p == "" {
		p = "/index.html"
	}
	asset, ok := h.assets[p]
	if !ok && radarrWorkerImport(r) {
		http.Redirect(w, r, "/radarr"+p, http.StatusTemporaryRedirect)
		return
	}
	if !ok {
		// SPA fallback for client routes
		if !strings.Contains(path.Base(p), ".") {
			asset, ok = h.assets["/index.html"]
		}
	}
	if !ok {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", asset.contentType)
	w.Header().Set("ETag", asset.etag)
	if asset.immutable {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}

	if inm := r.Header.Get("If-None-Match"); inm != "" && inm == asset.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	if len(asset.gz) > 0 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(asset.gz)
		return
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(asset.raw)
}
