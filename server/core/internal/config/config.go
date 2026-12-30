// Package config reads the core settings from the environment. Secrets come
// from the environment too (filled by up.sh from Bitwarden Secrets Manager),
// never from a file.
package config

import (
	"fmt"
	"os"
	"strings"
)

// Config holds every setting of the core.
type Config struct {
	MQTTURL      string
	MQTTUsername string
	MQTTPassword string
	DBPath       string
	HTTPAddr     string
	// PanelAddr is where the panel listens. Publish it on the loopback only,
	// and know that other containers of the same network reach it too.
	PanelAddr string
	// PanelSocket is a unix socket for the panel, in place of PanelAddr. Only
	// who has its folder gets in, so nobody else can write the login header.
	PanelSocket string
	// TailnetLogin is the one login the panel accepts. Empty refuses everyone.
	TailnetLogin string
	// PanelHosts are the names the panel answers to, besides *.ts.net.
	PanelHosts []string
	// RulesPath overrides the rules.yaml built into the binary.
	RulesPath string

	// ntfy. Empty NTFYURL turns phone notifications off.
	NTFYURL   string
	NTFYTopic string
	NTFYToken string
	// PublicBaseURL is the core address the phone buttons call.
	PublicBaseURL string
	// PanelURL is the address of the panel, opened by a tap on a notification.
	PanelURL string

	// PhotosDir is where camera-node pictures are written.
	PhotosDir string
	// CameraTokens is "cam-1:token cam-2:token". Empty turns uploads off.
	CameraTokens string
}

// FromEnv reads the configuration. Missing required values are reported
// together.
func FromEnv() (Config, error) {
	c := Config{
		MQTTURL:      os.Getenv("MQTT_URL"),
		MQTTUsername: getenv("MQTT_USERNAME", "greenhouse-core"),
		MQTTPassword: os.Getenv("MQTT_PASSWORD"),
		DBPath:       getenv("DB_PATH", "greenhouse.db"),
		HTTPAddr:     getenv("HTTP_ADDR", ":8081"),
		PanelAddr:    getenv("PANEL_ADDR", ":8082"),
		PanelSocket:  os.Getenv("PANEL_SOCKET"),
		TailnetLogin: os.Getenv("TAILNET_LOGIN"),
		PanelHosts:   list(os.Getenv("PANEL_HOSTS")),
		RulesPath:    os.Getenv("RULES_PATH"),

		NTFYURL:       os.Getenv("NTFY_URL"),
		NTFYTopic:     getenv("NTFY_TOPIC", "greenhouse"),
		NTFYToken:     os.Getenv("NTFY_TOKEN"),
		PublicBaseURL: os.Getenv("PUBLIC_BASE_URL"),
		PanelURL:      os.Getenv("PANEL_URL"),

		PhotosDir:    getenv("PHOTOS_DIR", "photos"),
		CameraTokens: os.Getenv("CAMERA_TOKENS"),
	}
	var missing []string
	if c.MQTTURL == "" {
		missing = append(missing, "MQTT_URL")
	}
	if c.MQTTPassword == "" {
		missing = append(missing, "MQTT_PASSWORD")
	}
	if c.NTFYURL != "" {
		if c.NTFYToken == "" {
			missing = append(missing, "NTFY_TOKEN")
		}
		if c.PublicBaseURL == "" {
			missing = append(missing, "PUBLIC_BASE_URL")
		}
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing env: %s", strings.Join(missing, ", "))
	}
	return c, nil
}

// list splits a comma-separated value.
func list(raw string) []string {
	var out []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.ToLower(strings.TrimSpace(item)); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
