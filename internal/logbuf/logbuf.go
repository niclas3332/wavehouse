// Package logbuf keeps the last warnings and errors of the server log in
// memory for the admin's error log (lost on restart).
package logbuf

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// Entry is one warning or error.
type Entry struct {
	Time  time.Time         `json:"time"`
	Level string            `json:"level"` // WARN, ERROR
	Msg   string            `json:"msg"`
	Attrs map[string]string `json:"attrs"`
}

// Buffer holds the last entries (a ring).
type Buffer struct {
	mu      sync.Mutex
	entries []Entry
	next    int
	size    int
}

// New keeps up to size entries.
func New(size int) *Buffer { return &Buffer{entries: make([]Entry, 0, size), size: size} }

func (b *Buffer) add(e Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.entries) < b.size {
		b.entries = append(b.entries, e)
		return
	}
	b.entries[b.next] = e
	b.next = (b.next + 1) % b.size
}

// List returns the entries, newest first.
func (b *Buffer) List() []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Entry, 0, len(b.entries))
	out = append(out, b.entries[b.next:]...)
	out = append(out, b.entries[:b.next]...)
	slices.Reverse(out)
	return out
}

// Clear removes all entries.
func (b *Buffer) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries, b.next = b.entries[:0], 0
}

// Handler passes every record to next and keeps warnings and errors.
func (b *Buffer) Handler(next slog.Handler) slog.Handler { return &handler{next: next, buf: b} }

type handler struct {
	next  slog.Handler
	buf   *Buffer
	attrs []slog.Attr // with the group prefix in the key
	group string
}

func (h *handler) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		e := Entry{Time: r.Time, Level: r.Level.String(), Msg: r.Message, Attrs: map[string]string{}}
		for _, a := range h.attrs {
			e.Attrs[a.Key] = a.Value.String()
		}
		r.Attrs(func(a slog.Attr) bool {
			e.Attrs[h.key(a.Key)] = a.Value.String()
			return true
		})
		h.buf.add(e)
	}
	return h.next.Handle(ctx, r)
}

func (h *handler) key(k string) string {
	if h.group == "" {
		return k
	}
	return h.group + "." + k
}

func (h *handler) WithAttrs(as []slog.Attr) slog.Handler {
	attrs := slices.Clone(h.attrs)
	for _, a := range as {
		attrs = append(attrs, slog.Attr{Key: h.key(a.Key), Value: a.Value})
	}
	return &handler{next: h.next.WithAttrs(as), buf: h.buf, attrs: attrs, group: h.group}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{next: h.next.WithGroup(name), buf: h.buf, attrs: h.attrs, group: h.key(name)}
}
