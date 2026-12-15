// The pair logic follows saundo's engine/cohort.go (github.com/4202217/saundo,
// GPL-3.0-only), commit 9be3595: one sender per HomePod, one start gate, the
// pair's group id and timing peers, and this server as PTP master.

package cast

import (
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
	raopio "github.com/niclas3332/wavehouse/internal/airplay/io"
	"github.com/niclas3332/wavehouse/internal/airplay/sender"
)

// pairSender plays on both HomePods of a stereo pair as one speaker. It looks
// like one sender to the output; every call runs on the output's driver
// goroutine.
type pairSender struct {
	members []device.Device
	snd     []airplaySender
	ev      sender.Events

	launched []bool
	reported bool // the start (or its failure) was reported
	failed   bool
	closed   bool
	stopping bool
}

// newPairSender builds one sender per member with mk; each gets callbacks
// that fold into the pair's ev.
func newPairSender(members []device.Device, ev sender.Events, mk func(i int, ev sender.Events) airplaySender) *pairSender {
	p := &pairSender{members: members, ev: ev, launched: make([]bool, len(members))}
	for i := range members {
		p.snd = append(p.snd, mk(i, p.memberEvents(i)))
	}
	return p
}

func (p *pairSender) memberEvents(i int) sender.Events {
	return sender.Events{
		Launched: func(ok bool, why string) { p.memberLaunched(i, ok, why) },
		Closed:   func() { p.memberClosed(i) },
		Preempted: func(reason string) {
			if p.ev.Preempted != nil {
				p.ev.Preempted(reason)
			}
		},
		PinRequired: func(name string) {
			if p.ev.PinRequired != nil {
				p.ev.PinRequired(name)
			}
		},
		CredentialsObtained: func(id, creds string) {
			if p.ev.CredentialsObtained != nil {
				p.ev.CredentialsObtained(id, creds)
			}
		},
		VolumeChanged: func(pct float64) {
			if p.ev.VolumeChanged != nil {
				p.ev.VolumeChanged(pct)
			}
		},
		ReceiverLatencyChanged: func(ms int) {
			if p.ev.ReceiverLatencyChanged != nil {
				p.ev.ReceiverLatencyChanged(ms)
			}
		},
	}
}

func (p *pairSender) memberLaunched(i int, ok bool, why string) {
	if p.stopping || p.reported {
		return
	}
	if !ok {
		p.reported, p.failed = true, true
		p.stopOthers(i)
		if p.ev.Launched != nil {
			p.ev.Launched(false, why)
		}
		return
	}
	p.launched[i] = true
	for _, l := range p.launched {
		if !l {
			return
		}
	}
	p.reported = true
	if p.ev.Launched != nil {
		p.ev.Launched(true, "")
	}
}

// memberClosed: one HomePod leaving ends the pair's session, reported once.
func (p *pairSender) memberClosed(i int) {
	if p.stopping || p.failed || p.closed {
		return
	}
	p.closed = true
	p.stopOthers(i)
	if p.ev.Closed != nil {
		p.ev.Closed()
	}
}

// stopOthers ends the sessions of the other members, so one HomePod never
// plays on alone. A sender's Stop reports nothing back.
func (p *pairSender) stopOthers(i int) {
	for j, s := range p.snd {
		if j != i {
			s.Stop()
		}
	}
}

// Start connects to both HomePods (the arguments name the pair; each member
// has its own address).
func (p *pairSender) Start(string, uint16, string) {
	p.reported, p.failed, p.closed, p.stopping = false, false, false, false
	clear(p.launched)
	for i, m := range p.members {
		p.snd[i].Start(m.Host, m.Port, m.Name)
	}
}

func (p *pairSender) Stop() {
	p.stopping = true
	for _, s := range p.snd {
		s.Stop()
	}
}

// HandleEvent routes a network event to the member it came from; the output
// stamps each event with its member's address.
func (p *pairSender) HandleEvent(ev raopio.Event) {
	for i, m := range p.members {
		if m.Host == ev.Peer.IP {
			p.snd[i].HandleEvent(ev)
			return
		}
	}
}

func (p *pairSender) Tick() {
	for _, s := range p.snd {
		s.Tick()
	}
}

func (p *pairSender) NextDeadline() time.Time {
	var best time.Time
	for _, s := range p.snd {
		if d := s.NextDeadline(); !d.IsZero() && (best.IsZero() || d.Before(best)) {
			best = d
		}
	}
	return best
}

func (p *pairSender) SetPaused(paused bool) bool {
	applied := true
	for _, s := range p.snd {
		if !s.SetPaused(paused) {
			applied = false
		}
	}
	return applied
}

func (p *pairSender) SetVolume(pct float64) {
	for _, s := range p.snd {
		s.SetVolume(pct)
	}
}

func (p *pairSender) InitialVolumePercent() (float64, bool) {
	for _, s := range p.snd {
		if pct, ok := s.InitialVolumePercent(); ok {
			return pct, true
		}
	}
	return 0, false
}

func (p *pairSender) SubmitPin(code string) {
	for _, s := range p.snd {
		s.SubmitPin(code)
	}
}

func (p *pairSender) PasswordRejected() bool {
	for _, s := range p.snd {
		if s.PasswordRejected() {
			return true
		}
	}
	return false
}

// State is streaming only when both stream, idle when none is active, else
// the earliest state of an active member.
func (p *pairSender) State() sender.State {
	if p.stopping {
		return sender.StateIdle
	}
	all, any := true, false
	earliest := sender.StateStreaming
	for _, s := range p.snd {
		st := s.State()
		if st != sender.StateStreaming {
			all = false
		}
		if st != sender.StateIdle {
			any = true
			earliest = min(earliest, st)
		}
	}
	switch {
	case all:
		return sender.StateStreaming
	case !any:
		return sender.StateIdle
	}
	return earliest
}

func (p *pairSender) SetNowPlaying(title, artist, album string, cover []byte, coverMIME string) {
	for _, s := range p.snd {
		s.SetNowPlaying(title, artist, album, cover, coverMIME)
	}
}
