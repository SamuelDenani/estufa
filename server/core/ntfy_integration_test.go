package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/notify"
	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/testutil"
)

// Needs a real ntfy with the deploy auth setup. CI starts it with
// server/deploy/test/start-ntfy.sh and sets NTFY_TEST_URL, NTFY_TEST_TOKEN and
// NTFY_TEST_PHONE_PASSWORD.
func TestNewRequestIsPublishedToNtfy(t *testing.T) {
	url := os.Getenv("NTFY_TEST_URL")
	if url == "" {
		t.Skip("NTFY_TEST_URL not set")
	}
	st := testutil.Store(t)
	if _, err := st.DB().Exec(`INSERT INTO requests(rule, node_id, opened_at, state, text)
		VALUES ('soil_dry', 'bench-1', 0, 'open', 'Solo seco no vaso 1')`); err != nil {
		t.Fatal(err)
	}
	n := &notify.Ntfy{URL: url, Topic: "greenhouse", Token: os.Getenv("NTFY_TEST_TOKEN"),
		PublicBaseURL: "http://core:8081", Tokens: &notify.Tokens{DB: st.DB()}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := n.RequestOpened(ctx, rules.Request{ID: 1, Rule: "soil_dry", NodeID: "bench-1", Text: "Solo seco no vaso 1"}); err != nil {
		t.Fatal(err)
	}

	// The phone user reads the topic.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url+"/greenhouse/json?poll=1", nil)
	req.SetBasicAuth("phone", os.Getenv("NTFY_TEST_PHONE_PASSWORD"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("phone poll: %s", res.Status)
	}
	var found bool
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		var m struct {
			Event   string `json:"event"`
			Title   string `json:"title"`
			Message string `json:"message"`
			Actions []struct {
				Label string `json:"label"`
				URL   string `json:"url"`
			} `json:"actions"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Event != "message" {
			continue
		}
		if m.Message == "Solo seco no vaso 1" && len(m.Actions) == 2 &&
			m.Actions[0].Label == "Feito" && strings.HasSuffix(m.Actions[0].URL, "/api/requests/1/done") {
			found = true
		}
	}
	if !found {
		t.Fatal("published request not found on the topic")
	}

	// Without the token, publishing is refused (deny-all by default).
	bad, _ := http.NewRequestWithContext(ctx, http.MethodPost, url+"/greenhouse", strings.NewReader("x"))
	res2, err := http.DefaultClient.Do(bad)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusForbidden && res2.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous publish: %s", res2.Status)
	}
	// The phone user can read but not publish.
	bad, _ = http.NewRequestWithContext(ctx, http.MethodPost, url+"/greenhouse", strings.NewReader("x"))
	bad.SetBasicAuth("phone", os.Getenv("NTFY_TEST_PHONE_PASSWORD"))
	res3, err := http.DefaultClient.Do(bad)
	if err != nil {
		t.Fatal(err)
	}
	res3.Body.Close()
	if res3.StatusCode != http.StatusForbidden {
		t.Errorf("phone publish: %s", res3.Status)
	}
}
