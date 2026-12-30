package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/events"
	"github.com/SamuelDenani/estufa/server/core/internal/notify"
	"github.com/SamuelDenani/estufa/server/core/internal/photos"
	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

var reads = []string{"/api/status", "/api/readings?node_id=bench-1&metric=soil_pct", "/api/requests", "/api/pots",
	"/api/profiles", "/api/photos", "/api/photos/1", "/api/photos/1/about",
	"/api/events", "/", "/js/main.js", "/history"}

// greenhouse has a reading, an open request with its button token and a photo.
func greenhouse(t *testing.T) (server *Server, button string, jpeg []byte) {
	t.Helper()
	st := testutil.Store(t)
	ctx, now := context.Background(), time.Now()
	jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0xFF, 0xD9}
	server = &Server{Store: st, Rules: &rules.Engine{DB: st.DB(), Log: testutil.Logger(t)}, Log: testutil.Logger(t),
		Tokens: &notify.Tokens{DB: st.DB()}, Events: &events.Hub{},
		Photos: &photos.Store{DB: st.DB(), Dir: t.TempDir(), Tokens: map[string]string{"cam-1": "camtoken"}}}
	if err := st.InsertReadings(ctx, "bench-1", now, now, map[string]float64{"soil_pct": 42.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO requests(rule, node_id, opened_at, state, text) VALUES ('soil_dry', 'bench-1', 0, 'open', 'a')`); err != nil {
		t.Fatal(err)
	}
	button, err := server.Tokens.Issue(ctx, 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.Photos.Save(ctx, "cam-1", "camtoken", now, now, jpeg); err != nil {
		t.Fatal(err)
	}
	return server, button, jpeg
}

func do(t *testing.T, h http.Handler, method, target string, headers map[string]string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	// An event stream only ends with its request.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest(method, target, bytes.NewReader(body)).WithContext(ctx)
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// The port of the boards is open on the local network, where anyone can write
// any header. Nothing sent there reads anything back.
func TestNodePortReadsNothing(t *testing.T) {
	server, button, jpeg := greenhouse(t)
	nodes := server.NodeHandler()
	for _, path := range reads {
		for _, headers := range []map[string]string{
			{},
			{LoginHeader: gardener},
			{"Authorization": "Bearer camtoken"},
			{notify.ActionTokenHeader: button},
		} {
			w := do(t, nodes, http.MethodGet, path, headers, nil)
			if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
				t.Errorf("GET %s with %v: %d", path, headers, w.Code)
			}
			if bytes.Contains(w.Body.Bytes(), []byte("bench-1")) || bytes.Contains(w.Body.Bytes(), jpeg) {
				t.Errorf("GET %s with %v leaked data", path, headers)
			}
		}
	}
	if w := do(t, nodes, http.MethodPost, "/api/requests/1/done", map[string]string{LoginHeader: gardener}, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("forged login closed a request: %d", w.Code)
	}
	if w := do(t, nodes, http.MethodPut, "/api/pots/1/profile", map[string]string{LoginHeader: gardener}, []byte(`{"profile_id":"generic"}`)); w.Code != http.StatusNotFound {
		t.Errorf("forged login changed a profile: %d", w.Code)
	}
	// What the boards and the phone use keeps working.
	if w := do(t, nodes, http.MethodGet, "/healthz", nil, nil); w.Code != http.StatusNoContent {
		t.Errorf("healthz: %d", w.Code)
	}
	if w := do(t, nodes, http.MethodPost, "/api/photos?node_id=cam-1", map[string]string{"Authorization": "Bearer camtoken"}, jpeg); w.Code != http.StatusCreated {
		t.Errorf("upload: %d", w.Code)
	}
	if w := do(t, nodes, http.MethodPost, "/api/requests/1/done", map[string]string{notify.ActionTokenHeader: button}, nil); w.Code != http.StatusOK {
		t.Errorf("button: %d", w.Code)
	}
}

func TestPanelNeedsTheLogin(t *testing.T) {
	server, _, jpeg := greenhouse(t)
	panel := server.PanelHandler(testGuard)
	for _, path := range reads {
		for name, headers := range map[string]map[string]string{
			"no login":    {},
			"other login": {LoginHeader: "someone@example.com"},
			"list":        {LoginHeader: gardener + ", " + gardener},
			"button":      {notify.ActionTokenHeader: "x"},
		} {
			w := do(t, panel, http.MethodGet, path, headers, nil)
			if w.Code != http.StatusForbidden || bytes.Contains(w.Body.Bytes(), jpeg) {
				t.Errorf("GET %s, %s: %d", path, name, w.Code)
			}
		}
		if w := do(t, panel, http.MethodGet, path, map[string]string{LoginHeader: gardener, "Host": "greenhouse.example.com:443"}, nil); w.Code != http.StatusOK {
			t.Errorf("GET %s with the login: %d", path, w.Code)
		}
		if w := do(t, server.PanelHandler(Guard{}), http.MethodGet, path, map[string]string{LoginHeader: "", "Host": "localhost"}, nil); w.Code != http.StatusForbidden {
			t.Errorf("GET %s with no login set: %d", path, w.Code)
		}
	}
	// The same header twice: whoever added one is not the entrance.
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Host = "localhost"
	req.Header[http.CanonicalHeaderKey(LoginHeader)] = []string{gardener, gardener}
	w := httptest.NewRecorder()
	panel.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("repeated login: %d", w.Code)
	}
}

// The entrance adds the login to every request of the browser, so another
// site open in the same browser must not be able to use it.
func TestPanelRefusesOtherPages(t *testing.T) {
	server, _, _ := greenhouse(t)
	panel := server.PanelHandler(testGuard)
	const host = "greenhouse.example.com"
	for _, c := range []struct {
		name, method, path string
		headers            map[string]string
		want               int
	}{
		{"rebound name", "GET", "/api/status", map[string]string{"Host": "evil.example"}, 403},
		{"address of the house", "GET", "/api/status", map[string]string{"Host": "192.168.0.10:8082"}, 403},
		{"lookalike", "GET", "/api/status", map[string]string{"Host": "greenhouse.example.com.evil.example"}, 403},
		{"tailnet name", "GET", "/api/status", map[string]string{"Host": "box.tail1234.ts.net"}, 200},
		{"own page", "GET", "/api/status", map[string]string{"Host": host, "Sec-Fetch-Site": "same-origin"}, 200},
		{"image on another page", "GET", "/api/photos/1", map[string]string{"Host": host, "Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors"}, 403},
		{"sibling name", "GET", "/api/status", map[string]string{"Host": host, "Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors"}, 403},
		{"link straight to the data", "GET", "/api/status", map[string]string{"Host": host, "Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate"}, 403},
		{"write with no origin", "POST", "/api/requests/1/done", map[string]string{"Host": host}, 403},
		{"write from another site", "POST", "/api/requests/1/done", map[string]string{"Host": host, "Origin": "https://evil.example"}, 403},
		{"write from a sandboxed page", "POST", "/api/requests/1/done", map[string]string{"Host": host, "Origin": "null"}, 403},
		{"profile with a token and no origin", "PUT", "/api/pots/1/profile", map[string]string{"Host": host, notify.ActionTokenHeader: "x"}, 403},
		{"write from the panel", "POST", "/api/requests/1/done", map[string]string{"Host": host + ":443", "Origin": "https://" + host}, 200},
	} {
		c.headers[LoginHeader] = gardener
		w := do(t, panel, c.method, c.path, c.headers, nil)
		if w.Code != c.want {
			body, _ := io.ReadAll(w.Body)
			t.Errorf("%s: %d, want %d (%s)", c.name, w.Code, c.want, body)
		}
	}
}

// The phone buttons call the address of the panel, through the entrance. The
// ntfy app sends no Origin, and the one-time token is what it has.
func TestPhoneButtonAtThePanel(t *testing.T) {
	const host = "greenhouse.example.com"
	const path = "/api/requests/1/done"
	server, button, _ := greenhouse(t)
	panel := server.PanelHandler(testGuard)
	press := func(headers map[string]string) int {
		all := map[string]string{"Host": host, LoginHeader: gardener, notify.ActionTokenHeader: button}
		for k, v := range headers {
			all[k] = v
		}
		return do(t, panel, http.MethodPost, path, all, nil).Code
	}
	for _, c := range []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"wrong token", map[string]string{notify.ActionTokenHeader: "nope"}, 401},
		{"wrong token from the panel page", map[string]string{notify.ActionTokenHeader: "nope", "Origin": "https://" + host}, 401},
		{"empty token", map[string]string{notify.ActionTokenHeader: ""}, 403},
		{"empty token from the panel page", map[string]string{notify.ActionTokenHeader: "", "Origin": "https://" + host}, 401},
		{"good token from another site", map[string]string{"Origin": "https://evil.example"}, 403},
		{"good token from a sandboxed page", map[string]string{"Origin": "null"}, 403},
		{"good token with an empty origin", map[string]string{"Origin": ""}, 403},
		{"good token and no login", map[string]string{LoginHeader: ""}, 403},
		{"good token at another name", map[string]string{"Host": "evil.example"}, 403},
	} {
		if got := press(c.headers); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	// None of those spent the token.
	if got := press(nil); got != http.StatusOK {
		t.Errorf("good token: %d", got)
	}
	if got := press(nil); got != http.StatusUnauthorized {
		t.Errorf("good token, second time: %d", got)
	}

	server, button, _ = greenhouse(t)
	server.Tokens = nil // no ntfy, so no token is good
	panel = server.PanelHandler(testGuard)
	if got := press(nil); got != http.StatusUnauthorized {
		t.Errorf("token with no ntfy: %d", got)
	}
}
