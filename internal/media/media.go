// Package media identifies the audio of a song at a music service with a
// media ref "<service>:<id>":
//
//	youtube:dQw4w9WgXcQ                        video id
//	soundcloud:1200564529                      track id
//	bandcamp:artist.bandcamp.com/track/name    host and path of the track page
//
// yt-dlp downloads all of them; URL turns a ref into the address it needs.
package media

import (
	"net/url"
	"regexp"
	"strings"
)

// Services.
const (
	YouTube    = "youtube"
	SoundCloud = "soundcloud"
	Bandcamp   = "bandcamp"
)

// Services lists all services in search order.
var Services = []string{YouTube, SoundCloud, Bandcamp}

// Ref is a media ref.
type Ref string

// NewRef builds a ref.
func NewRef(service, id string) Ref { return Ref(service + ":" + id) }

// Service returns the service part ("" when invalid).
func (r Ref) Service() string {
	s, _, _ := strings.Cut(string(r), ":")
	return s
}

// ID returns the id part.
func (r Ref) ID() string {
	_, id, _ := strings.Cut(string(r), ":")
	return id
}

func (r Ref) String() string { return string(r) }

var (
	youtubeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	numberRe    = regexp.MustCompile(`^[0-9]{1,20}$`)
	bandcampRe  = regexp.MustCompile(`^[a-z0-9-]+\.bandcamp\.com/track/[A-Za-z0-9_-]+$`)
)

// Valid reports whether the ref has a known service and a well-formed id.
func (r Ref) Valid() bool {
	switch r.Service() {
	case YouTube:
		return youtubeIDRe.MatchString(r.ID())
	case SoundCloud:
		return numberRe.MatchString(r.ID())
	case Bandcamp:
		return bandcampRe.MatchString(r.ID())
	}
	return false
}

// URL is the address yt-dlp loads.
func (r Ref) URL() string {
	switch r.Service() {
	case YouTube:
		return "https://www.youtube.com/watch?v=" + r.ID()
	case SoundCloud:
		return "https://api.soundcloud.com/tracks/" + r.ID()
	case Bandcamp:
		return "https://" + r.ID()
	}
	return ""
}

// PageURL is the address to open in a browser.
func (r Ref) PageURL() string {
	if r.Service() == YouTube {
		return "https://music.youtube.com/watch?v=" + r.ID()
	}
	return r.URL()
}

// ParseRef accepts a ref ("soundcloud:123"), a bare YouTube id or a song URL
// of a service with a stable id in the URL (YouTube, Bandcamp track pages).
// SoundCloud page URLs (soundcloud.com/user/track) carry no id: they return
// ok=false and need a yt-dlp lookup (see IsSoundCloudURL).
func ParseRef(s string) (Ref, bool) {
	s = strings.TrimSpace(s)
	if r := Ref(s); r.Valid() {
		return r, true
	}
	if youtubeIDRe.MatchString(s) {
		return NewRef(YouTube, s), true
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	switch {
	case host == "youtu.be":
		if id := strings.Trim(u.Path, "/"); youtubeIDRe.MatchString(id) {
			return NewRef(YouTube, id), true
		}
	case host == "youtube.com" || strings.HasSuffix(host, ".youtube.com"):
		if id := u.Query().Get("v"); youtubeIDRe.MatchString(id) {
			return NewRef(YouTube, id), true
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) == 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live") && youtubeIDRe.MatchString(parts[1]) {
			return NewRef(YouTube, parts[1]), true
		}
	case strings.HasSuffix(host, ".bandcamp.com"):
		if r := NewRef(Bandcamp, host+strings.TrimRight(u.Path, "/")); r.Valid() {
			return r, true
		}
	case host == "api.soundcloud.com":
		if id, ok := strings.CutPrefix(strings.Trim(u.Path, "/"), "tracks/"); ok && numberRe.MatchString(id) {
			return NewRef(SoundCloud, id), true
		}
	}
	return "", false
}

// IsSoundCloudURL reports whether s is a soundcloud.com page (track, set, user).
func IsSoundCloudURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	return host == "soundcloud.com" || host == "m.soundcloud.com" || host == "on.soundcloud.com"
}
