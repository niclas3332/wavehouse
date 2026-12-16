// Package cast plays the shared player of a user on speakers in the home
// network: AirPlay 2 receivers (HomePod, Apple TV) and Chromecasts. The
// server streams the sound itself; the phone or browser only picks the
// speaker and controls the player.
package cast

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
	"github.com/niclas3332/wavehouse/internal/events"
)

// Speaker is a speaker found in the network.
type Speaker struct {
	ID     string // cast-ap-… or cast-cc-…
	Kind   string // airplay, chromecast
	Name   string // shown name (group name like "Heimkino" when set)
	Detail string // the device's own name when Name is the group name
	Model  string
	Host   string
	Port   uint16
	// NeedsPin: the speaker pairs once with a code shown on it (Apple TV)
	NeedsPin bool
	AirPlay  *device.Device
	Seen     time.Time
	// Group: the speakers played together when this is a group of several
	Group []Speaker
}

// How long a speaker stays listed after it was last seen.
const keepUnseen = 2 * time.Minute

var (
	// ErrBusy: another user plays on the speaker.
	ErrBusy = errors.New("the speaker is used by another user")
	// ErrUnknown: the speaker is not in the network (any more).
	ErrUnknown = errors.New("unknown speaker")
)

type holder struct{ userID, name string }

// Registry keeps the speakers in the network and who plays on each.
type Registry struct {
	mu       sync.Mutex
	now      func() time.Time
	speakers map[string]Speaker
	holders  map[string]holder
	// OnChange is called when the list or a holder changed (outside the lock).
	OnChange func()
}

// NewRegistry creates an empty registry; now is the clock (time.Now).
func NewRegistry(now func() time.Time) *Registry {
	return &Registry{now: now, speakers: map[string]Speaker{}, holders: map[string]holder{}}
}

func (r *Registry) changed() {
	if r.OnChange != nil {
		r.OnChange()
	}
}

// Upsert adds a speaker or refreshes it.
func (r *Registry) Upsert(s Speaker) {
	r.mu.Lock()
	s.Seen = r.now()
	old, ok := r.speakers[s.ID]
	r.speakers[s.ID] = s
	r.mu.Unlock()
	if !ok || old.Name != s.Name || old.Detail != s.Detail {
		r.changed()
	}
}

// SetAirPlay replaces the AirPlay speakers with the list of the last search.
// Discovery already keeps receivers over missed answers, so a receiver that
// left its list (gone, or found to be half of a stereo pair) leaves at once.
func (r *Registry) SetAirPlay(list []Speaker) {
	now := r.now()
	keep := make(map[string]bool, len(list))
	r.mu.Lock()
	changed := false
	for _, s := range list {
		keep[s.ID] = true
		s.Seen = now
		old, ok := r.speakers[s.ID]
		if !ok || old.Name != s.Name || old.Detail != s.Detail {
			changed = true
		}
		r.speakers[s.ID] = s
	}
	for id, s := range r.speakers {
		// a speaker someone plays on stays until it is free: its group plays on
		// and it can be unticked
		if s.Kind == "airplay" && !keep[id] && !r.inUseLocked(id) {
			delete(r.speakers, id)
			changed = true
		}
	}
	r.mu.Unlock()
	if changed {
		r.changed()
	}
}

// Prune removes speakers not seen for two minutes.
func (r *Registry) Prune() {
	cutoff := r.now().Add(-keepUnseen)
	r.mu.Lock()
	removed := false
	for id, s := range r.speakers {
		if s.Seen.Before(cutoff) && !r.inUseLocked(id) {
			delete(r.speakers, id)
			removed = true
		}
	}
	r.mu.Unlock()
	if removed {
		r.changed()
	}
}

// inUseLocked tells whether a user plays on the speaker (r.mu held).
func (r *Registry) inUseLocked(id string) bool {
	_, ok := r.holders[id]
	return ok
}

