package web

import (
	"embed"
	"net/http"
)

//go:embed index.html status.html style.css app.js status.js
var assets embed.FS

func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", serveEmbeddedFile("index.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /status/{slug}", serveEmbeddedFile("status.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /style.css", serveEmbeddedFile("style.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /app.js", serveEmbeddedFile("app.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /status.js", serveEmbeddedFile("status.js", "application/javascript; charset=utf-8"))
	return mux
}

func serveEmbeddedFile(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		data, err := assets.ReadFile(name)
		if err != nil {
			http.Error(w, "asset not found", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
}
