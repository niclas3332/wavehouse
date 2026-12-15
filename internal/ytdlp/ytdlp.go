// Package ytdlp runs the yt-dlp program: search on YouTube Music, read video
// and playlist metadata, download audio, update the binary.
package ytdlp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/niclas3332/wavehouse/internal/media"
)

// Runner runs yt-dlp.
type Runner struct {
	bin    string
	tmpDir string
	mu     sync.RWMutex // write lock while the binary updates itself
}

// New creates a runner. bin is the yt-dlp binary; tmpDir holds temporary
// cookie files.
func New(bin, tmpDir string) *Runner {
	if bin == "" {
		bin = "yt-dlp"
	}
	return &Runner{bin: bin, tmpDir: tmpDir}
}

// Info is the metadata of a video (only the fields used here).
type Info struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Duration    float64  `json:"duration"`
	Channel     string   `json:"channel"`
	Uploader    string   `json:"uploader"`
	Artists     []string `json:"artists"`
	Track       string   `json:"track"`
	Album       string   `json:"album"`
	Thumbnail   string   `json:"thumbnail"`
	ReleaseYear int      `json:"release_year"`
	WebpageURL  string   `json:"webpage_url"`
	Extractor   string   `json:"extractor_key"` // Youtube, Soundcloud, Bandcamp
	Genres      []string `json:"genres"`
	UploaderURL string   `json:"uploader_url"`
	ABR         float64  `json:"abr"`    // audio bitrate in kbit/s (0: unknown)
	ACodec      string   `json:"acodec"` // audio codec
	Thumbnails  []struct {
		URL   string `json:"url"`
		Width int    `json:"width"`
	} `json:"thumbnails"`
}

// Cover returns the thumbnail, or the smallest listed one that is at least
// min px wide (flat SoundCloud results only list thumbnails).
func (i *Info) Cover(min int) string {
	fit, fitW := "", 0 // smallest with width >= min
	big, bigW := "", 0 // largest
	for _, t := range i.Thumbnails {
		if t.URL == "" {
			continue
		}
		if t.Width >= min && (fitW == 0 || t.Width < fitW) {
			fit, fitW = t.URL, t.Width
		}
		if t.Width > bigW {
			big, bigW = t.URL, t.Width
		}
	}
	switch {
	case fit != "":
		return fit
	case i.Thumbnail != "":
		return i.Thumbnail
	}
	return big
}

// Ref returns the media ref of the result ("" when the service is unknown).
// Results without extractor (YouTube Music web API) are YouTube videos.
func (i *Info) Ref() media.Ref {
	switch strings.ToLower(i.Extractor) {
	case "", "youtube":
		return media.NewRef(media.YouTube, i.ID)
	case "soundcloud":
		return media.NewRef(media.SoundCloud, i.ID)
	case "bandcamp":
		if r, ok := media.ParseRef(i.WebpageURL); ok {
			return r
		}
	}
	return ""
}

// PageURL is the address of the result for a browser.
func (i *Info) PageURL() string {
	if r := i.Ref(); r.Service() == media.YouTube {
		return r.PageURL()
	}
	return i.WebpageURL
}

// DurationMs returns the duration in milliseconds.
func (i *Info) DurationMs() int { return int(i.Duration * 1000) }

// ArtistName returns the artists joined, or the channel without " - Topic".
func (i *Info) ArtistName() string {
	if len(i.Artists) > 0 {
		return strings.Join(i.Artists, ", ")
	}
	name := i.Channel
	if name == "" {
		name = i.Uploader
	}
	return strings.TrimSuffix(name, " - Topic")
}

// TrackTitle returns the track name, or the video title.
func (i *Info) TrackTitle() string {
	if i.Track != "" {
		return i.Track
	}
	return i.Title
}

// Entry is an item of a flat playlist.
type Entry struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Duration float64 `json:"duration"`
	Channel  string  `json:"channel"`
	Uploader string  `json:"uploader"`
}

// Playlist is the flat content of a playlist.
type Playlist struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Entries []Entry `json:"entries"`
}

// Error is a failed yt-dlp run with the last lines of its output.
type Error struct {
	Args   []string
	Output string
	Err    error
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Output)
	if i := strings.LastIndex(msg, "ERROR:"); i >= 0 {
		msg = msg[i:]
	}
	if len(msg) > 500 {
		msg = msg[len(msg)-500:]
	}
	if msg == "" {
		msg = e.Err.Error()
	}
	return "yt-dlp: " + msg
}

