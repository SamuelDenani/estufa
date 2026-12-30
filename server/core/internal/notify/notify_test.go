package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

var t0 = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

var nextRule int

func insertRequest(t *testing.T, tok *Tokens) int64 {
	t.Helper()
	nextRule++
	res, err := tok.DB.Exec(`INSERT INTO requests(rule, node_id, opened_at, state, text) VALUES (?, 'bench-1', ?, 'open', 'seco')`,
		"rule_"+string(rune('a'+nextRule)), t0.Unix())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestTokenOnlyForItsRequestAndOnce(t *testing.T) {
	st := testutil.Store(t)
	tok := &Tokens{DB: st.DB()}
	ctx := context.Background()
	a, b := insertRequest(t, tok), insertRequest(t, tok)

	tokenA, err := tok.Issue(ctx, a, t0)
	if err != nil {
		t.Fatal(err)
	}
	tokenB, _ := tok.Issue(ctx, b, t0)

	if ok, _ := tok.Consume(ctx, b, tokenA, t0); ok {
		t.Error("token of A accepted for B")
	}
	if ok, _ := tok.Consume(ctx, a, "", t0); ok {
		t.Error("empty token accepted")
	}
	if ok, _ := tok.Consume(ctx, a, tokenA+"x", t0); ok {
		t.Error("altered token accepted")
	}
	if ok, err := tok.Consume(ctx, a, tokenA, t0); !ok || err != nil {
		t.Fatalf("valid token refused: %v", err)
	}
	if ok, _ := tok.Consume(ctx, a, tokenA, t0); ok {
		t.Error("token reused")
	}
	if ok, _ := tok.Consume(ctx, b, tokenB, t0.Add(TokenTTL+time.Second)); ok {
		t.Error("expired token accepted")
	}
	var stored string
	st.DB().QueryRow(`SELECT token_hash FROM action_tokens WHERE request_id = ?`, a).Scan(&stored)
	if stored == tokenA || len(stored) != 64 {
		t.Errorf("token not stored as a hash: %q", stored)
	}
}

func TestPublishMessage(t *testing.T) {
	st := testutil.Store(t)
	tok := &Tokens{DB: st.DB()}
	id := insertRequest(t, tok)

	var got message
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		w.Write([]byte(`{"id":"x"}`))
	}))
	defer srv.Close()

	n := &Ntfy{URL: srv.URL, Topic: "greenhouse", Token: "tk_test", PublicBaseURL: "http://core:8081/", PanelURL: "https://greenhouse.example.com/", Tokens: tok,
		Now: func() time.Time { return t0 }}
	err := n.RequestOpened(context.Background(), rules.Request{ID: id, Rule: "soil_dry", NodeID: "bench-1", Text: "Solo seco no vaso 1"})
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer tk_test" || got.Topic != "greenhouse" || got.Title != "Solo seco" || got.Message != "Solo seco no vaso 1" {
		t.Fatalf("auth %q message %+v", auth, got)
	}
	if len(got.Actions) != 2 || got.Actions[0].Label != "Feito" || got.Actions[1].Label != "Ignorar" {
		t.Fatalf("actions = %+v", got.Actions)
	}
	if got.Actions[0].URL != "http://core:8081/api/requests/1/done" || got.Actions[1].URL != "http://core:8081/api/requests/1/dismiss" {
		t.Errorf("urls = %s %s", got.Actions[0].URL, got.Actions[1].URL)
	}
	if got.Click != "https://greenhouse.example.com/requests/1" {
		t.Errorf("click = %q", got.Click)
	}
	token := got.Actions[0].Headers[ActionTokenHeader]
	if ok, _ := tok.Consume(context.Background(), id, token, t0); !ok {
		t.Error("button token does not work")
	}
}

func TestPublishErrorIsReported(t *testing.T) {
	st := testutil.Store(t)
	tok := &Tokens{DB: st.DB()}
	id := insertRequest(t, tok)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
	}))
	defer srv.Close()
	n := &Ntfy{URL: srv.URL, Topic: "greenhouse", Token: "bad", PublicBaseURL: "http://core:8081", Tokens: tok}
	if err := n.RequestOpened(context.Background(), rules.Request{ID: id, Rule: "soil_dry"}); err == nil {
		t.Fatal("expected error")
	}
}
