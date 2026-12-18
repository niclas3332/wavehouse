package cast

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/ptp"
	"github.com/niclas3332/wavehouse/internal/airplay/sender"
)

type fakeStats struct{ st sender.Stats }

func (f *fakeStats) Stats() sender.Stats { return f.st }

type fakePTPClock struct{ st ptp.Stats }

func (f *fakePTPClock) Stats() ptp.Stats { return f.st }

// logRecorder keeps the log records of a test.
type logRecorder struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (l *logRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (l *logRecorder) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recs = append(l.recs, r)
	return nil
}
func (l *logRecorder) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logRecorder) WithGroup(string) slog.Handler      { return l }

// take returns the records since the last call as "LEVEL message k=v …".
func (l *logRecorder) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, r := range l.recs {
		line := r.Level.String() + " " + r.Message
		r.Attrs(func(a slog.Attr) bool {
			line += " " + a.Key + "=" + a.Value.String()
			return true
		})
		out = append(out, line)
	}
	l.recs = nil
	return out
}

func TestStatsReportFindsLossAndGaps(t *testing.T) {
	rec := &logRecorder{}
	left := &fakeStats{}
	right := &fakeStats{}
	clock := &fakePTPClock{st: ptp.Stats{Ready: true, OffsetNS: 1.5e6, RoundTripNS: 4e6}}
	o := &airplayOutput{sp: Speaker{Name: "Wohnzimmer"}, log: slog.New(rec), watch: []*watchedReceiver{
		{name: "HomePod links", snd: left, clock: clock},
		{name: "HomePod rechts", snd: right},
	}}
	t0 := time.Date(2026, 12, 18, 21, 0, 0, 0, time.UTC)

	o.reportStats(t0) // the first report: the minute summary, nothing wrong
	got := rec.take()
	if len(got) != 4 || !strings.HasPrefix(got[0], "DEBUG") || !strings.HasPrefix(got[1], "INFO airplay: last minute") {
		t.Fatalf("first report %q", got)
	}

	// 10 s later: the left one lost 3 of 1250 packets and got all back, the
	// right one lost 40, 5 of them for good, and once ran dry
	left.st = sender.Stats{SentBlocks: 1250, LostPackets: 3, Retransmits: 3, CushionFrames: 4410}
	right.st = sender.Stats{SentBlocks: 1250, LostPackets: 40, Retransmits: 35, MissedPackets: 5, Underruns: 1}
	o.reportStats(t0.Add(10 * time.Second))
	got = rec.take()
	if len(got) != 2 {
		t.Fatalf("10 s report %q", got)
	}
	if !strings.HasPrefix(got[0], "DEBUG airplay: stream ok") || !strings.Contains(got[0], "receiver=HomePod links") ||
		!strings.Contains(got[0], "lost=3") || !strings.Contains(got[0], "loss_pct=0.24") || !strings.Contains(got[0], "ptp_offset_ms=1.5") {
		t.Errorf("left %q", got[0])
	}
	for _, want := range []string{"WARN airplay: ", "5 packets lost for good", "1 packets padded with silence", "packet loss 3.2 %",
		"speaker=Wohnzimmer", "receiver=HomePod rechts", "sent=1250", "lost=40", "missed=5"} {
		if !strings.Contains(got[1], want) {
			t.Errorf("right %q misses %q", got[1], want)
		}
	}

	// the clock lost its sync, the right speaker started a new session (its
	// counters begin at 0 again)
	clock.st.Ready = false
	left.st.SentBlocks = 2500
	right.st = sender.Stats{SentBlocks: 100}
	o.reportStats(t0.Add(20 * time.Second))
	got = rec.take()
	if len(got) != 2 || !strings.HasPrefix(got[0], "WARN") || !strings.Contains(got[0], "PTP clock not synced") ||
		!strings.Contains(got[0], "sent=1250") {
		t.Fatalf("20 s report %q", got)
	}
	if !strings.HasPrefix(got[1], "DEBUG airplay: stream ok") || !strings.Contains(got[1], "sent=100") || !strings.Contains(got[1], "lost=0") {
		t.Errorf("new session %q", got[1])
	}

	// a minute after the first summary: the next one, over the whole minute
	clock.st.Ready = true
	o.reportStats(t0.Add(60 * time.Second))
	got = rec.take()
	if len(got) != 4 || !strings.HasPrefix(got[1], "INFO airplay: last minute") || !strings.Contains(got[1], "sent=2500") ||
		!strings.Contains(got[1], "lost=3") {
		t.Fatalf("minute report %q", got)
	}
}
