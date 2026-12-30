package server

import (
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
)

// explicitContentTypes prevents Windows Registry misconfigurations (e.g. .js -> text/plain)
// from breaking strict browser ES module loading when serving embedded SPA assets.
var explicitContentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".ico":   "image/x-icon",
	".woff2": "font/woff2",
	".wasm":  "application/wasm",
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ws/") {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if s.staticFS == nil {
		http.Error(w, "frontend assets not embedded", http.StatusServiceUnavailable)
		return
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleaned == "" || cleaned == "." {
		cleaned = "index.html"
	}

	// Serve exact static asset if it exists and is not a directory.
	if f, err := s.staticFS.Open(cleaned); err == nil {
		stat, sErr := f.Stat()
		if sErr == nil && !stat.IsDir() {
			defer f.Close()
			serveOpenedFile(w, r, cleaned, f)
			return
		}
		_ = f.Close()
	}

	// SPA fallback for client routes (e.g. /r/{roomId}).
	idx, err := s.staticFS.Open("index.html")
	if err != nil {
		http.Error(w, "frontend index not built", http.StatusServiceUnavailable)
		return
	}
	defer idx.Close()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = io.Copy(w, idx)
}

func serveOpenedFile(w http.ResponseWriter, r *http.Request, name string, f fs.File) {
	ext := strings.ToLower(filepath.Ext(name))
	if ct, ok := explicitContentTypes[ext]; ok {
		w.Header().Set("Content-Type", ct)
	} else if ct := mime.TypeByExtension(ext); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = io.Copy(w, f)
}
