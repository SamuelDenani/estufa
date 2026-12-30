// Package events tells open screens what changed. Everything goes through
// memory: SQLite has a single connection, and a screen left open must never
// hold it.
package events

import (
	"encoding/json"
	"sync"
)

// Event types.
const (
	Reading = "reading"
	Node    = "node"
	Request = "request"
	Photo   = "photo"
)

// Event is one change, already encoded, so a slow reader costs nothing more.
type Event struct {
	Type string
	Data []byte
}

// buffer is how many events a subscriber may be behind. A greenhouse sends a
// few per minute, so a full buffer means the reader is gone.
const buffer = 32

// Hub fans events out to the subscribers. The zero value is ready to use, and
// a nil Hub drops everything.
type Hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// Subscribe returns a channel of events and a function that ends it. The
// channel is closed when the subscriber falls behind: it should reconnect and
// read the current state again.
func (h *Hub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, buffer)
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[chan Event]struct{}{}
	}
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		h.drop(ch)
		h.mu.Unlock()
	}
}

// drop needs h.mu.
func (h *Hub) drop(ch chan Event) {
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
}

// Publish sends an event to every subscriber and never waits. Call it after
// the commit, never inside a transaction.
func (h *Hub) Publish(kind string, v any) {
	if h == nil {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- Event{Type: kind, Data: data}:
		default:
			h.drop(ch)
		}
	}
}