// rateLimitRe matches the messages of a service that blocks for a while
// (rate limit, HTTP 429, YouTube's bot check).
var rateLimitRe = regexp.MustCompile(`(?i)rate[- ]limit|HTTP Error 429|Too Many Requests|confirm you.re not a bot`)

var forbiddenRe = regexp.MustCompile(`HTTP Error 403`)

// IsForbidden reports whether the service refused a run (HTTP 403). On
// YouTube this mostly means that the cookies or the session are not accepted
// any more: every further download fails the same way.
func IsForbidden(err error) bool {
	var e *Error
	return errors.As(err, &e) && forbiddenRe.MatchString(e.Output)
}

// unavailableRe matches the messages for one song that cannot be loaded
// (age check, private, removed, not in this country, members only, gone).
var unavailableRe = regexp.MustCompile(`(?i)confirm your age|video unavailable|private video|has been removed|not made this video available|members-only|HTTP Error 404`)

// IsUnavailable reports whether a run failed because this one song cannot be
// loaded. Other songs of the service still work, so the service is not paused.
func IsUnavailable(err error) bool {
	var e *Error
	return errors.As(err, &e) && unavailableRe.MatchString(e.Output)
}

// IsRateLimit reports whether a failed run was blocked by a rate limit.
func IsRateLimit(err error) bool {
	var e *Error
	return errors.As(err, &e) && rateLimitRe.MatchString(e.Output)
}

// cookieFile writes cookies to a temporary file (yt-dlp also writes to it,
// so every run gets its own copy). Returns the args and a cleanup.
func (r *Runner) cookieFile(cookies []byte) ([]string, func(), error) {
	if len(cookies) == 0 {
		return nil, func() {}, nil
	}
	if err := os.MkdirAll(r.tmpDir, 0o700); err != nil {
		return nil, nil, err
	}
	f, err := os.CreateTemp(r.tmpDir, "cookies-*.txt")
	if err != nil {
		return nil, nil, err
	}
	_, werr := f.Write(cookies)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(f.Name())
		return nil, nil, err
	}
	return []string{"--cookies", f.Name()}, func() { os.Remove(f.Name()) }, nil
}

// run executes yt-dlp and returns stdout. line, when set, gets every stdout line.
func (r *Runner) run(ctx context.Context, cookies []byte, args []string, line func(string)) ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cargs, cleanup, err := r.cookieFile(cookies)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	all := []string{"--no-update", "--no-warnings", "--ignore-config"}
	if line == nil {
		all = append(all, "--no-progress")
	} else {
		all = append(all, "--newline") // one progress line per update
	}
	all = append(append(all, cargs...), args...)
	cmd := exec.CommandContext(ctx, r.bin, all...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	var stdout bytes.Buffer
	if line == nil {
		cmd.Stdout = &stdout
		err = cmd.Run()
	} else {
		pipe, perr := cmd.StdoutPipe()
		if perr != nil {
			return nil, perr
		}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(pipe)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			t := sc.Text()
			stdout.WriteString(t + "\n")
			line(t)
		}
		_, _ = io.Copy(io.Discard, pipe)
		err = cmd.Wait()
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{Args: args, Output: stderr.String(), Err: err}
	}
	return stdout.Bytes(), nil
}

// Search searches songs on YouTube Music and returns up to n results with
// full metadata. Falls back to a normal YouTube search when YouTube Music
// returns nothing.
func (r *Runner) Search(ctx context.Context, query string, n int, cookies []byte) ([]Info, error) {
	u := "https://music.youtube.com/search?q=" + url.QueryEscape(query) + "#songs"
	list, err := r.searchURL(ctx, u, n, cookies)
	if err == nil && len(list) > 0 {
		return list, nil
	}
	list2, err2 := r.searchURL(ctx, fmt.Sprintf("ytsearch%d:%s", n, query), n, cookies)
	if err2 != nil {
		return nil, errors.Join(err, err2)
	}
	return list2, nil
}

func (r *Runner) searchURL(ctx context.Context, u string, n int, cookies []byte) ([]Info, error) {
	return r.List(ctx, u, n, false, cookies)
}

