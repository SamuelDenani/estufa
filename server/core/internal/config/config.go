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
	}
	var missing []string
	if c.MQTTURL == "" {
		missing = append(missing, "MQTT_URL")
	}
	if c.MQTTPassword == "" {
		missing = append(missing, "MQTT_PASSWORD")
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
