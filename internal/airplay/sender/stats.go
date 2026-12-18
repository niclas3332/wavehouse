// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

package sender

import "time"

// Stats is one sender session's diagnostic counters. The engine reads it on
// the sender's event loop and aggregates it into the UI snapshot; it is not
// safe to call from another goroutine while a session is live.
type Stats struct {
	// Retransmits counts backlog packets served in answer to 0x55 requests.
	Retransmits uint64
	// LostPackets counts the packets the receiver asked for again: audio lost
	// on the way. MissedPackets counts those not served (gone from the
	// backlog, over the burst cap or the budget): a gap in the sound.
	LostPackets   uint64
	MissedPackets uint64
	// LateTicks counts pacer ticks that ended at least one packet behind the
	// wall-clock target after the capped burst.
	LateTicks uint64
	// Underruns counts audio packets padded with silence because the ring ran
	// dry while it was still being fed real audio, with the source back
	// within the window. A source that stays away is a pause: its silence run
	// is the stream's correct output and its short fills are never counted.
	Underruns uint64
	// SentBlocks counts audio packets at least one copy of which reached the
	// host. SendErrors counts the datagrams the host refused, including a
	// primary send whose duplicate still went out.
	SentBlocks uint64
	SendErrors uint64
	// EncryptErrors counts audio packets dropped because the AP2 cipher
	// refused the payload. A packet that cannot be encrypted is never sent.
	EncryptErrors uint64
	// SyncSkips counts PTP sync packets dropped while the follower had no
	// timeline. A nonzero count on a finished session explains a timing gap.
	SyncSkips uint64
	// LastSync is when the last timing packet was sent. Zero means the
	// session has not sent one.
	LastSync time.Time
	// BufferMS is the ring's buffered audio in milliseconds; BufferValid is
	// false when no ring is attached or the session is not streaming.
	BufferMS    float64
	BufferValid bool
	// CushionFrames is the real content buffer ahead of the pacer: the
	// resampler's staged source frames plus the ring's, in input frames. The
	// cushion controller holds it near the start cushion.
	CushionFrames uint64
	// CushionCorrPPM is the cushion controller's current content-rate
	// correction in ppm; 0 means no correction.
	CushionCorrPPM float64
	// CushionSat reports the correction clamped at the rail: the loop has no
	// authority left over the capture deficit, so the cushion drains into pads.
	CushionSat bool
	// FramesSent is the media frame count the pacer has put on the wire, so a
	// diagnostic can report the actual media rate against the wall clock.
	FramesSent uint64
	// WiFi is the receiver's snapshot from the stream SETUP response.
	WiFi WiFiMetrics
}

func (s *Sender) resetSessionCounters() {
	s.retransmits, s.lateTicks, s.underruns, s.sentBlocks, s.sendErrors = 0, 0, 0, 0, 0
	s.lostPackets, s.missedPackets = 0, 0
	s.pendingUnderruns = 0
	s.ringFed, s.lastFedFrames = false, 0
	s.encryptErrors = 0
	s.ptpSyncSkips = 0
	s.encryptFailStreak, s.sendFailStreak = 0, 0
	s.retransmitWindowStart, s.retransmitBudget = time.Time{}, 0
	s.lastSync = time.Time{}
	s.wifi = WiFiMetrics{}
}

// Stats returns the session's diagnostic counters.
func (s *Sender) Stats() Stats {
	stats := Stats{
		Retransmits:   s.retransmits,
		LostPackets:   s.lostPackets,
		MissedPackets: s.missedPackets,
		LateTicks:     s.lateTicks,
		Underruns:     s.underruns,
		SentBlocks:    s.sentBlocks,
		SendErrors:    s.sendErrors,
		EncryptErrors: s.encryptErrors,
		SyncSkips:     s.ptpSyncSkips,
		LastSync:      s.lastSync,
		WiFi:          s.wifi,
	}
	if s.ring != nil && s.inputRate > 0 {
		frames := float64(s.ring.Available()) / channels
		stats.BufferMS = frames / float64(s.inputRate) * 1000
		stats.BufferValid = s.state == StateStreaming
		stats.CushionFrames = uint64(frames)
		if s.resampler != nil {
			stats.CushionFrames += uint64(s.resampler.StagedFrames())
		}
	}
	stats.CushionCorrPPM = s.media.correctionPPM()
	stats.CushionSat = s.media.saturated
	stats.FramesSent = s.framesSent
	return stats
}
