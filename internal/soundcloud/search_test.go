package soundcloud

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// answers serves a fixed JSON answer per API path and records the queries.
type answers struct {
	byPath  map[string]string
	queries []url.Values
}

func (a *answers) RoundTrip(r *http.Request) (*http.Response, error) {
	a.queries = append(a.queries, r.URL.Query())
	body, ok := a.byPath[r.URL.Path]
	status := http.StatusOK
	if !ok {
		status, body = http.StatusNotFound, "{}"
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestSearchPlaylistsPages(t *testing.T) {
	a := &answers{byPath: map[string]string{"/search/playlists": `{"collection":[
		{"id":11,"title":"Phonk Drive","set_type":"","track_count":42,"permalink_url":"https://soundcloud.com/x/sets/phonk-drive",
		 "user":{"id":5,"permalink":"x","username":"X"}},
		{"id":12,"title":"Night Phonk","set_type":"","track_count":7,"user":{"id":6,"permalink":"y","username":"Y"}}],
		"next_href":"https://api-v2.soundcloud.com/search/playlists?offset=40"}`}}
	c := &Client{HTTP: &http.Client{Transport: a}, clientID: "abc"}
	list, more, err := c.SearchPlaylists(context.Background(), "phonk", 20, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || !more || list[0].Title != "Phonk Drive" || list[0].TrackCount != 42 {
		t.Fatalf("list %+v more %v", list, more)
	}
	q := a.queries[0]
	if q.Get("q") != "phonk" || q.Get("limit") != "20" || q.Get("offset") != "20" {
		t.Fatalf("query %v", q)
	}
	a.byPath["/search/playlists"] = `{"collection":[]}`
	_, more, err = c.SearchPlaylists(context.Background(), "phonk", 20, 40)
	if err != nil || more {
		t.Fatalf("last page: more %v err %v", more, err)
	}
}
