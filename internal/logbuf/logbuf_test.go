package logbuf

import (
	"io"
	"log/slog"
	"testing"
)

func TestBuffer(t *testing.T) {
	b := New(3)
	log := slog.New(b.Handler(slog.NewTextHandler(io.Discard, nil))).With("component", "jobs")
	log.Info("not kept")
	for _, m := range []string{"a", "b", "c", "d"} {
		log.Warn(m, "ref", "youtube:x")
	}
	log.Error("e")
	got := b.List()
	if len(got) != 3 || got[0].Msg != "e" || got[1].Msg != "d" || got[2].Msg != "c" {
		t.Fatalf("got %+v", got)
	}
	if got[1].Attrs["component"] != "jobs" || got[1].Attrs["ref"] != "youtube:x" || got[0].Level != "ERROR" {
		t.Fatalf("attrs %+v", got[1])
	}
	b.Clear()
	if len(b.List()) != 0 {
		t.Fatal("not cleared")
	}
}
