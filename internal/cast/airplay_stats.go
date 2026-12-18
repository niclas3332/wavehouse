package cast

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/ptp"
	"github.com/niclas3332/wavehouse/internal/airplay/sender"
)

// Every 10 s while a song plays the output looks at the counters of each
// receiver: a warning names what went wrong (lost packets, gaps, an empty
// buffer, a late server, a clock out of sync), a clean stream logs at debug.
// Once a minute an info line sums the minute up.
const (
	statsEvery     = 10 * time.Second
	statsInfoEvery = time.Minute
	// a loss of 1 % or more of the packets is reported even when the speaker
	// got them all again: the Wi-Fi is close to its limit
	lossWarnPct = 1.0
)

type statsReader interface{ Stats() sender.Stats }

type clockReader interface{ Stats() ptp.Stats }

// watchedReceiver is one receiver whose stream the output reports on.
type watchedReceiver struct {
	name  string
	snd   statsReader
	clock clockReader // nil: no PTP clock that follows this receiver
	short sender.Stats
	long  sender.Stats
}

// followerClock returns the clock when it follows a receiver (single
// HomePods); a stereo pair runs on this server's clock and has nothing to tell.
func followerClock(c any) clockReader {
	if f, ok := c.(*ptp.Follower); ok && f != nil {
		return f
	}
	return nil
}

// streamDelta is what changed between two snapshots of one session.
type streamDelta struct {
	sent, lost, missed, retransmits, underruns, late, sendErrors, encryptErrors, syncSkips uint64
}

// deltaOf compares with prev; a counter below its old value means a new
// session began (its counters start at 0), so the whole of cur counts.
func deltaOf(prev, cur sender.Stats) streamDelta {
	if cur.SentBlocks < prev.SentBlocks || cur.LostPackets < prev.LostPackets || cur.MissedPackets < prev.MissedPackets ||
		cur.Retransmits < prev.Retransmits || cur.Underruns < prev.Underruns || cur.LateTicks < prev.LateTicks ||
		cur.SendErrors < prev.SendErrors || cur.EncryptErrors < prev.EncryptErrors || cur.SyncSkips < prev.SyncSkips {
		prev = sender.Stats{}
	}
	return streamDelta{
		sent:          cur.SentBlocks - prev.SentBlocks,
		lost:          cur.LostPackets - prev.LostPackets,
		missed:        cur.MissedPackets - prev.MissedPackets,
		retransmits:   cur.Retransmits - prev.Retransmits,
		underruns:     cur.Underruns - prev.Underruns,
		late:          cur.LateTicks - prev.LateTicks,
		sendErrors:    cur.SendErrors - prev.SendErrors,
		encryptErrors: cur.EncryptErrors - prev.EncryptErrors,
		syncSkips:     cur.SyncSkips - prev.SyncSkips,
	}
}

func (d streamDelta) lossPct() float64 {
	if d.sent == 0 {
		return 0
	}
	return float64(d.lost) * 100 / float64(d.sent)
}

// problems names what went wrong in the interval; none means a clean stream.
func problems(d streamDelta, clock *ptp.Stats) []string {
	var out []string
	if d.missed > 0 {
		out = append(out, fmt.Sprintf("%d packets lost for good", d.missed))
	}
	if d.underruns > 0 {
		out = append(out, fmt.Sprintf("%d packets padded with silence (the buffer ran dry)", d.underruns))
	}
	if d.late > 0 {
		out = append(out, fmt.Sprintf("%d late send ticks (the server fell behind)", d.late))
	}
	if d.sendErrors > 0 {
		out = append(out, fmt.Sprintf("%d send errors", d.sendErrors))
	}
	if d.encryptErrors > 0 {
		out = append(out, fmt.Sprintf("%d packets not encrypted", d.encryptErrors))
	}
	if d.syncSkips > 0 {
		out = append(out, fmt.Sprintf("%d sync packets skipped (no PTP time)", d.syncSkips))
	}
	if pct := d.lossPct(); pct >= lossWarnPct {
		out = append(out, fmt.Sprintf("packet loss %.1f %%", pct))
	}
	if clock != nil && !clock.Ready {
		out = append(out, "PTP clock not synced")
	}
	return out
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// streamAttrs are the log attributes of one receiver's interval.
func streamAttrs(d streamDelta, cur sender.Stats, clock *ptp.Stats) []any {
	out := []any{"sent", d.sent, "lost", d.lost, "loss_pct", round2(d.lossPct()), "retransmitted", d.retransmits,
		"missed", d.missed, "underruns", d.underruns, "late_ticks", d.late, "send_errors", d.sendErrors,
		"sync_skips", d.syncSkips, "buffer_ms", round2(float64(cur.CushionFrames) * 1000 / pcmRate),
		"rate_ppm", round2(cur.CushionCorrPPM)}
	if cur.WiFi.Valid {
		out = append(out, "wifi_rssi", cur.WiFi.RSSI, "wifi_band", fmt.Sprint(cur.WiFi.Band))
	}
	if clock != nil {
		out = append(out, "ptp_synced", clock.Ready, "ptp_offset_ms", round2(clock.OffsetNS/1e6),
			"ptp_rtt_ms", round2(clock.RoundTripNS/1e6), "ptp_rejected", clock.Rejected)
	}
	return out
}

// reportStats logs the stream of every receiver (driver goroutine only: the
// senders' counters are not safe to read from elsewhere).
func (o *airplayOutput) reportStats(now time.Time) {
	info := o.infoAt.IsZero() || now.Sub(o.infoAt) >= statsInfoEvery
	for _, w := range o.watch {
		cur := w.snd.Stats()
		var clock *ptp.Stats
		if w.clock != nil {
			cs := w.clock.Stats()
			clock = &cs
		}
		d := deltaOf(w.short, cur)
		args := append([]any{"speaker", o.sp.Name, "receiver", w.name}, streamAttrs(d, cur, clock)...)
		if p := problems(d, clock); len(p) > 0 {
			o.log.Warn("airplay: "+strings.Join(p, ", "), args...)
		} else {
			o.log.Debug("airplay: stream ok", args...)
		}
		w.short = cur
		if info {
			dl := deltaOf(w.long, cur)
			o.log.Info("airplay: last minute", append([]any{"speaker", o.sp.Name, "receiver", w.name}, streamAttrs(dl, cur, clock)...)...)
			w.long = cur
		}
	}
	o.statsAt = now
	if info {
		o.infoAt = now
	}
}