// List returns the speakers sorted by name.
func (r *Registry) List() []Speaker {
	r.mu.Lock()
	out := make([]Speaker, 0, len(r.speakers))
	for _, s := range r.speakers {
		out = append(out, s)
	}
	r.mu.Unlock()
	slices.SortFunc(out, func(a, b Speaker) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// GroupID is the id of several speakers played together: their ids, sorted,
// without repeats, joined by commas. One speaker keeps its own id.
func GroupID(ids []string) string {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return strings.Join(slices.Compact(ids), ",")
}

// Get returns a speaker by id. A group id (see GroupID) gives a speaker whose
// Group lists its speakers; only AirPlay speakers that need no code play in a
// group.
func (r *Registry) Get(id string) (Speaker, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !strings.Contains(id, ",") {
		s, ok := r.speakers[id]
		return s, ok
	}
	ids := strings.Split(id, ",")
	if GroupID(ids) != id {
		return Speaker{}, false
	}
	g := Speaker{ID: id, Kind: "airplay"}
	names := make([]string, 0, len(ids))
	for _, one := range ids {
		s, ok := r.speakers[one]
		if !ok || s.Kind != "airplay" || s.AirPlay == nil || s.NeedsPin {
			return Speaker{}, false
		}
		g.Group = append(g.Group, s)
		names = append(names, s.Name)
	}
	g.Name = strings.Join(names, ", ")
	return g, true
}

// Claim marks the speaker (every speaker of a group) as used by the user. It
// fails with ErrBusy when another user plays on one, and with ErrUnknown when
// one is not in the network; then it claims none.
func (r *Registry) Claim(id, userID, userName string) error {
	ids := strings.Split(id, ",")
	r.mu.Lock()
	added := false
	for _, one := range ids {
		if _, ok := r.speakers[one]; !ok {
			r.mu.Unlock()
			return ErrUnknown
		}
		if h, held := r.holders[one]; held && h.userID != userID {
			r.mu.Unlock()
			return ErrBusy
		}
	}
	for _, one := range ids {
		if _, held := r.holders[one]; !held {
			added = true
		}
		r.holders[one] = holder{userID: userID, name: userName}
	}
	r.mu.Unlock()
	if added {
		r.changed()
	}
	return nil
}

// Release frees the speaker (every speaker of a group) the user holds.
func (r *Registry) Release(id, userID string) {
	r.mu.Lock()
	freed := false
	for _, one := range strings.Split(id, ",") {
		if h, held := r.holders[one]; held && h.userID == userID {
			delete(r.holders, one)
			freed = true
		}
	}
	r.mu.Unlock()
	if freed {
		r.changed()
	}
}

// Holder returns the id of the user who plays on the speaker ("" = free).
func (r *Registry) Holder(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.holders[id].userID
}

// Devices returns the speakers as devices of the user: Busy names another
// user who plays on one.
func (r *Registry) Devices(userID string) []events.Device {
	list := r.List()
	out := make([]events.Device, len(list))
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, s := range list {
		d := events.Device{ID: s.ID, Kind: s.Kind, Name: s.Name, Detail: s.Detail,
			Alone: s.Kind != "airplay" || s.NeedsPin}
		if h, ok := r.holders[s.ID]; ok && h.userID != userID {
			d.Busy = h.name
		}
		out[i] = d
	}
	return out
}

// airplayID is the device id of an AirPlay speaker: its MAC-like id without
// colons, lower case.
func airplayID(id string) string {
	return "cast-ap-" + strings.ToLower(strings.NewReplacer(":", "", "-", "").Replace(id))
}

// chromecastID is the device id of a Chromecast: its uuid without dashes.
func chromecastID(uuid string) string {
	return "cast-cc-" + strings.ToLower(strings.ReplaceAll(uuid, "-", ""))
}

// stereoPairSpeaker is a HomePod stereo pair as one speaker, named after both
// HomePods (the pair's own group name is often the room or home theater).
func stereoPairSpeaker(d device.Device) (Speaker, bool) {
	if !d.Online || len(d.Members) != 2 {
		return Speaker{}, false
	}
	names := make([]string, 0, 2)
	for _, m := range d.Members {
		if m.Local || m.Host == "" || m.Port == 0 {
			return Speaker{}, false
		}
		switch m.Auth {
		case device.AuthNone, device.AuthSetup, device.AuthHAPTransient:
		default:
			return Speaker{}, false
		}
		names = append(names, m.Name)
	}
	dev := d
	return Speaker{ID: airplayID(d.ID), Kind: "airplay", Name: strings.Join(names, " + "), Model: d.Model,
		Host: d.Host, Port: d.Port, AirPlay: &dev}, true
}

// airplaySpeaker turns a found AirPlay receiver into a speaker. Left out are
// receivers that need a password, members of a stereo pair (they play through
// their Apple TV), this host itself, offline ones and old Apple TVs (FairPlay).
func airplaySpeaker(d device.Device) (Speaker, bool) {
	if d.IsStereoGroup() {
		return stereoPairSpeaker(d)
	}
	if !d.Online || d.Local || d.StereoID != "" || len(d.Members) > 0 {
		return Speaker{}, false
	}
	switch d.Auth {
	case device.AuthNone, device.AuthSetup, device.AuthHAPTransient, device.AuthHAPPIN:
	default:
		return Speaker{}, false
	}
	s := Speaker{ID: airplayID(d.ID), Kind: "airplay", Name: d.Name, Model: d.Model, Host: d.Host, Port: d.Port,
		NeedsPin: d.Auth == device.AuthHAPPIN}
	if g := strings.TrimSpace(d.GroupName); g != "" && g != d.Name {
		s.Name, s.Detail = g, d.Name
	}
	dev := d
	s.AirPlay = &dev
	return s, true
}
