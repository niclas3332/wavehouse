package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/secret"
)

func testAuth(t *testing.T) *Service {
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
	return New(pool, secret.New("x"), false, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func bearer(token string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", token)
	return r
}

func TestCreateAndResolveKey(t *testing.T) {
	s := testAuth(t)
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "niclas", "password1", true)
	if err != nil {
		t.Fatal(err)
	}
	k, token, err := s.CreateKey(ctx, u.ID, "  Home Assistant  ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, "wh_") || k.Name != "Home Assistant" || k.LastUsedAt != nil {
		t.Fatalf("key %+v token %q", k, token)
	}
	got, err := s.Resolve(bearer("Bearer " + token))
	if err != nil || got == nil {
		t.Fatalf("resolve: %v %v", got, err)
	}
	if got.ID != u.ID || !got.ViaKey || got.IsAdmin {
		t.Fatalf("user via key: %+v", got)
	}
	keys, err := s.Keys(ctx, u.ID)
	if err != nil || len(keys) != 1 || keys[0].ID != k.ID || keys[0].LastUsedAt == nil {
		t.Fatalf("keys: %+v %v", keys, err)
	}
	if _, _, err := s.CreateKey(ctx, u.ID, "   "); !errors.Is(err, ErrKeyName) {
		t.Fatalf("empty name: %v", err)
	}
	if _, _, err := s.CreateKey(ctx, u.ID, strings.Repeat("ä", 61)); !errors.Is(err, ErrKeyName) {
		t.Fatalf("long name: %v", err)
	}
}

func TestDeletedKeyNoLongerWorks(t *testing.T) {
	s := testAuth(t)
	ctx := context.Background()
	a, _ := s.CreateUser(ctx, "niclas", "password1", false)
	b, _ := s.CreateUser(ctx, "anna", "password1", false)
	k, token, err := s.CreateKey(ctx, a.ID, "HA")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteKey(ctx, b.ID, k.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("other user's key: %v", err)
	}
	if err := s.DeleteKey(ctx, a.ID, k.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Resolve(bearer("Bearer " + token)); got != nil || err != nil {
		t.Fatalf("deleted key resolves: %v %v", got, err)
	}
}

func TestKeyLimit(t *testing.T) {
	s := testAuth(t)
	ctx := context.Background()
	u, _ := s.CreateUser(ctx, "niclas", "password1", false)
	for i := range MaxKeys {
		if _, _, err := s.CreateKey(ctx, u.ID, "k"); err != nil {
			t.Fatalf("key %d: %v", i, err)
		}
	}
	if _, _, err := s.CreateKey(ctx, u.ID, "k"); !errors.Is(err, ErrTooManyKeys) {
		t.Fatalf("21st key: %v", err)
	}
}

func TestUnknownOrMalformedBearer(t *testing.T) {
	s := testAuth(t)
	ctx := context.Background()
	if _, err := s.CreateUser(ctx, "niclas", "password1", true); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"Bearer nope", "Bearer ", "Bearer wh_nope", "Basic x"} {
		if got, err := s.Resolve(bearer(h)); got != nil || err != nil {
			t.Errorf("%q: %v %v", h, got, err)
		}
	}
	// the session cookie works as before and keeps admin rights
	login := httptest.NewRequest("POST", "/", nil)
	w := httptest.NewRecorder()
	if _, err := s.Login(w, login, "niclas", "password1"); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	for _, c := range w.Result().Cookies() {
		r.AddCookie(c)
	}
	got, err := s.Resolve(r)
	if err != nil || got == nil || !got.IsAdmin || got.ViaKey {
		t.Fatalf("cookie: %+v %v", got, err)
	}
	// another Authorization header (a proxy with a password) keeps the cookie login
	r.Header.Set("Authorization", "Basic eDp5")
	if got, err := s.Resolve(r); err != nil || got == nil || !got.IsAdmin {
		t.Fatalf("cookie with basic auth: %+v %v", got, err)
	}
}
