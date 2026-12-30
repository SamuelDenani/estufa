package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func get(path string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, r)
	return w
}

func TestScreensAndFiles(t *testing.T) {
	for _, path := range []string{"/", "/history", "/photos/12", "/requests/3"} {
		w := get(path)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `<main id="screen"`) {
			t.Errorf("%s: %d", path, w.Code)
		}
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
			t.Errorf("%s: policy %q", path, csp)
		}
	}
	for _, path := range []string{"/js/gone.js", "/api/nothing", "/../web.go"} {
		if w := get(path); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, w.Code)
		}
	}
	tag := get("/app.css").Header().Get("ETag")
	if w := get("/app.css", "If-None-Match", tag); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Errorf("same tag: %d with %d bytes", w.Code, w.Body.Len())
	}
}

// What the worker doesn't save is missing when the phone has no network.
func TestWorkerSavesEveryFileThePageUses(t *testing.T) {
	sw := get("/sw.js").Body.String()
	if strings.Contains(sw, "__") {
		t.Error("the worker still has a placeholder")
	}
	var shell []string
	if err := json.Unmarshal([]byte(regexp.MustCompile(`SHELL_FILES = (\[.*?\]);`).FindStringSubmatch(sw)[1]), &shell); err != nil {
		t.Fatal(err)
	}
	saved := map[string]bool{}
	for _, path := range shell {
		saved[path] = true
		if w := get(path); w.Code != http.StatusOK {
			t.Errorf("saved file %s: %d", path, w.Code)
		}
	}
	refs := regexp.MustCompile(`(?:href|src)="(/[^"]*\.\w+)"|url\((/[^)]+)\)|"src": "(/[^"]+)"`)
	for _, from := range []string{"/", "/app.css", "/manifest.webmanifest"} {
		for _, m := range refs.FindAllStringSubmatch(get(from).Body.String(), -1) {
			if path := m[1] + m[2] + m[3]; !saved[path] {
				t.Errorf("%s uses %s, which the worker doesn't save", from, path)
			}
		}
	}
	for path := range saved {
		if !strings.HasPrefix(path, "/js/") {
			continue
		}
		for _, m := range regexp.MustCompile(`from '\./([^']+)'`).FindAllStringSubmatch(get(path).Body.String(), -1) {
			if !saved["/js/"+m[1]] {
				t.Errorf("%s imports %s, which the worker doesn't save", path, m[1])
			}
		}
	}
}
