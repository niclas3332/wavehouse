package library

import (
	"testing"
	"time"
)

func ids(items []SourceItem) string {
	s := ""
	for _, it := range items {
		s += it.ExternalID
	}
	return s
}

func TestNewest(t *testing.T) {
	day := func(d int) *time.Time { v := time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC); return &v }
	// Spotify liked songs: newest first in the list, but the order must stay
	dated := []SourceItem{{ExternalID: "a", AddedAt: day(9)}, {ExternalID: "b", AddedAt: day(3)},
		{ExternalID: "c", AddedAt: day(7)}, {ExternalID: "d", AddedAt: day(1)}}
	if got := ids(Newest(dated, 2)); got != "ac" {
		t.Errorf("dated: got %q, want ac", got)
	}
	// same date: the later position counts as newer
	same := []SourceItem{{ExternalID: "a", AddedAt: day(1)}, {ExternalID: "b", AddedAt: day(1)}, {ExternalID: "c", AddedAt: day(1)}}
	if got := ids(Newest(same, 2)); got != "bc" {
		t.Errorf("same date: got %q, want bc", got)
	}
	// YouTube playlist without dates: the last positions
	plain := []SourceItem{{ExternalID: "a"}, {ExternalID: "b"}, {ExternalID: "c"}}
	if got := ids(Newest(plain, 2)); got != "bc" {
		t.Errorf("plain: got %q, want bc", got)
	}
	if got := ids(Newest(plain, 0)); got != "abc" {
		t.Errorf("no limit: got %q, want abc", got)
	}
	if got := ids(Newest(plain, 5)); got != "abc" {
		t.Errorf("limit above size: got %q, want abc", got)
	}
}
