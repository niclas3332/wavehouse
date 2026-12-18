package httpapi

import (
	"context"
	"testing"
	"time"
)

func TestLikePublishesEvent(t *testing.T) {
	rg := newKeyRig(t)
	ctx := context.Background()
	if _, err := rg.api.Lib.Pool.Exec(ctx, `INSERT INTO tracks (id, title, source, file_path) VALUES ('a', 'a', 'upload', 'a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := rg.api.Lib.Pool.Exec(ctx, `INSERT INTO users (id, username, password_hash) VALUES ('u2', 'anna', 'x')`); err != nil {
		t.Fatal(err)
	}
	var me struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	rg.do(t, rg.client, "", "GET", "/api/v1/me", nil, &me)
	mine, cancel := rg.api.Events.Subscribe(me.User.ID)
	defer cancel()
	other, cancelOther := rg.api.Events.Subscribe("u2")
	defer cancelOther()

	wait := func(want bool) {
		t.Helper()
		for {
			select {
			case e := <-mine:
				if e.Topic != "likes" {
					continue
				}
				d, ok := e.Data.(map[string]any)
				if !ok || d["trackId"] != "a" || d["liked"] != want {
					t.Fatalf("likes event: %#v", e.Data)
				}
				return
			case <-time.After(2 * time.Second):
				t.Fatalf("no likes event (liked %v)", want)
			}
		}
	}
	if code, c := rg.do(t, rg.client, "", "PUT", "/api/v1/tracks/a/like", nil, nil); code != 204 {
		t.Fatalf("like: %d %s", code, c)
	}
	wait(true)
	if code, c := rg.do(t, rg.client, "", "DELETE", "/api/v1/tracks/a/like", nil, nil); code != 204 {
		t.Fatalf("unlike: %d %s", code, c)
	}
	wait(false)
	for {
		select {
		case e := <-other:
			if e.Topic == "likes" {
				t.Fatalf("another user got the event: %#v", e)
			}
		default:
			return
		}
	}
}
