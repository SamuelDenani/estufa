package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/rules"
)

// ActionTokenHeader carries the one-time token from the phone button.
const ActionTokenHeader = "X-Action-Token"

// Ntfy publishes requests to an ntfy topic. It implements rules.Notifier.
type Ntfy struct {
	URL   string // ntfy server, e.g. http://ntfy:80
	Topic string
	Token string // ntfy access token of the core (tk_...)
	// PublicBaseURL is the core address as the phone sees it, for the buttons.
	PublicBaseURL string
	// PanelURL is where the panel opens on the phone. With it a tap on the
	// notification opens the request there.
	PanelURL string
	Tokens   *Tokens
	Client   *http.Client
	Now      func() time.Time
}

type action struct {
	Action  string            `json:"action"`
	Label   string            `json:"label"`
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Clear   bool              `json:"clear"`
}

type message struct {
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Tags     []string `json:"tags"`
	Priority int      `json:"priority"`
	Click    string   `json:"click,omitempty"`
	Actions  []action `json:"actions"`
}

var titles = map[string]string{
	"soil_dry":    "Solo seco",
	"soil_wet":    "Solo encharcado",
	"air_hot":     "Ar quente",
	"air_cold":    "Ar frio",
	"air_dry":     "Ar seco",
	"air_humid":   "Ar úmido",
	"node_silent": "Nó sem dados",
}

var tags = map[string][]string{
	"soil_dry":    {"seedling", "droplet"},
	"soil_wet":    {"seedling", "ocean"},
	"air_hot":     {"thermometer", "fire"},
	"air_cold":    {"thermometer", "snowflake"},
	"air_dry":     {"cactus"},
	"air_humid":   {"cloud"},
	"node_silent": {"warning"},
}

// RequestOpened publishes the request with "Feito" and "Ignorar" buttons.
func (n *Ntfy) RequestOpened(ctx context.Context, r rules.Request) error {
	now := time.Now
	if n.Now != nil {
		now = n.Now
	}
	token, err := n.Tokens.Issue(ctx, r.ID, now())
	if err != nil {
		return fmt.Errorf("issue token: %w", err)
	}
	base := strings.TrimRight(n.PublicBaseURL, "/") + "/api/requests/" + strconv.FormatInt(r.ID, 10)
	headers := map[string]string{ActionTokenHeader: token}
	title := titles[r.Rule]
	if title == "" {
		title = "Estufa"
	}
	msg := message{
		Topic:    n.Topic,
		Title:    title,
		Message:  r.Text,
		Tags:     tags[r.Rule],
		Priority: 4,
		Actions: []action{
			{Action: "http", Label: "Feito", URL: base + "/done", Method: http.MethodPost, Headers: headers, Clear: true},
			{Action: "http", Label: "Ignorar", URL: base + "/dismiss", Method: http.MethodPost, Headers: headers, Clear: true},
		},
	}
	if n.PanelURL != "" {
		msg.Click = strings.TrimRight(n.PanelURL, "/") + "/requests/" + strconv.FormatInt(r.ID, 10)
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(n.URL, "/"), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+n.Token)
	client := n.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ntfy publish: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("ntfy publish: %s: %s", res.Status, strings.TrimSpace(string(b)))
	}
	return nil
}
