package jobs

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/media"
	"github.com/niclas3332/wavehouse/internal/ytdlp"
)

// PausedError says that a service waits after a rate limit. Jobs that get it
// are snoozed until the pause ends; they use up no attempt and do not fail.
type PausedError struct {
	Service string
	Until   time.Time
}

func (e *PausedError) Error() string {
	return fmt.Sprintf("%s is paused until %s after a rate limit", e.Service, e.Until.Format(time.RFC3339))
}

// waitError says that the service has no free download slot right now.
type waitError struct{ d time.Duration }

func (e *waitError) Error() string { return "waiting for a download slot" }

// snooze turns a pause or a wait into a River snooze; other errors stay.
// A pause gets up to 60 s of jitter, so not all jobs start at the same moment.
func snooze(err error) (error, bool) {
	var pe *PausedError
	if errors.As(err, &pe) {
		return river.JobSnooze(time.Until(pe.Until) + time.Duration(rand.IntN(60))*time.Second), true
	}
	var we *waitError
	if errors.As(err, &we) {
		return river.JobSnooze(we.d), true
	}
	return err, false
}

// checkPause returns a PausedError while the service waits.
func (s *Service) checkPause(ctx context.Context, service string) error {
	pauses, err := s.Lib.Pauses(ctx)
	if err != nil {
		return err
	}
	for _, p := range pauses {
		if p.Service == service {
			return &PausedError{Service: service, Until: p.Until}
		}
	}
	return nil
}

// rateLimited pauses the service when err is a rate limit (or, on YouTube,
// a refused download: HTTP 403, mostly cookies that are not accepted any
// more) and returns a PausedError for it; other errors are returned unchanged.
// The pause holds back the whole queue of the service: waiting songs try the
// other services (see switchService) or wait for the end of the pause.
func (s *Service) rateLimited(ctx context.Context, service string, err error) error {
	if err == nil || !(ytdlp.IsRateLimit(err) || service == media.YouTube && ytdlp.IsForbidden(err)) {
		return err
	}
	st, serr := s.Lib.GetSettings(ctx)
	if serr != nil {
		return serr
	}
	until, perr := s.Lib.SetPause(ctx, service, time.Now().Add(time.Duration(st.RateLimitPauseMinutes)*time.Minute), err.Error())
	if perr != nil {
		return perr
	}
	s.Log.Warn("rate limit: service paused", "service", service, "until", until, "err", err)
	s.Events.Publish(events.Event{Topic: "pauses"})
	return &PausedError{Service: service, Until: until}
}

// Resume ends the pause of a service and starts its waiting jobs now.
func (s *Service) Resume(ctx context.Context, service string) error {
	if err := s.Lib.DeletePause(ctx, service); err != nil {
		return err
	}
	params := river.NewJobListParams().States(rivertype.JobStateScheduled, rivertype.JobStateRetryable).
		Kinds(DownloadArgs{}.Kind(), MatchArgs{}.Kind(), SyncArgs{}.Kind()).First(10000)
	res, err := s.client.JobList(ctx, params)
	if err != nil {
		return err
	}
	for _, j := range res.Jobs {
		if _, err := s.client.JobRetry(ctx, j.ID); err != nil {
			return err
		}
	}
	s.Events.Publish(events.Event{Topic: "pauses"})
	s.Events.Publish(events.Event{Topic: "downloads"})
	return nil
}

// limiter keeps the download rules per service: at most ParallelDownloads at
// once and a random wait between two downloads.
type limiter struct {
	mu     sync.Mutex
	active map[string]int
	next   map[string]time.Time // earliest start of the next download
}

func randWait(st *library.Settings) time.Duration {
	lo, hi := st.DownloadWaitMinSeconds, st.DownloadWaitMaxSeconds
	if hi <= lo {
		return time.Duration(lo) * time.Second
	}
	return time.Duration(lo)*time.Second + time.Duration(rand.Int64N(int64(hi-lo)*int64(time.Second)))
}

// acquire takes a download slot. Without a free slot it returns a waitError.
func (l *limiter) acquire(service string, st *library.Settings) (release func(), err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active == nil {
		l.active, l.next = map[string]int{}, map[string]time.Time{}
	}
	now := time.Now()
	if l.active[service] >= max(st.ParallelDownloads, 1) {
		return nil, &waitError{d: max(randWait(st), 5*time.Second)}
	}
	if n := l.next[service]; now.Before(n) {
		return nil, &waitError{d: n.Sub(now) + time.Duration(rand.IntN(1000))*time.Millisecond}
	}
	l.active[service]++
	l.next[service] = now.Add(randWait(st))
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.active[service]--
		// the wait counts from the end of a download
		if n := time.Now().Add(randWait(st)); n.After(l.next[service]) {
			l.next[service] = n
		}
	}, nil
}
