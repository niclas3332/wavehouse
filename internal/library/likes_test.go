package library

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/media"
)

// testService creates a fresh database on the local test Postgres (env
// WAVEHOUSE_TEST_DB, e.g. postgres://wh:…@127.0.0.1:54330/postgres) and
// migrates it. Without the variable the test is skipped.
func testService(t *testing.T) *Service {
	t.Helper()
	base := os.Getenv("WAVEHOUSE_TEST_DB")
	if base == "" {
		t.Skip("WAVEHOUSE_TEST_DB not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "wh_test_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template0"); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(base)
	u.Path = "/" + name
	pool, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return &Service{Pool: pool, DataDir: t.TempDir(), MediaDir: t.TempDir()}
}

type likeFixture struct {
	s      *Service
	ctx    context.Context
	user   string
	listID string
}

func newLikeFixture(t *testing.T) *likeFixture {
	f := &likeFixture{s: testService(t), ctx: context.Background(), user: "u1"}
	f.exec(t, `INSERT INTO users (id, username, password_hash) VALUES ('u1', 'niclas', 'x')`)
	p, err := f.s.ImportPlaylist(f.ctx, f.user, "yourspotify", "liked", "Liked Songs", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	f.listID = p.ID
	return f
}

func (f *likeFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.s.Pool.Exec(f.ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}

// track adds a library track for the Spotify song id and returns the track id.
func (f *likeFixture) track(t *testing.T, id string) string {
	t.Helper()
	f.exec(t, `INSERT INTO tracks (id, title, source, file_path, media_ref) VALUES ($1, $1, 'youtube', $1, $2)`,
		"t-"+id, media.NewRef(media.YouTube, "v-"+id).String())
	return "t-" + id
}

func items(ids ...string) []SourceItem {
	out := make([]SourceItem, len(ids))
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range ids {
		at := base.Add(time.Duration(len(ids)-i) * time.Hour) // first = newest, like Spotify
		out[i] = SourceItem{Source: "spotify", ExternalID: id, Title: id, AddedAt: &at}
	}
	return out
}

// sync stores the full list like the sync worker: members first, then the limited items.
func (f *likeFixture) sync(t *testing.T, limit int, ids ...string) {
	t.Helper()
	all := items(ids...)
	if err := f.s.SyncLikeMembers(f.ctx, f.listID, all); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ReplaceItems(f.ctx, f.listID, f.user, "", "", "", Newest(all, limit)); err != nil {
		t.Fatal(err)
	}
}

// link gives the source item of the Spotify song id its track.
func (f *likeFixture) link(t *testing.T, id string) {
	t.Helper()
	ref := media.NewRef(media.YouTube, "v-"+id)
	f.exec(t, `UPDATE external_items SET media_ref = $2, status = 'downloading' WHERE source = 'spotify' AND external_id = $1`, id, ref.String())
	if err := f.s.LinkTrack(f.ctx, ref, f.track(t, id)); err != nil {
		t.Fatal(err)
	}
}

func (f *likeFixture) likes(t *testing.T) []string {
	t.Helper()
	rows, err := f.s.Pool.Query(f.ctx, `SELECT track_id || ':' || origin FROM likes WHERE user_id = $1
		ORDER BY rank NULLS FIRST, created_at DESC, track_id`, f.user)
	if err != nil {
		t.Fatal(err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (f *likeFixture) listed(t *testing.T) bool {
	t.Helper()
	list, err := f.s.Playlists(f.ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(list, func(p Playlist) bool { return p.ID == f.listID })
}

func TestAsLikesMovesSongsInOrderAndHidesPlaylist(t *testing.T) {
	f := newLikeFixture(t)
	f.sync(t, 0, "a", "b", "c")
	for _, id := range []string{"a", "b", "c"} {
		f.link(t, id)
	}
	if len(f.likes(t)) != 0 || !f.listed(t) {
		t.Fatal("before: no likes and the playlist is listed")
	}
	if err := f.s.SetAsLikes(f.ctx, f.user, f.listID, true); err != nil {
		t.Fatal(err)
	}
	if got := f.likes(t); !slices.Equal(got, []string{"t-a:source", "t-b:source", "t-c:source"}) {
		t.Fatalf("likes %v", got)
	}
	if f.listed(t) {
		t.Fatal("playlist must be hidden from the list")
	}
}

func TestSyncFeedsNewLikesButNotRemovedOnes(t *testing.T) {
	f := newLikeFixture(t)
	f.exec(t, `UPDATE playlists SET as_likes = true WHERE id = $1`, f.listID)
	f.sync(t, 0, "a")
	f.link(t, "a") // download finished → like
	if got := f.likes(t); !slices.Equal(got, []string{"t-a:source"}) {
		t.Fatalf("after download: %v", got)
	}
	if err := f.s.SetLike(f.ctx, f.user, "t-a", false); err != nil {
		t.Fatal(err)
	}
	f.sync(t, 0, "b", "a") // b new, a still at the source
	f.link(t, "b")
	if got := f.likes(t); !slices.Equal(got, []string{"t-b:source"}) {
		t.Fatalf("a was removed by hand and must stay removed: %v", got)
	}
	if err := f.s.SetLike(f.ctx, f.user, "t-a", true); err != nil {
		t.Fatal(err)
	}
	f.sync(t, 0, "b", "a")
	if got := f.likes(t); !slices.Contains(got, "t-a:user") {
		t.Fatalf("liked again by hand: %v", got)
	}
}

func TestLimitNeverRemovesLikes(t *testing.T) {
	f := newLikeFixture(t)
	f.exec(t, `UPDATE playlists SET as_likes = true WHERE id = $1`, f.listID)
	f.sync(t, 2, "b", "a")
	f.link(t, "a")
	f.link(t, "b")
	f.sync(t, 2, "d", "c", "b", "a") // two new likes push a and b out of the newest 2
	if got := f.likes(t); len(got) != 2 {
		t.Fatalf("a and b must stay: %v", got)
	}
}

func TestRemovedAtSourceRemovesOnlySourceLikes(t *testing.T) {
	f := newLikeFixture(t)
	f.exec(t, `UPDATE playlists SET as_likes = true WHERE id = $1`, f.listID)
	f.sync(t, 0, "a", "b")
	f.link(t, "a")
	f.link(t, "b")
	f.exec(t, `UPDATE likes SET origin = 'user' WHERE track_id = 't-b'`) // b also liked by hand
	f.sync(t, 0, "c")                                                  // a and b unliked in Spotify
	if got := f.likes(t); !slices.Equal(got, []string{"t-b:user"}) {
		t.Fatalf("only the hand-liked song stays: %v", got)
	}
}

func TestStopAsLikesKeepsLikesAndShowsPlaylist(t *testing.T) {
	f := newLikeFixture(t)
	f.sync(t, 0, "a")
	f.link(t, "a")
	if err := f.s.SetAsLikes(f.ctx, f.user, f.listID, true); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetAsLikes(f.ctx, f.user, f.listID, false); err != nil {
		t.Fatal(err)
	}
	f.sync(t, 0, "c") // removed at the source after stopping: the like stays
	if got := f.likes(t); !slices.Equal(got, []string{"t-a:user"}) {
		t.Fatalf("likes %v", got)
	}
	if !f.listed(t) {
		t.Fatal("playlist must be listed again")
	}
}

func TestEmptySourceListRemovesNothing(t *testing.T) {
	f := newLikeFixture(t)
	f.exec(t, `UPDATE playlists SET as_likes = true WHERE id = $1`, f.listID)
	f.sync(t, 0, "a")
	f.link(t, "a")
	f.sync(t, 0) // a source error that returns no songs
	if got := f.likes(t); !slices.Equal(got, []string{"t-a:source"}) {
		t.Fatalf("likes %v", got)
	}
}
