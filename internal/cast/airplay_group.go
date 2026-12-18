package cast

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
	raopio "github.com/niclas3332/wavehouse/internal/airplay/io"
	"github.com/niclas3332/wavehouse/internal/airplay/ptp"
	"github.com/niclas3332/wavehouse/internal/airplay/sender"
	"github.com/niclas3332/wavehouse/internal/audio/ring"
)

// groupUnit is one speaker of a group: a single receiver or a stereo pair.
type groupUnit struct {
	id    string // speaker id (cast-ap-…)
	name  string
	hosts []string // addresses of its receivers; network events are routed by them
	port  uint16   // a single receiver is started at hosts[0]:port
	snd   airplaySender
	rings []*ring.Buffer // the rings its senders read; they leave the fanout when it drops
}

// groupSender plays on several speakers at once, with one start for all. It
// looks like one sender to the output; every call runs on the output's
// driver goroutine. The start succeeds only when every speaker starts; a
// speaker that leaves later is dropped and the others play on.
type groupSender struct {
	units []groupUnit
	fan   *ring.Fanout
	ev    sender.Events
	// dropped reports a speaker that left while the group plays
	dropped func(name string)
	// onStart gives the senders a new shared start gate for the members
	// (receivers) that start now
	onStart func(members int)
	// volumesChanged reports the volume of each speaker left (percent, by
	// speaker id) after it changed
	volumesChanged func(map[string]float64)

	launched []bool
	gone     []bool // dropped in this session
	latency  []int
	// each speaker plays at level × volume: volume is the loudest speaker's
	// percent, level its share of it (1 for the loudest)
	level    []float64
	volume   float64
	hasVol   bool
	reported bool
	failed   bool
	closed   bool
	stopping bool
}

func newGroupSender(n int, fan *ring.Fanout, ev sender.Events, mk func(i int, ev sender.Events) groupUnit) *groupSender {
	g := &groupSender{fan: fan, ev: ev, launched: make([]bool, n), gone: make([]bool, n), latency: make([]int, n),
		level: make([]float64, n)}
	for i := range n {
		g.level[i] = 1
		g.units = append(g.units, mk(i, g.unitEvents(i)))
	}
	return g
}

func (g *groupSender) unitEvents(i int) sender.Events {
	return sender.Events{
		Launched: func(ok bool, why string) { g.unitLaunched(i, ok, why) },
		Closed:   func() { g.unitClosed(i, "") },
		// another app took this speaker: it leaves the group
		Preempted: func(why string) { g.unitClosed(i, why) },
		PinRequired: func(name string) {
			if g.ev.PinRequired != nil {
				g.ev.PinRequired(name)
			}
		},
		ReceiverLatencyChanged: func(ms int) {
			g.latency[i] = ms
			if g.ev.ReceiverLatencyChanged != nil {
				g.ev.ReceiverLatencyChanged(slices.Max(g.latency))
			}
		},
		// the volumes are set in wavehouse; changes on the speaker itself are
		// not taken over
		VolumeChanged: func(float64) {},
	}
}

func (g *groupSender) unitLaunched(i int, ok bool, why string) {
	if g.stopping || g.reported || g.gone[i] {
		return
	}
	if !ok {
		g.reported, g.failed = true, true
		for j, u := range g.units {
			if j != i {
				u.snd.Stop()
			}
		}
		if g.ev.Launched != nil {
			g.ev.Launched(false, g.units[i].name+": "+why)
		}
		return
	}
	g.launched[i] = true
	for j, l := range g.launched {
		if !l && !g.gone[j] {
			return
		}
	}
	g.reported = true
	// each speaker keeps the volume it had; one that does not tell takes the
	// loudest of the others
	known := make([]float64, len(g.units))
	has := make([]bool, len(g.units))
	loudest, found := 0.0, false
	for j, u := range g.units {
		if pct, ok := u.snd.InitialVolumePercent(); ok && !g.gone[j] {
			known[j], has[j] = pct, true
			loudest, found = max(loudest, pct), true
		}
	}
	if found {
		for j := range known {
			if !has[j] {
				known[j] = loudest
			}
		}
		g.hasVol = true
		g.setVolumes(known)
	}
	g.changed()
	if g.ev.Launched != nil {
		g.ev.Launched(true, "")
	}
}

