// Package direct watches the services' own web APIs (YouTube Music,
// SoundCloud, Bandcamp). These APIs are not official and can change at any
// time. A call that fails or panics is turned into an error, counted in
// /metrics and listed for the admin page; the caller then falls back to
// yt-dlp where yt-dlp can do the same job.
package direct

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/niclas3332/wavehouse/internal/metrics"
)

// Failure is the last failure of one call of a service.
type Failure struct {
	Service  string     `json:"service"`
	Call     string     `json:"call"`
	Error    string     `json:"error"`
	Count    int        `json:"count"`    // failures since the first one
	First    time.Time  `json:"first"`    // first failure
	Last     time.Time  `json:"last"`     // newest failure
	Fallback string     `json:"fallback"` // what was used instead ("yt-dlp", "" = nothing)
	OKAt     *time.Time `json:"okAt"`     // newest success after the failure
}

// Tracker records failures. The zero value is not usable; use New.
type Tracker struct {
	Log *slog.Logger

	mu sync.Mutex
	m  map[string]*Failure
}

// New creates a tracker.
func New(log *slog.Logger) *Tracker { return &Tracker{Log: log, m: map[string]*Failure{}} }

// Call runs fn, turns a panic into an error and records a failure. fallback
// names what the caller uses instead ("" when nothing). A nil tracker only
// guards against panics.
func Call[T any](t *Tracker, ctx context.Context, service, call, fallback string, fn func() (T, error)) (v T, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%s %s: unexpected answer (panic: %v)", service, call, p)
		}
		t.record(ctx, service, call, fallback, err)
	}()
	return fn()
}

func (t *Tracker) record(ctx context.Context, service, call, fallback string, err error) {
	if t == nil || ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return
	}
	key := service + "/" + call
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.m[key]
	if err == nil {
		if f != nil && (f.OKAt == nil || f.OKAt.Before(f.Last)) {
			f.OKAt = &now
		}
		return
	}
	metrics.DirectAPIFailures.WithLabelValues(service, call).Inc()
	if f == nil || (f.OKAt != nil && now.Sub(f.Last) > 24*time.Hour) {
		f = &Failure{Service: service, Call: call, First: now}
		t.m[key] = f
	}
	f.Error, f.Last, f.Count, f.Fallback, f.OKAt = err.Error(), now, f.Count+1, fallback, nil
	if t.Log != nil {
		t.Log.Warn("direct service API failed", "service", service, "call", call, "fallback", fallback, "err", err)
	}
}

// Failures lists the failures of the last 7 days, newest first.
func (t *Tracker) Failures() []Failure {
	out := []Failure{}
	if t == nil {
		return out
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, f := range t.m {
		if time.Since(f.Last) > 7*24*time.Hour {
			delete(t.m, k)
			continue
		}
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out
}
