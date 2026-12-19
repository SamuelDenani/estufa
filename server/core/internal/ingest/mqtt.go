package ingest

import (
	"context"
	"fmt"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// MQTTConfig is how the core reaches the broker.
type MQTTConfig struct {
	URL      string // tcp://host:1883
	Username string
	Password string
	ClientID string
}

// Connect connects to the broker and subscribes the handler to the telemetry
// and status topics. Subscriptions are restored after every reconnect.
func Connect(ctx context.Context, cfg MQTTConfig, h *Handler) (mqtt.Client, error) {
	opts := mqtt.NewClientOptions().
		AddBroker(cfg.URL).
		SetClientID(cfg.ClientID).
		SetUsername(cfg.Username).
		SetPassword(cfg.Password).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(5 * time.Second).
		SetMaxReconnectInterval(time.Minute).
		SetCleanSession(false).
		SetOrderMatters(true)

	onMessage := func(_ mqtt.Client, m mqtt.Message) {
		h.Handle(ctx, m.Topic(), m.Payload())
	}
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		h.Log.Info("mqtt connected", "broker", cfg.URL)
		filters := map[string]byte{TelemetryTopic: 1, StatusTopic: 1}
		if t := c.SubscribeMultiple(filters, onMessage); t.Wait() && t.Error() != nil {
			h.Log.Error("mqtt subscribe failed", "err", t.Error())
		}
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		h.Log.Warn("mqtt connection lost", "err", err)
	})

	client := mqtt.NewClient(opts)
	t := client.Connect()
	select {
	case <-t.Done():
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := t.Error(); err != nil {
		return nil, fmt.Errorf("mqtt connect: %w", err)
	}
	return client, nil
}