// unitClosed drops a speaker that left; the group closes with the last one.
// Before the start was reported a failing speaker reports through Launched.
// takenBy is set when another app took the speaker: when it was the last one,
// the group reports a takeover, not an error.
func (g *groupSender) unitClosed(i int, takenBy string) {
	if g.stopping || g.failed || g.closed || !g.reported || g.gone[i] {
		return
	}
	g.gone[i] = true
	g.units[i].snd.Stop()
	for _, r := range g.units[i].rings {
		g.fan.Remove(r)
	}
	if !slices.Contains(g.gone, false) {
		g.closed = true
		if takenBy != "" && g.ev.Preempted != nil {
			g.ev.Preempted(takenBy)
			return
		}
		if g.ev.Closed != nil {
			g.ev.Closed()
		}
		return
	}
	g.setVolumes(g.volumes()) // the loudest may have left
	if g.dropped != nil {
		g.dropped(g.units[i].name)
	}
	g.changed()
}

// volumes is the percent each speaker plays at (by unit; dropped ones too).
func (g *groupSender) volumes() []float64 {
	out := make([]float64, len(g.units))
	for i := range g.units {
		out[i] = math.Round(g.level[i]*g.volume*100) / 100
	}
	return out
}

// setVolumes stores the percent of each speaker left as levels of the
// loudest. All at 0 keeps the levels, so turning up again restores them.
func (g *groupSender) setVolumes(v []float64) {
	loudest := 0.0
	for i, pct := range v {
		if !g.gone[i] {
			loudest = max(loudest, pct)
		}
	}
	g.volume = loudest
	if loudest == 0 {
		return
	}
	for i, pct := range v {
		g.level[i] = pct / loudest
	}
}

func (g *groupSender) changed() {
	if g.volumesChanged == nil || !g.hasVol {
		return
	}
	out := map[string]float64{}
	for i, pct := range g.volumes() {
		if !g.gone[i] {
			out[g.units[i].id] = pct
		}
	}
	g.volumesChanged(out)
}

// SetUnitVolume sets the volume of one speaker (percent); the others stay.
// False when the speaker is not in the group (any more).
func (g *groupSender) SetUnitVolume(id string, pct float64) bool {
	for i, u := range g.units {
		if u.id != id || g.gone[i] {
			continue
		}
		v := g.volumes()
		v[i] = pct
		g.hasVol = true
		g.setVolumes(v)
		if g.volume == 0 {
			g.level[i] = 0 // all quiet: this one stays at 0 when the others come back
		}
		u.snd.SetVolume(pct)
		g.changed()
		return true
	}
	return false
}

// live calls f for each speaker still in the group.
func (g *groupSender) live(f func(s airplaySender)) {
	for i, u := range g.units {
		if !g.gone[i] {
			f(u.snd)
		}
	}
}

// Start connects to every speaker of the group again, the dropped ones too
// (the arguments name the group; each speaker has its own address).
func (g *groupSender) Start(string, uint16, string) {
	g.reported, g.failed, g.closed, g.stopping = false, false, false, false
	clear(g.launched)
	clear(g.gone)
	members := 0
	for _, u := range g.units {
		for _, r := range u.rings {
			g.fan.Add(r)
		}
		members += len(u.rings)
	}
	if g.onStart != nil {
		g.onStart(members)
	}
	for _, u := range g.units {
		u.snd.Start(u.hosts[0], u.port, u.name)
	}
}

func (g *groupSender) Stop() {
	g.stopping = true
	g.live(func(s airplaySender) { s.Stop() })
}

func (g *groupSender) HandleEvent(ev raopio.Event) {
	for _, u := range g.units {
		if slices.Contains(u.hosts, ev.Peer.IP) {
			u.snd.HandleEvent(ev)
			return
		}
	}
}

func (g *groupSender) Tick() { g.live(func(s airplaySender) { s.Tick() }) }

func (g *groupSender) NextDeadline() time.Time {
	var best time.Time
	g.live(func(s airplaySender) {
		if d := s.NextDeadline(); !d.IsZero() && (best.IsZero() || d.Before(best)) {
			best = d
		}
	})
	return best
}

