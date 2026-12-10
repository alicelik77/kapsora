package server

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed assets
var assets embed.FS

func staticHandler() http.Handler {
	return staticHandlerFS(assets)
}

func staticHandlerFS(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		for _, route := range []struct{ app, prefix string }{{"provider", "/portal/"}, {"member", "/uye/"}, {"backoffice", "/"}} {
			app, prefix := route.app, route.prefix
			if prefix != "/" && r.URL.Path == strings.TrimSuffix(prefix, "/") {
				http.Redirect(w, r, prefix, http.StatusFound)
				return
			}
			if !strings.HasPrefix(r.URL.Path, prefix) {
				continue
			}
			root, err := fs.Sub(fsys, "assets/"+app)
			if err != nil {
				http.Error(w, "application unavailable", http.StatusServiceUnavailable)
				return
			}
			name := strings.TrimPrefix(r.URL.Path, prefix)
			if name == "" {
				name = "index.html"
			}
			name = path.Clean("/" + name)[1:]
			if strings.HasPrefix(name, "..") {
				http.NotFound(w, r)
				return
			}
			if _, err := fs.Stat(root, name); err != nil {
				if strings.Contains(path.Base(name), ".") {
					http.NotFound(w, r)
					return
				}
				name = "index.html"
			}
			if name == "index.html" {
				w.Header().Set("Cache-Control", "no-store")
				data, err := fs.ReadFile(root, name)
				if err != nil {
					http.Error(w, "application unavailable", http.StatusServiceUnavailable)
					return
				}
				http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
				return
			}
			info, err := fs.Stat(root, name)
			if err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/" + name
			http.FileServer(http.FS(root)).ServeHTTP(w, r2)
			return
		}
		http.NotFound(w, r)
	})
}
