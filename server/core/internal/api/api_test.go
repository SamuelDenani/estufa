package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/notify"
	"github.com/SamuelDenani/estufa/server/core/internal/photos"
	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/telemetry"
	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

func TestStatus(t *testing.T) {
	st := testutil.Store(t)
	ts := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if err := st.InsertReadings(context.Background(), "bench-1", ts, ts, map[string]float64{"soil_pct": 42.5}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer((&Server{Store: st, Log: testutil.Logger(t), APIToken: "secret"}).Handler())
	defer srv.Close()

	res := get(t, srv.URL+"/api/status", "secret")
	defer res.Body.Close()
	var body struct {
		Nodes []struct {
			ID       string `json:"id"`
			LastSeen string `json:"last_seen"`
			Metrics  map[string]struct {
				Value float64 `json:"value"`
			} `json:"metrics"`
		} `json:"nodes"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Nodes) != 1 || body.Nodes[0].ID != "bench-1" || body.Nodes[0].Metrics["soil_pct"].Value != 42.5 {
		t.Fatalf("body = %+v", body)
	}
	if body.Nodes[0].LastSeen != "2026-12-19T12:00:00Z" {
		t.Errorf("last_seen = %s", body.Nodes[0].LastSeen)
	}
}

func TestStatusEmpty(t *testing.T) {
	srv := httptest.NewServer((&Server{Store: testutil.Store(t), Log: testutil.Logger(t), APIToken: "secret"}).Handler())
	defer srv.Close()
	res := get(t, srv.URL+"/api/status", "secret")
	var body map[string][]any
	json.NewDecoder(res.Body).Decode(&body)
	if body["nodes"] == nil {
		t.Error("nodes should be an empty list, not null")
	}
}

func TestRequestEndpoints(t *testing.T) {
	st := testutil.Store(t)
	ctx := context.Background()
	engine := &rules.Engine{DB: st.DB(), Rules: []rules.Rule{{ID: "soil_dry", Kind: rules.KindRange, Metric: "soil_pct",
		Limit: "min_soil_pct", Direction: rules.Below, Hysteresis: 5, Text: "seco"}}, Log: testutil.Logger(t)}
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		at := t0.Add(time.Duration(i) * time.Minute)
		vals := map[string]float64{"soil_pct": 10}
		if err := st.InsertReadings(ctx, "bench-1", at, at, vals); err != nil {
			t.Fatal(err)
		}
		if err := engine.OnReading(ctx, telemetry.Reading{NodeID: "bench-1", TS: at, Values: vals}); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer((&Server{Store: st, Rules: engine, Log: testutil.Logger(t), APIToken: "secret"}).Handler())
	defer srv.Close()

	var list struct {
		Requests []rules.Request `json:"requests"`
	}
	getJSON(t, srv.URL+"/api/requests?state=open", &list)
	if len(list.Requests) != 1 {
		t.Fatalf("open = %+v", list)
	}
	id := list.Requests[0].ID

	if code := post(t, srv.URL+"/api/requests/"+itoa(id)+"/done", ""); code != http.StatusUnauthorized {
		t.Errorf("no token: %d", code)
	}
	if code := post(t, srv.URL+"/api/requests/"+itoa(id)+"/done", "wrong"); code != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", code)
	}
	if code := post(t, srv.URL+"/api/requests/"+itoa(id)+"/done", "secret"); code != http.StatusOK {
		t.Errorf("done: %d", code)
	}
	if code := post(t, srv.URL+"/api/requests/"+itoa(id)+"/dismiss", "secret"); code != http.StatusConflict {
		t.Errorf("dismiss closed request: %d", code)
	}
	if code := post(t, srv.URL+"/api/requests/999/done", "secret"); code != http.StatusNotFound {
		t.Errorf("unknown id: %d", code)
	}
	getJSON(t, srv.URL+"/api/requests?state=open", &list)
	if len(list.Requests) != 0 {
		t.Errorf("still open: %+v", list)
	}
}

func TestSetPotProfileNeedsToken(t *testing.T) {
	st := testutil.Store(t)
	ctx := context.Background()
	if err := st.InsertReadings(ctx, "bench-1", time.Now(), time.Now(), map[string]float64{"soil_pct": 50}); err != nil {
		t.Fatal(err)
	}
	engine := &rules.Engine{DB: st.DB(), Log: testutil.Logger(t)}
	if err := engine.OnReading(ctx, telemetry.Reading{NodeID: "bench-1", TS: time.Now(), Values: map[string]float64{}}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer((&Server{Store: st, Rules: engine, Log: testutil.Logger(t), APIToken: "secret"}).Handler())
	defer srv.Close()

	put := func(token, body string) int {
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/pots/1/profile", strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := put("", `{"profile_id":"generic"}`); code != http.StatusUnauthorized {
		t.Errorf("no token: %d", code)
	}
	if code := put("secret", `{"profile_id":"generic"}`); code != http.StatusOK {
		t.Errorf("ok: %d", code)
	}
	if code := put("secret", `{"profile_id":"cactus"}`); code != http.StatusNotFound {
		t.Errorf("unknown profile: %d", code)
	}
	if code := put("secret", `nope`); code != http.StatusBadRequest {
		t.Errorf("bad body: %d", code)
	}
}

func getJSON(t *testing.T, url string, v any) {
	t.Helper()
	res := get(t, url, "secret")
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, url, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func post(t *testing.T, url, token string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func TestPhoneButtonToken(t *testing.T) {
	st := testutil.Store(t)
	ctx := context.Background()
	engine := &rules.Engine{DB: st.DB(), Log: testutil.Logger(t)}
	tokens := &notify.Tokens{DB: st.DB()}
	for _, q := range []string{
		`INSERT INTO nodes(id, last_seen, status) VALUES ('bench-1', 0, 'online')`,
		`INSERT INTO requests(rule, node_id, opened_at, state, text) VALUES ('soil_dry', 'bench-1', 0, 'open', 'a')`,
		`INSERT INTO requests(rule, node_id, opened_at, state, text) VALUES ('air_hot', 'bench-1', 0, 'open', 'b')`,
	} {
		if _, err := st.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	tokenOne, _ := tokens.Issue(ctx, 1, time.Now())
	srv := httptest.NewServer((&Server{Store: st, Rules: engine, Log: testutil.Logger(t), APIToken: "secret", Tokens: tokens}).Handler())
	defer srv.Close()

	press := func(id int64, action, token string) int {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/requests/"+itoa(id)+"/"+action, nil)
		req.Header.Set(notify.ActionTokenHeader, token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := press(2, "done", tokenOne); code != http.StatusUnauthorized {
		t.Errorf("token of request 1 on request 2: %d", code)
	}
	if code := press(1, "done", tokenOne); code != http.StatusOK {
		t.Errorf("valid press: %d", code)
	}
	if code := press(1, "dismiss", tokenOne); code != http.StatusUnauthorized {
		t.Errorf("second press with the same token: %d", code)
	}
	r, _ := engine.Get(ctx, 1)
	if r.State != rules.StateDone {
		t.Errorf("state = %s", r.State)
	}
}

func TestPhotoUpload(t *testing.T) {
	st := testutil.Store(t)
	ps := &photos.Store{DB: st.DB(), Dir: t.TempDir(), Tokens: map[string]string{"cam-1": "camtoken"}}
	srv := httptest.NewServer((&Server{Store: st, Log: testutil.Logger(t), APIToken: "secret", Photos: ps}).Handler())
	defer srv.Close()
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0xFF, 0xD9}

	upload := func(token string, body []byte) int {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/photos?node_id=cam-1&ts=1797681600", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := upload("wrong", jpeg); code != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", code)
	}
	if code := upload("camtoken", []byte("text")); code != http.StatusUnsupportedMediaType {
		t.Errorf("not jpeg: %d", code)
	}
	if code := upload("camtoken", jpeg); code != http.StatusCreated {
		t.Errorf("upload: %d", code)
	}
	var list struct {
		Photos []photos.Photo `json:"photos"`
	}
	getJSON(t, srv.URL+"/api/photos", &list)
	if len(list.Photos) != 1 {
		t.Fatalf("photos = %+v", list)
	}
	res := get(t, srv.URL+"/api/photos/"+itoa(list.Photos[0].ID), "secret")
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !bytes.Equal(body, jpeg) {
		t.Errorf("get photo: %d %v", res.StatusCode, body)
	}
}

// Everything the core knows is refused without a credential, and what the
// nodes and the phone buttons send still goes through.
func TestReadsNeedACredential(t *testing.T) {
	st := testutil.Store(t)
	ctx := context.Background()
	engine := &rules.Engine{DB: st.DB(), Log: testutil.Logger(t)}
	tokens := &notify.Tokens{DB: st.DB()}
	ps := &photos.Store{DB: st.DB(), Dir: t.TempDir(), Tokens: map[string]string{"cam-1": "camtoken"}}
	now := time.Now()
	if err := st.InsertReadings(ctx, "bench-1", now, now, map[string]float64{"soil_pct": 42.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO requests(rule, node_id, opened_at, state, text) VALUES ('soil_dry', 'bench-1', 0, 'open', 'a')`); err != nil {
		t.Fatal(err)
	}
	button, err := tokens.Issue(ctx, 1, now)
	if err != nil {
		t.Fatal(err)
	}
	serve := func(apiToken string) *httptest.Server {
		srv := httptest.NewServer((&Server{Store: st, Rules: engine, Log: testutil.Logger(t), APIToken: apiToken,
			Tokens: tokens, Photos: ps}).Handler())
		t.Cleanup(srv.Close)
		return srv
	}
	srv := serve("secret")

	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0xFF, 0xD9}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/photos?node_id=cam-1", bytes.NewReader(jpeg))
	req.Header.Set("Authorization", "Bearer camtoken")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("camera upload: %d", res.StatusCode)
	}

	reads := []string{"/api/status", "/api/requests", "/api/requests?state=open", "/api/pots", "/api/profiles",
		"/api/photos", "/api/photos?node_id=cam-1", "/api/photos/1"}
	check := func(url, token string, want int) {
		t.Helper()
		res := get(t, url, token)
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("GET %s with token %q: %d, want %d", url, token, res.StatusCode, want)
		}
		if want == http.StatusUnauthorized && (bytes.Contains(body, []byte("bench-1")) || bytes.Contains(body, jpeg)) {
			t.Errorf("GET %s leaked data in the refusal", url)
		}
	}
	for _, path := range reads {
		check(srv.URL+path, "", http.StatusUnauthorized)
		check(srv.URL+path, "wrong", http.StatusUnauthorized)
		// The token of a camera only uploads.
		check(srv.URL+path, "camtoken", http.StatusUnauthorized)
		check(srv.URL+path, "secret", http.StatusOK)
	}
	// With no API token set, nothing opens up.
	closed := serve("")
	for _, path := range reads {
		check(closed.URL+path, "", http.StatusUnauthorized)
	}
	check(srv.URL+"/healthz", "", http.StatusNoContent)

	press, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/requests/1/done", nil)
	press.Header.Set(notify.ActionTokenHeader, button)
	res, err = http.DefaultClient.Do(press)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("phone button: %d", res.StatusCode)
	}
}
