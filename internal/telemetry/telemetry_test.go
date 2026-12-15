package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func stubSender(url string, p Payload, err error) *Sender {
	s := New(nil, "1.0.0", slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.url = url
	s.collect = func(context.Context) (Payload, error) { return p, err }
	return s
}

func TestSendPostsThePayload(t *testing.T) {
	var got []Payload
	var reqs []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p Payload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Errorf("decode body: %v", err)
		}
		got = append(got, p)
		reqs = append(reqs, r)
	}))
	defer srv.Close()
	want := Payload{App: "wavehouse", ID: "abc", Version: "1.0.0", Arch: "amd64", HasTracks: true, Downloads7d: true}
	if err := stubSender(srv.URL, want, nil).Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v, want one %+v", got, want)
	}
	r := reqs[0]
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
		t.Errorf("request %s %q", r.Method, r.Header.Get("Content-Type"))
	}
	if ua := r.Header.Get("User-Agent"); ua != "wavehouse/1.0.0" {
		t.Errorf("user agent %q", ua)
	}
}

func TestSendReportsFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	if err := stubSender(srv.URL, Payload{App: "wavehouse"}, nil).Send(context.Background()); err == nil {
		t.Error("want an error for status 500")
	}
	called := false
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv2.Close()
	if err := stubSender(srv2.URL, Payload{}, errors.New("db down")).Send(context.Background()); err == nil || called {
		t.Errorf("collect error: err %v, sent %v", err, called)
	}
}
