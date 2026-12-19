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
	// APIToken guards the write endpoints (Authorization: Bearer ...).
	APIToken string
	// RulesPath overrides the rules.yaml built into the binary.
	RulesPath string

	// ntfy. Empty NTFYURL turns phone notifications off.
	NTFYURL   string
	NTFYTopic string
	NTFYToken string
	// PublicBaseURL is the core address the phone buttons call.
	PublicBaseURL string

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
		MQTTUsername: getenv("MQTT_USERNAME", "core"),
		MQTTPassword: os.Getenv("MQTT_PASSWORD"),
		DBPath:       getenv("DB_PATH", "greenhouse.db"),
		HTTPAddr:     getenv("HTTP_ADDR", ":8081"),
		APIToken:     os.Getenv("API_TOKEN"),
		RulesPath:    os.Getenv("RULES_PATH"),

		NTFYURL:       os.Getenv("NTFY_URL"),
		NTFYTopic:     getenv("NTFY_TOPIC", "greenhouse"),
		NTFYToken:     os.Getenv("NTFY_TOKEN"),
		PublicBaseURL: os.Getenv("PUBLIC_BASE_URL"),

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
	if c.APIToken == "" {
		missing = append(missing, "API_TOKEN")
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

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
