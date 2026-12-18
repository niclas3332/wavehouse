package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/auth"
	"github.com/niclas3332/wavehouse/internal/config"
	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/secret"
)

// keyRig is the whole API on a test server with an admin "niclas" logged in.
type keyRig struct {
	srv    *httptest.Server
	client *http.Client // with the session cookie of niclas
	api    *API
}

func newKeyRig(t *testing.T) *keyRig {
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
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	box := secret.New("x")
	au := auth.New(pool, box, false, log)
	if _, err := au.CreateUser(ctx, "niclas", "password1", true); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	a := &API{Router: &Router{Mux: mux, Auth: au, Log: log}, Cfg: &config.Config{}, Auth: au,
		Lib:    &library.Service{Pool: pool, DataDir: t.TempDir(), MediaDir: t.TempDir(), Box: box},
		Events: events.New(), Log: log}
	a.Register()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	rig := &keyRig{srv: srv, client: &http.Client{Jar: jar}, api: a}
	if code, _ := rig.do(t, rig.client, "", "POST", "/api/v1/auth/login",
		map[string]string{"username": "niclas", "password": "password1"}, nil); code != 200 {
		t.Fatalf("login: %d", code)
	}
	return rig
}

// do sends a request (key: Bearer token, "" = none) and decodes the answer
// into out; it returns the status and the error code.
func (rg *keyRig) do(t *testing.T, c *http.Client, key, method, path string, body, out any) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		rd = bytes.NewReader(data)
	}
	r, _ := http.NewRequest(method, rg.srv.URL+path, rd)
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		var e Error
		_ = json.Unmarshal(data, &e)
		return resp.StatusCode, e.Code
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: %v (%s)", method, path, err, data)
		}
	}
	return resp.StatusCode, ""
}

type newKey struct {
	auth.Key
	Token string `json:"token"`
}

func TestKeyRoutes(t *testing.T) {
	rg := newKeyRig(t)
	var k newKey
	if code, c := rg.do(t, rg.client, "", "POST", "/api/v1/me/keys", map[string]string{"name": "HA"}, &k); code != 201 {
		t.Fatalf("create: %d %s", code, c)
	}
	if k.ID == "" || k.Name != "HA" || len(k.Token) < 10 {
		t.Fatalf("new key: %+v", k)
	}
	var list []auth.Key
	rg.do(t, rg.client, "", "GET", "/api/v1/me/keys", nil, &list)
	if len(list) != 1 || list[0].ID != k.ID {
		t.Fatalf("list: %+v", list)
	}
	if code, c := rg.do(t, rg.client, "", "POST", "/api/v1/me/keys", map[string]string{"name": " "}, nil); code != 400 || c != "MALFORMED" {
		t.Fatalf("empty name: %d %s", code, c)
	}
	if code, _ := rg.do(t, rg.client, "", "DELETE", "/api/v1/me/keys/"+k.ID, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code, c := rg.do(t, rg.client, "", "DELETE", "/api/v1/me/keys/"+k.ID, nil, nil); code != 404 || c != "NOT_FOUND" {
		t.Fatalf("delete again: %d %s", code, c)
	}
	rg.do(t, rg.client, "", "GET", "/api/v1/me/keys", nil, &list)
	if len(list) != 0 {
		t.Fatalf("list after delete: %+v", list)
	}
	if code, _ := rg.do(t, http.DefaultClient, k.Token, "GET", "/api/v1/me", nil, nil); code != 401 {
		t.Fatalf("deleted key: %d", code)
	}
}

func TestKeyCannotManageKeysOrPassword(t *testing.T) {
	rg := newKeyRig(t)
	var k newKey
	rg.do(t, rg.client, "", "POST", "/api/v1/me/keys", map[string]string{"name": "HA"}, &k)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/v1/me/keys", nil},
		{"POST", "/api/v1/me/keys", map[string]string{"name": "x"}},
		{"DELETE", "/api/v1/me/keys/" + k.ID, nil},
		{"PUT", "/api/v1/me/password", map[string]string{"current": "password1", "new": "password2"}},
	} {
		if code, ec := rg.do(t, http.DefaultClient, k.Token, c.method, c.path, c.body, nil); code != 403 || ec != "KEY_NOT_ALLOWED" {
			t.Errorf("%s %s: %d %s", c.method, c.path, code, ec)
		}
	}
}

func TestKeyIsNeverAdmin(t *testing.T) {
	rg := newKeyRig(t)
	var k newKey
	rg.do(t, rg.client, "", "POST", "/api/v1/me/keys", map[string]string{"name": "HA"}, &k)
	if code, ec := rg.do(t, http.DefaultClient, k.Token, "GET", "/api/v1/admin/users", nil, nil); code != 403 || ec != "NOT_ADMIN" {
		t.Fatalf("admin route: %d %s", code, ec)
	}
	var me struct {
		User struct {
			Username string `json:"username"`
			IsAdmin  bool   `json:"isAdmin"`
		} `json:"user"`
	}
	if code, _ := rg.do(t, http.DefaultClient, k.Token, "GET", "/api/v1/me", nil, &me); code != 200 {
		t.Fatalf("me: %d", code)
	}
	if me.User.Username != "niclas" || me.User.IsAdmin {
		t.Fatalf("me via key: %+v", me)
	}
	// the session is still admin
	if code, _ := rg.do(t, rg.client, "", "GET", "/api/v1/admin/users", nil, nil); code != 200 {
		t.Fatalf("admin with session: %d", code)
	}
}

func TestDeletedKeyEndsItsEventStream(t *testing.T) {
	old := keyStreamCheck
	keyStreamCheck = 50 * time.Millisecond
	t.Cleanup(func() { keyStreamCheck = old })
	rg := newKeyRig(t)
	var k newKey
	rg.do(t, rg.client, "", "POST", "/api/v1/me/keys", map[string]string{"name": "HA"}, &k)
	r, _ := http.NewRequest("GET", rg.srv.URL+"/api/v1/events", nil)
	r.Header.Set("Authorization", "Bearer "+k.Token)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("events: %d", resp.StatusCode)
	}
	ended := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		close(ended)
	}()
	select {
	case <-ended:
		t.Fatal("stream ended while the key is valid")
	case <-time.After(300 * time.Millisecond):
	}
	rg.do(t, rg.client, "", "DELETE", "/api/v1/me/keys/"+k.ID, nil, nil)
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("the stream of a deleted key stays open")
	}
}
