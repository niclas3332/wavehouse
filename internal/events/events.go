// Package events sends change notifications to the open web UIs (Server-Sent
// Events). The UI reloads the affected data when an event arrives.
package events

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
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

// Device is an open app (browser tab) that can play the sound of the user's
// player.
type Device struct {
	ID      string `json:"id"`
	Browser string `json:"browser"`
	OS      string `json:"os"`
}

type presence struct {
	dev   Device
	since time.Time
	conns int
	timer *time.Timer
}

// DeviceGrace is how long a device stays listed after its connection ends
// (a reload connects again within it).
const DeviceGrace = 8 * time.Second

// Broker distributes events to subscribers and knows the connected devices.
type Broker struct {
	mu      sync.Mutex
	subs    map[chan Event]string           // channel → user id
	devices map[string]map[string]*presence // user id → device id
	// OnDeviceGone is called when a device stayed away for DeviceGrace; at is
	// when its connection ended.
	OnDeviceGone func(userID, deviceID string, at time.Time)
}

// New creates a broker.
func New() *Broker {
	return &Broker{subs: map[chan Event]string{}, devices: map[string]map[string]*presence{}}
}

// Devices returns the connected devices of the user, oldest first.
func (b *Broker) Devices(userID string) []Device {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.devicesLocked(userID)
}

func (b *Broker) devicesLocked(userID string) []Device {
	ps := make([]*presence, 0, len(b.devices[userID]))
	for _, p := range b.devices[userID] {
		ps = append(ps, p)
	}
	slices.SortFunc(ps, func(x, y *presence) int { return x.since.Compare(y.since) })
	out := make([]Device, len(ps))
	for i, p := range ps {
		out[i] = p.dev
	}
	return out
}

// Online tells whether the device is connected (or within DeviceGrace).
func (b *Broker) Online(userID, deviceID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.devices[userID][deviceID] != nil
}

func (b *Broker) connect(userID string, d Device) {
	b.mu.Lock()
	m := b.devices[userID]
	if m == nil {
		m = map[string]*presence{}
		b.devices[userID] = m
	}
	p := m[d.ID]
	isNew := p == nil
	if isNew {
		p = &presence{dev: d, since: time.Now()}
		m[d.ID] = p
	}
	p.conns++
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	list := b.devicesLocked(userID)
	b.mu.Unlock()
	if isNew {
		b.Publish(Event{Topic: "devices", Data: list, UserID: userID})
	}
}

func (b *Broker) disconnect(userID, deviceID string) {
	at := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.devices[userID][deviceID]
	if p == nil {
		return
	}
	p.conns--
	if p.conns > 0 {
		return
	}
	p.timer = time.AfterFunc(DeviceGrace, func() {
		b.mu.Lock()
		if p.conns > 0 || b.devices[userID][deviceID] != p {
			b.mu.Unlock()
			return
		}
		delete(b.devices[userID], deviceID)
		if len(b.devices[userID]) == 0 {
			delete(b.devices, userID)
		}
		list := b.devicesLocked(userID)
		b.mu.Unlock()
		b.Publish(Event{Topic: "devices", Data: list, UserID: userID})
		if b.OnDeviceGone != nil {
			b.OnDeviceGone(userID, deviceID, at)
		}
	})
}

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

// Serve streams events to the user until the request ends. dev (optional) is
// the device of the connection: it is listed while connected.
func (b *Broker) Serve(w http.ResponseWriter, r *http.Request, userID string, dev *Device) {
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
	if dev != nil {
		b.connect(userID, *dev)
		defer b.disconnect(userID, dev.ID)
	}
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
			// a named event (not a comment): the browser sees that the stream is alive
			fmt.Fprint(w, "event: ping\ndata: \n\n")
			flusher.Flush()
		case e := <-ch:
			data, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}
