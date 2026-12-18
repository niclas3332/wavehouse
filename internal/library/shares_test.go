package library

import (
	"context"
	"errors"
	"testing"

	"github.com/niclas3332/wavehouse/internal/db"
)

func TestShareLinks(t *testing.T) {
	s := testService(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO users (id, username, password_hash) VALUES ('u1', 'niclas', 'x'), ('u2', 'other', 'x')`,
		`INSERT INTO tracks (id, title, artist, album, duration_ms, source, file_path) VALUES ('t1', 'Nekodrift', 'Artist', 'Album', 120000, 'upload', 'a/t1.m4a')`,
	} {
		if _, err := s.Pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	token, err := s.ShareTrack(ctx, "u1", "t1")
	if err != nil || len(token) < 20 {
		t.Fatalf("share: %q %v", token, err)
	}
	if again, err := s.ShareTrack(ctx, "u1", "t1"); err != nil || again != token {
		t.Fatalf("sharing again gave %q %v, want the same link %q", again, err, token)
	}
	other, err := s.ShareTrack(ctx, "u2", "t1")
	if err != nil || other == token {
		t.Fatalf("another user got %q %v, want an own link", other, err)
	}
	if _, err := s.ShareTrack(ctx, "u1", "missing"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("sharing a missing song: %v, want not found", err)
	}

	tr, err := s.SharedTrack(ctx, token)
	if err != nil || tr.ID != "t1" || tr.Title != "Nekodrift" || s.FilePath(tr) == "" {
		t.Fatalf("shared track: %+v %v", tr, err)
	}
	if _, err := s.SharedTrack(ctx, "nope"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unknown link: %v, want not found", err)
	}

	list, err := s.Shares(ctx, "u1")
	if err != nil || len(list) != 1 || list[0].Token != token || list[0].Track.Title != "Nekodrift" {
		t.Fatalf("shares of u1: %+v %v", list, err)
	}
	if err := s.Unshare(ctx, "u2", token); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("u2 deleted the link of u1: %v", err)
	}
	if err := s.Unshare(ctx, "u1", token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SharedTrack(ctx, token); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("link still works after delete: %v", err)
	}

	// deleting the song removes its links
	if _, err := s.Pool.Exec(ctx, `DELETE FROM tracks WHERE id = 't1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SharedTrack(ctx, other); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("link of a deleted song: %v", err)
	}
}
