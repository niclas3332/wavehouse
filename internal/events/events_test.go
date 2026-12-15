package events

import (
	"testing"
	"time"
)

func speakerBroker() *Broker {
	b := New()
	b.Speakers = func(userID string) []Device {
		busy := ""
		if userID == "u2" {
			busy = "niclas"
		}
		return []Device{{ID: "cast-ap-aabbccddeeff", Kind: "airplay", Name: "Heimkino", Detail: "Fernseher Apfel", Busy: busy}}
	}
	return b
}

func TestDevicesIncludesSpeakers(t *testing.T) {
	b := speakerBroker()
	b.connect("u1", Device{ID: "tab-00000001", Browser: "Firefox", OS: "macOS"})
	list := b.Devices("u1")
	if len(list) != 2 || list[0].ID != "tab-00000001" || list[1].ID != "cast-ap-aabbccddeeff" || list[1].Kind != "airplay" {
		t.Fatalf("devices = %+v, want the tab then the speaker", list)
	}
}

func TestOnlineBusySpeaker(t *testing.T) {
	b := speakerBroker()
	if !b.Online("u1", "cast-ap-aabbccddeeff") {
		t.Fatal("a free speaker is online")
	}
	if b.Online("u2", "cast-ap-aabbccddeeff") {
		t.Fatal("a speaker used by another user is not online for u2")
	}
	if b.Online("u1", "cast-cc-unknown") {
		t.Fatal("an unknown speaker is not online")
	}
}

func TestSubscribeGetsUserEvents(t *testing.T) {
	b := New()
	ch, cancel := b.Subscribe("u1")
	b.Publish(Event{Topic: "player", UserID: "u2"})
	b.Publish(Event{Topic: "player", UserID: "u1"})
	select {
	case e := <-ch:
		if e.UserID != "u1" {
			t.Fatalf("got an event of %q", e.UserID)
		}
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
	select {
	case e := <-ch:
		t.Fatalf("unexpected event %+v", e)
	default:
	}
	cancel()
	b.Publish(Event{Topic: "player", UserID: "u1"})
	select {
	case e, ok := <-ch:
		if ok {
			t.Fatalf("event after cancel: %+v", e)
		}
	default:
	}
}

func TestDevicesChanged(t *testing.T) {
	b := speakerBroker()
	ch, cancel := b.Subscribe("u1")
	defer cancel()
	b.DevicesChanged("")
	select {
	case e := <-ch:
		if e.Topic != "devices" || len(e.Data.([]Device)) != 1 {
			t.Fatalf("event = %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("no devices event")
	}
}

// A group of speakers is online when every speaker of it is.
func TestOnlineSpeakerGroup(t *testing.T) {
	b := New()
	b.Speakers = func(string) []Device {
		return []Device{{ID: "cast-ap-aaa", Kind: "airplay"}, {ID: "cast-ap-bbb", Kind: "airplay"},
			{ID: "cast-ap-ccc", Kind: "airplay", Busy: "anna"}}
	}
	if !b.Online("u1", "cast-ap-aaa,cast-ap-bbb") {
		t.Fatal("a group of free speakers is online")
	}
	if b.Online("u1", "cast-ap-aaa,cast-ap-ccc") {
		t.Fatal("a group with a busy speaker is not online")
	}
	if b.Online("u1", "cast-ap-aaa,cast-ap-zzz") {
		t.Fatal("a group with a missing speaker is not online")
	}
}
