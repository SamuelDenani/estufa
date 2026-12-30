package events

import "testing"

func TestPublishReachesEverySubscriber(t *testing.T) {
	var h Hub
	a, stopA := h.Subscribe()
	b, stopB := h.Subscribe()
	defer stopB()
	h.Publish(Node, map[string]string{"id": "bench-1"})
	for _, ch := range []<-chan Event{a, b} {
		if ev := <-ch; ev.Type != Node || string(ev.Data) != `{"id":"bench-1"}` {
			t.Errorf("event = %s %s", ev.Type, ev.Data)
		}
	}
	stopA()
	stopA() // twice is fine
	h.Publish(Node, 1)
	if _, open := <-a; open {
		t.Error("a stopped subscriber still got an event")
	}
	if ev := <-b; string(ev.Data) != "1" {
		t.Errorf("b got %s", ev.Data)
	}
}

func TestASlowSubscriberIsDroppedNotWaitedFor(t *testing.T) {
	var h Hub
	slow, stop := h.Subscribe()
	defer stop()
	for i := 0; i <= buffer; i++ {
		h.Publish(Reading, i)
	}
	n := 0
	for range slow {
		n++
	}
	if n != buffer {
		t.Errorf("read %d events before the channel closed, want %d", n, buffer)
	}
}

func TestNilHubDropsEvents(t *testing.T) {
	var h *Hub
	h.Publish(Reading, 1)
}