// List returns up to n entries of a search or list URL (e.g. "scsearch10:…" or
// a SoundCloud user's tracks) with duration. flat skips resolving every entry:
// fast, but only some services (SoundCloud search) deliver full data then.
func (r *Runner) List(ctx context.Context, u string, n int, flat bool, cookies []byte) ([]Info, error) {
	args := []string{"-J", "--skip-download", "--ignore-errors", "--playlist-end", strconv.Itoa(n)}
	if flat {
		args = append(args, "--flat-playlist")
	}
	out, err := r.run(ctx, cookies, append(args, u), nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Entries []*Info `json:"entries"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, fmt.Errorf("yt-dlp: parse search result: %w", err)
	}
	list := make([]Info, 0, len(res.Entries))
	for _, e := range res.Entries {
		if e != nil && e.ID != "" && e.Duration > 0 {
			list = append(list, *e)
		}
	}
	return list, nil
}

// Info returns the metadata of one song (page URL of any service).
func (r *Runner) Info(ctx context.Context, pageURL string, cookies []byte) (*Info, error) {
	out, err := r.run(ctx, cookies, []string{"-J", "--skip-download", "--no-playlist", pageURL}, nil)
	if err != nil {
		return nil, err
	}
	var info Info
	if err := json.Unmarshal(out, &info); err != nil {
		return nil, fmt.Errorf("yt-dlp: parse video: %w", err)
	}
	return &info, nil
}

// Playlist returns the flat entries of a playlist URL.
func (r *Runner) Playlist(ctx context.Context, playlistURL string, cookies []byte) (*Playlist, error) {
	out, err := r.run(ctx, cookies, []string{"-J", "--flat-playlist", "--yes-playlist", playlistURL}, nil)
	if err != nil {
		return nil, err
	}
	var p Playlist
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, fmt.Errorf("yt-dlp: parse playlist: %w", err)
	}
	entries := p.Entries[:0]
	for _, e := range p.Entries {
		if e.ID != "" {
			entries = append(entries, e)
		}
	}
	p.Entries = entries
	return &p, nil
}

var percentRe = regexp.MustCompile(`([0-9.]+)%`)

// Download loads the best audio stream of a song (page URL) into dir and
// returns the file path: yt-dlp's own quality order (on YouTube Opus ~130
// kbit/s before AAC 128, with Premium cookies Opus 256). The file is encoded
// to AAC afterwards anyway (audio.Process), so the best source gives the best
// result. progress gets values 0..100.
func (r *Runner) Download(ctx context.Context, pageURL, dir string, cookies []byte, progress func(float64)) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	var path string
	out, err := r.run(ctx, cookies, []string{"-f", "bestaudio/best", "--no-playlist",
		"--no-part", "--progress-template", "download:wh-progress %(progress._percent_str)s",
		"--print", "after_move:wh-file %(filepath)s", "-o", filepath.Join(dir, "%(id)s.%(ext)s"), pageURL},
		func(l string) {
			switch {
			case strings.HasPrefix(l, "wh-progress"):
				if m := percentRe.FindStringSubmatch(l); m != nil && progress != nil {
					if v, err := strconv.ParseFloat(m[1], 64); err == nil {
						progress(v)
					}
				}
			case strings.HasPrefix(l, "wh-file "):
				path = strings.TrimSpace(strings.TrimPrefix(l, "wh-file "))
			}
		})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", fmt.Errorf("yt-dlp: no file reported: %s", strings.TrimSpace(string(out)))
	}
	return path, nil
}

// Subtitles returns the subtitles the uploader added to a video (WebVTT; no
// automatic captions). "" when there are none.
func (r *Runner) Subtitles(ctx context.Context, pageURL string, cookies []byte) (string, error) {
	if err := os.MkdirAll(r.tmpDir, 0o700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(r.tmpDir, "subs-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if _, err := r.run(ctx, cookies, []string{"--skip-download", "--write-subs", "--sub-langs", "all,-live_chat",
		"--sub-format", "vtt", "--no-playlist", "-o", filepath.Join(dir, "subs.%(ext)s"), pageURL}, nil); err != nil {
		return "", err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.vtt"))
	if err != nil || len(files) == 0 {
		return "", err
	}
	sort.Strings(files)
	data, err := os.ReadFile(files[0])
	return string(data), err
}

// Version returns the version of yt-dlp.
func (r *Runner) Version(ctx context.Context) (string, error) {
	out, err := r.run(ctx, nil, []string{"--version"}, nil)
	return strings.TrimSpace(string(out)), err
}

// Update runs "yt-dlp -U" (only works for the standalone binary).
func (r *Runner) Update(ctx context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out, err := exec.CommandContext(ctx, r.bin, "-U").CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// IsPlaylistURL reports whether s is a YouTube / YouTube Music playlist URL.
func IsPlaylistURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	return strings.HasSuffix(host, "youtube.com") && u.Query().Get("list") != ""
}

// PlaylistID returns the list= id of a playlist URL.
func PlaylistID(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return u.Query().Get("list")
}
