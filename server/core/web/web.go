// Package web serves the panel: plain HTML, CSS and JavaScript modules built
// into the binary, with no build step.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
)

//go:embed static
var embedded embed.FS

// csp lets the page load only itself, and nobody frame it.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; manifest-src 'self'; worker-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'"

type file struct {
	body []byte
	kind string
	etag string
}

var kinds = map[string]string{
	".html":        "text/html; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".woff2":       "font/woff2",
	".webmanifest": "application/manifest+json",
	".txt":         "text/plain; charset=utf-8",
}

// Handler serves the static files and answers index.html for the addresses of
// the screens (/history, /photos/12), which the page itself reads.
func Handler() http.Handler {
	files := load()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		f, ok := files[name]
		if !ok {
			// A missing file must say so: the page as a script is a blank screen.
			if path.Ext(name) != "" || strings.HasPrefix(name, "api/") {
				http.NotFound(w, r)
				return
			}
			f = files["index.html"]
		}
		h := w.Header()
		h.Set("Content-Type", f.kind)
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		// Always asked again, so a deploy shows at once; the tag keeps it cheap.
		h.Set("Cache-Control", "no-cache")
		h.Set("ETag", f.etag)
		if r.Header.Get("If-None-Match") == f.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if r.Method != http.MethodHead {
			_, _ = w.Write(f.body)
		}
	})
}

// load reads the files and writes into the service worker which ones make the
// shell and a version that changes with any of them.
func load() map[string]file {
	files := map[string]file{}
	sum := sha256.New()
	shell := []string{"/"}
	err := fs.WalkDir(embedded, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := embedded.ReadFile(p)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(p, "static/")
		kind := kinds[path.Ext(name)]
		if kind == "" {
			kind = mime.TypeByExtension(path.Ext(name))
		}
		files[name] = file{body: body, kind: kind}
		sum.Write([]byte(name))
		sum.Write(body)
		if name != "sw.js" && name != "index.html" && path.Ext(name) != ".txt" {
			shell = append(shell, "/"+name)
		}
		return nil
	})
	if err != nil {
		panic(err) // the files are inside the binary
	}
	slices.Sort(shell)
	list, _ := json.Marshal(shell)
	sw := files["sw.js"]
	sw.body = bytes.Replace(sw.body, []byte("'__SHELL__'"), list, 1)
	sw.body = bytes.Replace(sw.body, []byte("__VERSION__"), []byte(hex.EncodeToString(sum.Sum(nil))[:12]), 1)
	files["sw.js"] = sw
	for name, f := range files {
		tag := sha256.Sum256(f.body)
		f.etag = `"` + hex.EncodeToString(tag[:])[:16] + `"`
		files[name] = f
	}
	return files
}
