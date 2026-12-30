package ingest

import (
	"context"
	"sync/atomic"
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

// Connect keeps a connection to the broker and subscribes the handler to the
// telemetry and status topics, again after every reconnect. It returns at once:
// the broker belongs to someone else and may start later, and the panel has
// history to show meanwhile.
func Connect(ctx context.Context, cfg MQTTConfig, h *Handler) mqtt.Client {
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

	opts.SetConnectionNotificationHandler(notAnswering(h, cfg.URL))

	client := mqtt.NewClient(opts)
	client.Connect()
	return client
}

// notAnswering logs the first failure in a row and then stays quiet: a broker
// that is off for a day is one line, not one every few seconds.
func notAnswering(h *Handler, url string) mqtt.ConnectionNotificationHandler {
	var told atomic.Bool
	return func(_ mqtt.Client, n mqtt.ConnectionNotification) {
		switch n := n.(type) {
		case mqtt.ConnectionNotificationConnected:
			told.Store(false)
		case mqtt.ConnectionNotificationBrokerFailed:
			if !told.Swap(true) {
				h.Log.Warn("mqtt broker not answering, trying again", "broker", url, "err", n.Reason)
			}
		}
	}
}
