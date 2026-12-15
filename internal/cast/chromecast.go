package cast

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vishen/go-chromecast/application"
	ccast "github.com/vishen/go-chromecast/cast"

	"github.com/niclas3332/wavehouse/internal/library"
)

// defaultMediaReceiver is the app id of Google's Default Media Receiver,
// which plays a URL.
const defaultMediaReceiver = "CC1AD845"

// chromecastOutput plays on a Chromecast: it loads a signed URL of the song
// (the Chromecast fetches it from the server) and polls the status every
// second.
type chromecastOutput struct {
	sp      Speaker
	baseURL string
	secret  []byte
	log     *slog.Logger
	events  chan OutputEvent
	quit    chan struct{}
	done    chan struct{}

	mu      sync.Mutex
	app     *application.Application
	playing bool // wanted
	loaded  bool // a song was loaded
	active  bool // the loaded song was seen playing (an old FINISHED is no end)
	volume  float64
	hasVol  bool
	closed  bool
}

// NewChromecastOutput connects to a Chromecast. baseURL is how the
// Chromecast reaches this server (http://<LAN IP>:<port>).
func NewChromecastOutput(sp Speaker, baseURL string, secret []byte, log *slog.Logger) (Output, error) {
	app := application.NewApplication(application.WithCacheDisabled(true), application.WithConnectionRetries(1))
	if err := app.Start(sp.Host, int(sp.Port)); err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", sp.Name, err)
	}
	o := &chromecastOutput{sp: sp, baseURL: strings.TrimRight(baseURL, "/"), secret: secret, log: log, app: app,
		events: make(chan OutputEvent, 64), quit: make(chan struct{}), done: make(chan struct{})}
	if _, _, v := app.Status(); v != nil {
		o.volume, o.hasVol = float64(v.Level), true
	}
	go o.poll()
	return o, nil
}

func (o *chromecastOutput) emit(e OutputEvent) {
	select {
	case o.events <- e:
	default:
	}
}

// mapStatus turns a status of the Chromecast into output events: another app
// took it, the song ended or failed, or where the song is.
func mapStatus(app *ccast.Application, media *ccast.Media, ourApp string) []OutputEvent {
	if app != nil && !app.IsIdleScreen && app.AppId != ourApp {
		return []OutputEvent{{Kind: "takeover"}}
	}
	if media == nil {
		return nil
	}
	switch media.PlayerState {
	case "IDLE":
		switch media.IdleReason {
		case "FINISHED":
			return []OutputEvent{{Kind: "ended"}}
		case "ERROR":
			return []OutputEvent{{Kind: "error", Err: errors.New("the Chromecast could not play the song")}}
		}
	case "PLAYING", "PAUSED":
		return []OutputEvent{{Kind: "position", PositionMs: int(media.CurrentTime * 1000)}}
	}
	return nil
}

func (o *chromecastOutput) poll() {
	defer close(o.done)
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-o.quit:
			return
		case <-t.C:
		}
		o.mu.Lock()
		if err := o.app.Update(); err != nil {
			o.mu.Unlock()
			o.emit(OutputEvent{Kind: "error", Err: err})
			continue
		}
		app, media, vol := o.app.Status()
		if vol != nil && (!o.hasVol || float64(vol.Level) != o.volume) {
			o.volume, o.hasVol = float64(vol.Level), true
			o.emit(OutputEvent{Kind: "volume", Volume: o.volume})
		}
		if media != nil && (media.PlayerState == "PLAYING" || media.PlayerState == "PAUSED") {
			o.active = true
			// the wanted state wins (a pause right after the load comes too early)
			if media.PlayerState == "PLAYING" && !o.playing {
				_ = o.app.Pause()
			} else if media.PlayerState == "PAUSED" && o.playing {
				_ = o.app.Unpause()
			}
		}
		for _, e := range mapStatus(app, media, defaultMediaReceiver) {
			if e.Kind == "ended" || e.Kind == "error" {
				if !o.loaded || !o.active {
					continue // the end of the song before the load
				}
				o.loaded, o.active = false, false
			}
			o.emit(e)
		}
		o.mu.Unlock()
	}
}

// ContentType is the MIME type of a stored file.
func ContentType(file string) string {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".mp3":
		return "audio/mpeg"
	case ".opus", ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	}
	return "audio/mp4"
}

func (o *chromecastOutput) Load(_ context.Context, t library.Track, file string, fromMs int) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	url := o.baseURL + "/api/v1/cast/stream/" + SignStream(o.secret, t.ID, time.Now().Add(StreamValid))
	o.playing, o.loaded, o.active = false, true, false
	return o.app.Load(url, fromMs/1000, ContentType(file), false, true, true)
}

func (o *chromecastOutput) Pause(context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.playing = false
	if o.active {
		return o.app.Pause()
	}
	return nil
}

func (o *chromecastOutput) Resume(context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.playing = true
	if o.active {
		return o.app.Unpause()
	}
	return nil
}

func (o *chromecastOutput) Seek(_ context.Context, ms int) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.app.SeekToTime(float32(ms) / 1000)
}

func (o *chromecastOutput) SetVolume(_ context.Context, v float64) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.volume, o.hasVol = v, true
	return o.app.SetVolume(float32(min(max(v, 0), 1)))
}

func (o *chromecastOutput) Volume(context.Context) (float64, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.volume, o.hasVol
}

func (o *chromecastOutput) Events() <-chan OutputEvent { return o.events }

func (o *chromecastOutput) Close() {
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return
	}
	o.closed = true
	o.mu.Unlock()
	close(o.quit)
	<-o.done
	o.mu.Lock()
	defer o.mu.Unlock()
	_ = o.app.Close(true)
}
