// Package server wires the HTTP API, the SwiftBar line and the static page.
package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/denis-osochenko/local-llm-bar/internal/freeze"
	"github.com/denis-osochenko/local-llm-bar/internal/history"
	"github.com/denis-osochenko/local-llm-bar/internal/menubar"
	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

// Deps are the server's collaborators.
type Deps struct {
	History *history.Buffer
	Freezer *freeze.Freezer
	Menu    menubar.Config
	Info    func() sample.Info
	// Static has index.html at its root; main passes fs.Sub(web.Static, "static").
	Static fs.FS
}

// New returns the handler: GET/HEAD only, unknown paths 404.
func New(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /swiftbar", func(w http.ResponseWriter, r *http.Request) {
		line := d.Freezer.Line(r.Host, func() string {
			s, _ := d.History.Latest()
			return menubar.Line(s, r.Host, d.Menu)
		})
		h := w.Header()
		h.Set("Content-Type", "text/plain; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(line))
	})
	mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, r *http.Request) {
		var info sample.Info
		if d.Info != nil {
			info = d.Info()
		}
		writeJSON(w, info)
	})
	mux.HandleFunc("GET /api/history", func(w http.ResponseWriter, r *http.Request) {
		var since int64
		if v := r.URL.Query().Get("since"); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				http.Error(w, "bad since", http.StatusBadRequest)
				return
			}
			since = n
		}
		if r.URL.Query().Get("popover") == "1" {
			d.Freezer.PopoverSeen()
		}
		out := d.History.Since(since)
		if out == nil {
			out = []sample.Sample{}
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /{path...}", staticHandler(d.Static))
	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

// staticHandler serves regular files only; directories (and "/" via index.html) never list.
func staticHandler(fsys fs.FS) http.HandlerFunc {
	files := http.FileServerFS(fsys)
	return func(w http.ResponseWriter, r *http.Request) {
		if fsys == nil {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if p == "" {
			p = "."
		}
		info, err := fs.Stat(fsys, p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if info.IsDir() {
			if p != "." {
				http.NotFound(w, r)
				return
			}
			if _, err := fs.Stat(fsys, "index.html"); err != nil {
				http.NotFound(w, r)
				return
			}
		}
		files.ServeHTTP(w, r)
	}
}
