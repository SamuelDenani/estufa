package ingest

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// The broker is shared and may start after the core.
func TestConnectDoesNotWaitForTheBroker(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := closed.Addr().String()
	closed.Close()

	var log lockedBuffer
	h := &Handler{Log: slog.New(slog.NewTextHandler(&log, nil)), Now: time.Now}
	start := time.Now()
	client := Connect(context.Background(), MQTTConfig{URL: "tcp://" + addr, Username: "u", Password: "hunter2", ClientID: "c"}, h)
	defer client.Disconnect(0)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %s with no broker", took)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(log.String(), "not answering") {
		if time.Now().After(deadline) {
			t.Fatalf("nothing said about the broker: %q", log.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if bytes.Contains([]byte(log.String()), []byte("hunter2")) {
		t.Error("the password is in the log")
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
