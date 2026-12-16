package cast

import (
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func TestRegistryPrune(t *testing.T) {
	c := &fakeClock{t: time.Unix(1_000_000, 0)}
	r := NewRegistry(c.now)
	r.Upsert(Speaker{ID: "cast-ap-aabbccddeeff", Kind: "airplay", Name: "Küche"})
	c.t = c.t.Add(119 * time.Second)
	r.Prune()
	if _, ok := r.Get("cast-ap-aabbccddeeff"); !ok {
		t.Fatal("pruned too early")
	}
	c.t = c.t.Add(2 * time.Second)
	r.Prune()
	if _, ok := r.Get("cast-ap-aabbccddeeff"); ok {
		t.Fatal("not pruned after 121 s")
	}
}

func TestRegistryClaim(t *testing.T) {
	r := NewRegistry(time.Now)
	r.Upsert(Speaker{ID: "cast-ap-aabbccddeeff", Kind: "airplay", Name: "Heimkino", Detail: "Fernseher Apfel"})
	if err := r.Claim("cast-ap-aabbccddeeff", "u1", "niclas"); err != nil {
		t.Fatal(err)
	}
	if err := r.Claim("cast-ap-aabbccddeeff", "u1", "niclas"); err != nil {
		t.Fatal("the holder may claim again:", err)
	}
	if err := r.Claim("cast-ap-aabbccddeeff", "u2", "anna"); !errors.Is(err, ErrBusy) {
		t.Fatalf("second user: %v, want ErrBusy", err)
	}
	if d := r.Devices("u2"); len(d) != 1 || d[0].Busy != "niclas" || d[0].Name != "Heimkino" || d[0].Detail != "Fernseher Apfel" {
		t.Fatalf("devices of u2 = %+v", d)
	}
	if d := r.Devices("u1"); d[0].Busy != "" {
		t.Fatalf("the holder sees it as busy: %+v", d)
	}
	r.Release("cast-ap-aabbccddeeff", "u2") // not the holder: no effect
	if r.Holder("cast-ap-aabbccddeeff") != "u1" {
		t.Fatal("released by another user")
	}
	r.Release("cast-ap-aabbccddeeff", "u1")
	if err := r.Claim("cast-ap-aabbccddeeff", "u2", "anna"); err != nil {
		t.Fatal(err)
	}
	if err := r.Claim("cast-cc-nothere", "u1", "niclas"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("unknown speaker: %v, want ErrUnknown", err)
	}
}

func TestSpeakerIDs(t *testing.T) {
	pattern := regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
	ap := airplayID("AA:BB:CC:DD:EE:FF")
	cc := chromecastID("1234abcd-12ab-34cd-56ef-1234567890ab")
	if ap != "cast-ap-aabbccddeeff" {
		t.Fatalf("airplay id = %q", ap)
	}
	if cc != "cast-cc-1234abcd12ab34cd56ef1234567890ab" {
		t.Fatalf("chromecast id = %q", cc)
	}
	for _, id := range []string{ap, cc} {
		if !pattern.MatchString(id) {
			t.Fatalf("%q does not match the device id pattern", id)
		}
	}
}

func TestAirPlaySpeaker(t *testing.T) {
	tv := device.Device{ID: "D6:E1:4D:65:44:78", Name: "Fernseher Apfel", GroupName: "Heimkino", Model: "AppleTV14,1",
		Host: "192.168.178.50", Port: 7000, Auth: device.AuthHAPPIN, Online: true, AirPlay2: true}
	sp, ok := airplaySpeaker(tv)
	if !ok || sp.Name != "Heimkino" || sp.Detail != "Fernseher Apfel" || !sp.NeedsPin || sp.ID != "cast-ap-d6e14d654478" {
		t.Fatalf("apple tv: %+v %v", sp, ok)
	}
	kitchen := device.Device{ID: "36:5D:F8:6A:EB:A0", Name: "Küche", Model: "AudioAccessory5,1", Host: "h", Port: 7000,
		Auth: device.AuthHAPTransient, Online: true, AirPlay2: true}
	sp, ok = airplaySpeaker(kitchen)
	if !ok || sp.Name != "Küche" || sp.Detail != "" || sp.NeedsPin {
		t.Fatalf("homepod: %+v %v", sp, ok)
	}
	for name, d := range map[string]device.Device{
		"password":    {ID: "1", Name: "x", Auth: device.AuthHAPPassword, Online: true},
		"pair member": {ID: "2", Name: "x", Auth: device.AuthHAPTransient, StereoID: "95C1", Online: true},
		"own host":    {ID: "3", Name: "x", Auth: device.AuthHAPTransient, Local: true, Online: true},
		"offline":     {ID: "4", Name: "x", Auth: device.AuthHAPTransient},
		"fairplay":    {ID: "5", Name: "x", Auth: device.AuthLegacyPin, Online: true},
	} {
		if _, ok := airplaySpeaker(d); ok {
			t.Errorf("%s: listed, want left out", name)
		}
	}
}

// A pair member first seen alone (only its RAOP answer, no tsid yet) is
// listed; once discovery folds it into the pair it leaves the list at once,
// not two minutes later. Chromecasts keep their own timeout.
func TestRegistrySetAirPlay(t *testing.T) {
	c := &fakeClock{t: time.Unix(1_000_000, 0)}
	r := NewRegistry(c.now)
	changes := 0
	r.OnChange = func() { changes++ }
	r.Upsert(Speaker{ID: "cast-cc-1", Kind: "chromecast", Name: "Wohnzimmer"})
	r.SetAirPlay([]Speaker{
		{ID: "cast-ap-1", Kind: "airplay", Name: "Küche"},
		{ID: "cast-ap-2", Kind: "airplay", Name: "Niclas (2)"},
	})
	before := changes
	r.SetAirPlay([]Speaker{{ID: "cast-ap-1", Kind: "airplay", Name: "Küche"}})
	if _, ok := r.Get("cast-ap-2"); ok {
		t.Fatal("speaker gone from discovery is still listed")
	}
	if _, ok := r.Get("cast-ap-1"); !ok {
		t.Fatal("speaker still in discovery was removed")
	}
	if _, ok := r.Get("cast-cc-1"); !ok {
		t.Fatal("Chromecast removed by an AirPlay update")
	}
	if changes != before+1 {
		t.Fatalf("%d change calls, want 1", changes-before)
	}
	r.SetAirPlay([]Speaker{{ID: "cast-ap-1", Kind: "airplay", Name: "Küche"}})
	if changes != before+1 {
		t.Fatal("an unchanged list reported a change")
	}
}

// A HomePod stereo pair is one speaker named after both HomePods; a pair
// with a member missing is left out.
func TestAirPlayStereoPair(t *testing.T) {
	pair := device.Device{ID: "stereo:95C11C1D-3A61", Name: "Home Theater", GroupName: "Home Theater",
		StereoID: "95C11C1D-3A61", Model: "AudioAccessory1,1", Online: true, AirPlay2: true, Auth: device.AuthHAPTransient,
		Members: []device.Device{{ID: "EA", Name: "Niclas", Host: "10.0.0.1", Port: 7000, Online: true},
			{ID: "46", Name: "Niclas (2)", Host: "10.0.0.2", Port: 7000, Online: true}}}
	sp, ok := airplaySpeaker(pair)
	if !ok || sp.Name != "Niclas + Niclas (2)" || sp.Detail != "" || sp.ID != "cast-ap-stereo95c11c1d3a61" || sp.AirPlay == nil {
		t.Fatalf("pair: %+v %v", sp, ok)
	}
	half := pair
	half.Online = false
	half.Members = pair.Members[:1]
	if _, ok := airplaySpeaker(half); ok {
		t.Fatal("pair with one member listed")
	}
}

func groupRegistry() *Registry {
	r := NewRegistry(time.Now)
	r.Upsert(Speaker{ID: "cast-ap-bbb", Kind: "airplay", Name: "Küche", AirPlay: &device.Device{Host: "10.0.0.5"}})
	r.Upsert(Speaker{ID: "cast-ap-aaa", Kind: "airplay", Name: "Gay + Hetero", AirPlay: &device.Device{Host: "10.0.0.1"}})
	r.Upsert(Speaker{ID: "cast-ap-ccc", Kind: "airplay", Name: "Heimkino", NeedsPin: true, AirPlay: &device.Device{}})
	r.Upsert(Speaker{ID: "cast-cc-ddd", Kind: "chromecast", Name: "Wohnzimmer"})
	return r
}

// Several speakers have one id: theirs, sorted, joined by commas.
func TestGroupID(t *testing.T) {
	if got := GroupID([]string{"cast-ap-bbb", "cast-ap-aaa", "cast-ap-bbb"}); got != "cast-ap-aaa,cast-ap-bbb" {
		t.Fatalf("GroupID = %q", got)
	}
	if got := GroupID([]string{"cast-ap-bbb"}); got != "cast-ap-bbb" {
		t.Fatalf("GroupID of one = %q", got)
	}
}

// A group id gives one speaker that plays its speakers in the order of the id.
func TestRegistryGetGroup(t *testing.T) {
	r := groupRegistry()
	sp, ok := r.Get("cast-ap-aaa,cast-ap-bbb")
	if !ok {
		t.Fatal("group not found")
	}
	if sp.ID != "cast-ap-aaa,cast-ap-bbb" || sp.Kind != "airplay" || len(sp.Group) != 2 ||
		sp.Group[0].ID != "cast-ap-aaa" || sp.Group[1].ID != "cast-ap-bbb" {
		t.Fatalf("group speaker %+v", sp)
	}
	if sp.Name != "Gay + Hetero, Küche" {
		t.Fatalf("group name %q", sp.Name)
	}
	for _, id := range []string{
		"cast-ap-aaa,cast-ap-zzz", // one is not in the network
		"cast-ap-aaa,cast-cc-ddd", // a Chromecast plays alone
		"cast-ap-aaa,cast-ap-ccc", // a speaker that pairs with a code plays alone
		"cast-ap-bbb,cast-ap-aaa", // not sorted
		"cast-ap-aaa,cast-ap-aaa", // twice the same
	} {
		if _, ok := r.Get(id); ok {
			t.Fatalf("Get(%q) found a group", id)
		}
	}
}

// A group is claimed whole or not at all, and released whole.
func TestRegistryClaimGroup(t *testing.T) {
	r := groupRegistry()
	if err := r.Claim("cast-ap-bbb", "u2", "anna"); err != nil {
		t.Fatal(err)
	}
	if err := r.Claim("cast-ap-aaa,cast-ap-bbb", "u1", "niclas"); !errors.Is(err, ErrBusy) {
		t.Fatalf("claim of a group with a busy speaker: %v, want ErrBusy", err)
	}
	if h := r.Holder("cast-ap-aaa"); h != "" {
		t.Fatalf("the free speaker was claimed by %q", h)
	}
	r.Release("cast-ap-bbb", "u2")
	if err := r.Claim("cast-ap-aaa,cast-ap-bbb", "u1", "niclas"); err != nil {
		t.Fatal(err)
	}
	if r.Holder("cast-ap-aaa") != "u1" || r.Holder("cast-ap-bbb") != "u1" {
		t.Fatal("not every speaker of the group is held")
	}
	r.Release("cast-ap-aaa,cast-ap-bbb", "u1")
	if r.Holder("cast-ap-aaa") != "" || r.Holder("cast-ap-bbb") != "" {
		t.Fatal("the group was not released whole")
	}
	if err := r.Claim("cast-ap-aaa,cast-ap-zzz", "u1", "niclas"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("claim of an unknown group: %v, want ErrUnknown", err)
	}
}

// Chromecasts and speakers that pair with a code play only alone; the menu
// offers no check box for them.
func TestRegistryDevicesMarkSpeakersThatPlayAlone(t *testing.T) {
	alone := map[string]bool{}
	for _, d := range groupRegistry().Devices("u1") {
		alone[d.ID] = d.Alone
	}
	if alone["cast-ap-aaa"] || alone["cast-ap-bbb"] || !alone["cast-ap-ccc"] || !alone["cast-cc-ddd"] {
		t.Fatalf("alone = %v, want only the code speaker and the Chromecast", alone)
	}
}

// A speaker someone plays on stays listed when a search misses it, so its group
// keeps playing and it can be unticked.
func TestRegistryKeepsASpeakerInUse(t *testing.T) {
	r := groupRegistry()
	group := GroupID([]string{"cast-ap-aaa", "cast-ap-bbb"})
	if err := r.Claim(group, "u1", "niclas"); err != nil {
		t.Fatal(err)
	}
	var a Speaker
	for _, s := range r.List() {
		if s.ID == "cast-ap-aaa" {
			a = s
		}
	}
	r.SetAirPlay([]Speaker{a})
	if _, ok := r.Get("cast-ap-bbb"); !ok {
		t.Fatal("a speaker in use left the list")
	}
	r.Release(group, "u1")
	r.SetAirPlay([]Speaker{a})
	if _, ok := r.Get("cast-ap-bbb"); ok {
		t.Fatal("a free speaker that the search missed is still listed")
	}
}