func (g *groupSender) SetPaused(paused bool) bool {
	applied := true
	g.live(func(s airplaySender) {
		if !s.SetPaused(paused) {
			applied = false
		}
	})
	return applied
}

// SetVolume sets the group volume (the loudest speaker, percent); every
// speaker moves in the same proportion.
func (g *groupSender) SetVolume(pct float64) {
	g.volume, g.hasVol = pct, true
	for i, v := range g.volumes() {
		if !g.gone[i] {
			g.units[i].snd.SetVolume(v)
		}
	}
	g.changed()
}

// InitialVolumePercent is the group volume (the loudest speaker) once every
// speaker started.
func (g *groupSender) InitialVolumePercent() (float64, bool) {
	return g.volume, g.hasVol && g.reported && !g.failed
}

func (g *groupSender) SubmitPin(code string) { g.live(func(s airplaySender) { s.SubmitPin(code) }) }

func (g *groupSender) PasswordRejected() bool {
	rejected := false
	g.live(func(s airplaySender) { rejected = rejected || s.PasswordRejected() })
	return rejected
}

// State is streaming only when every speaker left streams, idle when none
// is active, else the earliest state of an active one.
func (g *groupSender) State() sender.State {
	if g.stopping {
		return sender.StateIdle
	}
	all, active := true, false
	earliest := sender.StateStreaming
	g.live(func(s airplaySender) {
		st := s.State()
		if st != sender.StateStreaming {
			all = false
		}
		if st != sender.StateIdle {
			active = true
			earliest = min(earliest, st)
		}
	})
	switch {
	case !active:
		return sender.StateIdle
	case all:
		return sender.StateStreaming
	}
	return earliest
}

func (g *groupSender) SetNowPlaying(title, artist, album string, cover []byte, coverMIME string) {
	g.live(func(s airplaySender) { s.SetNowPlaying(title, artist, album, cover, coverMIME) })
}

