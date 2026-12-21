package hub

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// webDist is the dashboard built from internal/hub/web (npm run build). It
// is the page at / (and at /next/, where its files live); the OpenUI5 page it
// replaced stays at /classic5 and the plain one at /classic. The
// build has every script and style in its own files: nothing comes from a
// CDN, so the page works with no internet access.
//
//go:embed all:web/dist
var webDist embed.FS

// webCSP allows the page's own files only, and a frame for a PDF the preview
// shows from a blob URL.
const webCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self' data:; img-src 'self' data:; connect-src 'self'; frame-src blob:; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// webRoutes serves the built dashboard. A path with no file behind it gets
// index.html, so the page's own routes survive a reload.
func webRoutes(mux *http.ServeMux) {
	dist, err := fs.Sub(webDist, "web/dist")
	if err != nil {
		panic(err)
	}
	files := http.FileServerFS(dist)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", webCSP)
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFileFS(w, r, dist, "index.html")
	})
	mux.HandleFunc("GET /next/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/next")
		name = strings.TrimPrefix(name, "/")
		w.Header().Set("Content-Security-Policy", webCSP)
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if name == "" || !exists(dist, name) {
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFileFS(w, r, dist, "index.html")
			return
		}
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + name
		files.ServeHTTP(w, r2)
	})
}

func exists(fsys fs.FS, name string) bool {
	st, err := fs.Stat(fsys, name)
	return err == nil && !st.IsDir()
}
