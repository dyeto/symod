// Package web embeds the built React UI (web/dist) into the symod binary.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var dist embed.FS

const notBuilt = `<!doctype html><meta charset="utf-8"><title>symod</title>
<body style="font-family:system-ui;padding:2rem;background:#09090b;color:#fafafa">
<h1>symod is running</h1>
<p>The UI is not built into this binary. Run <code>make build</code>, or <code>make dev</code> and open
<a style="color:#2dd4bf" href="http://localhost:5173">localhost:5173</a>.</p>
<p>The API and OTLP ingest (<code>POST /v1/traces</code>) work as usual.</p>`

// Handler serves the UI. Unknown paths get index.html so client-side routes work.
func Handler() http.Handler {
	sub, _ := fs.Sub(dist, "dist")
	index, err := fs.ReadFile(sub, "index.html")
	files := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(notBuilt))
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" && p != "index.html" {
			if st, statErr := fs.Stat(sub, p); statErr == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(index)
	})
}
