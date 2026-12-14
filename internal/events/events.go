// Package events sends change notifications to the open web UIs (Server-Sent
// Events). The UI reloads the affected data when an event arrives.
package events

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Event is one notification. Topic is e.g. "downloads", "library",
// "playlists", "review"; Data is optional.
type Event struct {
	Topic string `json:"topic"`
	Data  any    `json:"data,omitempty"`
	// UserID limits the event to one user ("" = everybody).
	UserID string `json:"-"`
}

// Broker distributes events to subscribers.
type Broker struct {
	mu   sync.Mutex
	subs map[chan Event]string // channel → user id
}

// New creates a broker.
func New() *Broker { return &Broker{subs: map[chan Event]string{}} }

// Publish sends an event to all matching subscribers (never blocks).
func (b *Broker) Publish(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch, uid := range b.subs {
		if e.UserID != "" && e.UserID != uid {
			continue
		}
		select {
		case ch <- e:
		default: // slow client: drop
		}
	}
}

// Serve streams events to the user until the request ends.
func (b *Broker) Serve(w http.ResponseWriter, r *http.Request, userID string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}
	ch := make(chan Event, 64)
	b.mu.Lock()
	b.subs[ch] = userID
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx: do not buffer
	fmt.Fprint(w, "retry: 5000\n\n")
	flusher.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case e := <-ch:
			data, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}