// newAirPlayGroup plays on several speakers at once: single receivers and
// stereo pairs, one sender per receiver and one start gate for all. One PTP
// hub follows the clocks of single HomePods and is the clock of the pairs.
func newAirPlayGroup(sp Speaker, ffmpeg, identity string, log *slog.Logger) (Output, error) {
	var follow, lead []string
	var hosts []*raopio.Host
	var ips []string
	unitHosts := make([][]int, len(sp.Group))
	for i, s := range sp.Group {
		if s.AirPlay == nil {
			return nil, fmt.Errorf("%s is no AirPlay receiver", s.Name)
		}
		d := *s.AirPlay
		receivers := []device.Device{d}
		if d.IsStereoGroup() {
			receivers = d.Members
		}
		for _, m := range receivers {
			unitHosts[i] = append(unitHosts[i], len(hosts))
			hosts, ips = append(hosts, raopio.NewHost()), append(ips, m.Host)
			switch {
			case !usesPTP(d):
			case d.IsStereoGroup():
				lead = append(lead, m.Host)
			default:
				follow = append(follow, m.Host)
			}
		}
	}
	closeHosts := func() {
		for _, h := range hosts {
			h.Close()
		}
	}
	var hub *ptp.Hub
	if len(follow)+len(lead) > 0 {
		h, err := ptp.NewHub(follow, lead)
		if err != nil {
			closeHosts()
			return nil, fmt.Errorf("PTP clock: %w", err)
		}
		h.Start()
		hub = h
	}
	merged, stop := mergeHostEvents(hosts, ips)
	var g *groupSender
	var watch []*watchedReceiver
	o := newAirPlay(sp, ffmpeg, log, func(ev sender.Events, r *ring.Buffer, fan *ring.Fanout) airplaySender {
		var senders []*sender.Sender
		firstRing := true
		newSender := func(h int, name string, m device.Device, mev sender.Events, logger func(sender.Level, string, ...any)) (*sender.Sender, *ring.Buffer) {
			mr := r
			if !firstRing {
				mr = ring.New(ringSamples)
				fan.Add(mr)
			}
			firstRing = false
			s := sender.New(hosts[h], mev, logger)
			s.SetIdentity(sender.Identity{Name: "wavehouse", DeviceID: identity, Model: "iPhone14,3"})
			s.SetLatency(latencyMs)
			s.SetPrefill(2)
			s.AttachRing(mr)
			s.SetInputFormat(pcmRate)
			s.SetPulledSource(true)
			s.SetFamily(m.Family)
			w := &watchedReceiver{name: name, snd: s}
			if hub != nil {
				if c := hub.ClockFor(m.Host); c != nil {
					s.SetPTPClock(c)
					w.clock = followerClock(c)
				}
			}
			watch = append(watch, w)
			senders = append(senders, s)
			return s, mr
		}
		g = newGroupSender(len(sp.Group), fan, ev, func(i int, uev sender.Events) groupUnit {
			s := sp.Group[i]
			d := *s.AirPlay
			u := groupUnit{id: s.ID, name: s.Name, port: d.Port}
			for _, h := range unitHosts[i] {
				u.hosts = append(u.hosts, ips[h])
			}
			if !d.IsStereoGroup() {
				snd, mr := newSender(unitHosts[i][0], s.Name, d, uev, senderLog(s, log))
				snd.SetAuth(d.Auth, d.AirPlay2, d.ID, "", "")
				u.snd, u.rings = snd, []*ring.Buffer{mr}
				return u
			}
			u.snd = newPairSender(d.Members, uev, func(j int, mev sender.Events) airplaySender {
				m := d.Members[j]
				snd, mr := newSender(unitHosts[i][j], s.Name+" / "+m.Name, m, mev, senderLog(s, log.With("member", m.Name)))
				snd.SetAuth(m.Auth, m.Auth.IsHAP(), m.ID, "", "")
				snd.SetGroupUUID(d.StereoID)
				snd.SetTimingPeers(u.hosts)
				snd.SetChannel(sender.ChannelStereo)
				u.rings = append(u.rings, mr)
				return snd
			})
			return u
		})
		// a new gate for every session: a gate seals once
		g.onStart = func(members int) {
			gate := sender.NewStartGate(sender.StartGateConfig{Members: members, Cushion: sender.DefaultStartCushion, Trim: fan})
			for _, s := range senders {
				s.SetStartGate(gate)
			}
		}
		return g
	}, merged)
	// set before the first command reaches the driver, which is the first
	// moment the group reports anything
	o.attachGroup(g)
	o.watchReceivers(watch)
	o.extra = func() {
		close(stop)
		closeHosts()
		if hub != nil {
			hub.Stop()
		}
	}
	return o, nil
}

// attachGroup passes what the group reports to the renderer: a speaker that
// left, and the volumes (the group volume is the loudest speaker's).
func (o *airplayOutput) attachGroup(g *groupSender) {
	g.dropped = func(name string) { o.emit(OutputEvent{Kind: "dropped", Name: name}) }
	g.volumesChanged = func(pcts map[string]float64) {
		vols := make(map[string]float64, len(pcts))
		for id, pct := range pcts {
			vols[id] = pct / 100
		}
		o.volume, o.hasVol = g.volume/100, true
		o.emit(OutputEvent{Kind: "volume", Volume: o.volume})
		o.emit(OutputEvent{Kind: "volumes", Volumes: vols})
	}
}

// SetSpeakerVolume sets the volume (0…1) of one speaker of a group.
func (o *airplayOutput) SetSpeakerVolume(ctx context.Context, speakerID string, v float64) error {
	ok := false
	if err := o.do(ctx, func() {
		if g, isGroup := o.snd.(*groupSender); isGroup {
			ok = g.SetUnitVolume(speakerID, v*100)
		}
	}); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s does not play in this group", speakerID)
	}
	return nil
}

// mergeHostEvents forwards the events of all hosts into one channel, each
// stamped with the address of the receiver whose sockets it came from.
// Closing stop ends the forwarding.
func mergeHostEvents(hosts []*raopio.Host, ips []string) (<-chan raopio.Event, chan struct{}) {
	merged := make(chan raopio.Event, 64)
	stop := make(chan struct{})
	for i, h := range hosts {
		go func(h *raopio.Host, ip string) {
			for {
				select {
				case <-stop:
					return
				case ev := <-h.Events():
					ev.Peer.IP = ip
					select {
					case merged <- ev:
					case <-stop:
						return
					}
				}
			}
		}(h, ips[i])
	}
	return merged, stop
}
