package library

import (
	"context"
	"testing"

	"github.com/niclas3332/wavehouse/internal/media"
)

func TestAddItemsToManualPlaylist(t *testing.T) {
	s := testService(t)
	ctx := context.Background()
	if _, err := s.Pool.Exec(ctx, `INSERT INTO users (id, username, password_hash) VALUES ('u1', 'niclas', 'x')`); err != nil {
		t.Fatal(err)
	}
	p, err := s.CreatePlaylist(ctx, "u1", "Phonk Drive", "")
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, id := range []string{"111", "222"} {
		item, _, err := s.AddSingle(ctx, "u1", media.NewRef(media.SoundCloud, id), SongMeta{Title: "song " + id})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, item)
	}
	if err := s.AddItems(ctx, "u1", p.ID, ids); err != nil {
		t.Fatal(err)
	}
	items, err := s.Items(ctx, "u1", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Pending == nil || items[0].Pending.Title != "song 111" || items[1].Position != 1 {
		t.Fatalf("items %+v", items)
	}
	imported, err := s.ImportPlaylist(ctx, "u1", "youtube", "https://www.youtube.com/playlist?list=PLx", "YT", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddItems(ctx, "u1", imported.ID, ids); !IsNotManual(err) {
		t.Fatalf("imported playlist: %v", err)
	}
}
