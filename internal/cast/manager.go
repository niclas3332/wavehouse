package cast

import (
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/library"
)

// Manager runs the speakers of the server: it finds them, connects to one
// when a user picks it and runs one renderer per user.
type Manager struct {
	Registry *Registry
	lib      *library.Service
	events   *events.Broker
	log      *slog.Logger
	ffmpeg   string
	baseURL  string
	identity string
	secret   []byte

	// NewOutput connects to a speaker (replaced in tests).
	NewOutput func(ctx context.Context, sp Speaker) (Output, error)

	mu        sync.Mutex
	renderers map[string]*Renderer // user id → renderer
}

// ErrOff: the server does not play on speakers (CAST_DEVICES=false).
var ErrOff = errors.New("speakers are turned off on this server")

// NewManager creates the manager. baseURL is how Chromecasts reach the
// server ("" = http://<LAN IP>:<port>); appSecret keys the stream URLs.
func NewManager(lib *library.Service, broker *events.Broker, log *slog.Logger, ffmpeg, baseURL, httpAddr, appSecret string) *Manager {
	if baseURL == "" {
		baseURL = defaultBaseURL(httpAddr)
	}
	secret, err := hkdf.Key(sha256.New, []byte(appSecret), nil, "wavehouse cast-stream", 32)
	if err != nil {
		panic(err)
	}
	id := sha256.Sum256([]byte("wavehouse airplay id " + appSecret))
	id[0] = id[0]&0xfe | 0x02 // a locally administered, unicast MAC address
	m := &Manager{Registry: NewRegistry(time.Now), lib: lib, events: broker, log: log, ffmpeg: ffmpeg,
		baseURL: baseURL, secret: secret, renderers: map[string]*Renderer{},
		identity: fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", id[0], id[1], id[2], id[3], id[4], id[5])}
	m.NewOutput = m.connect
	m.Registry.OnChange = func() { go broker.DevicesChanged("") }
	return m
}

// Start searches the network for speakers until ctx ends.
func (m *Manager) Start(ctx context.Context) {
	m.log.Info("searching speakers in the network", "streamBase", m.baseURL)
	go Discover(ctx, m.Registry, m.log)
}

// StreamSecret keys the stream URLs of Chromecasts.
func (m *Manager) StreamSecret() []byte { return m.secret }

// BaseURL is how Chromecasts reach the server.
func (m *Manager) BaseURL() string { return m.baseURL }

func (m *Manager) connect(ctx context.Context, sp Speaker) (Output, error) {
	switch sp.Kind {
	case "airplay":
		creds, err := m.lib.CastCredentials(ctx, sp.ID)
		if err != nil {
			return nil, err
		}
		save := func(c string) {
			if err := m.lib.SaveCastCredentials(context.Background(), sp.ID, sp.Name, c); err != nil {
				m.log.Warn("storing the pairing failed", "speaker", sp.Name, "err", err)
			}
		}
		forget := func() {
			if creds != "" {
				_ = m.lib.DeleteCastCredentials(context.Background(), sp.ID)
			}
		}
		return NewAirPlayOutput(sp, m.ffmpeg, m.identity, creds, save, forget, m.log)
	case "chromecast":
		return NewChromecastOutput(sp, m.baseURL, m.secret, m.log)
	}
	return nil, fmt.Errorf("unknown speaker kind %q", sp.Kind)
}

// Transfer moves the user's sound to the speaker: it claims the speaker,
// connects to it, makes it the active device and starts the renderer. It
// returns the player (nil when the user has none yet).
func (m *Manager) Transfer(ctx context.Context, userID, userName, speakerID string) (*library.PlayerState, error) {
	sp, ok := m.Registry.Get(speakerID)
	if !ok {
		return nil, ErrUnknown
	}
	if err := m.Registry.Claim(speakerID, userID, userName); err != nil {
		return nil, err
	}
	old, _ := m.lib.Player(ctx, userID)
	m.StopUser(userID)
	if err := m.Registry.Claim(speakerID, userID, userName); err != nil { // the old renderer may have freed it
		m.freeStopped(ctx, userID, old)
		return nil, err
	}
	out, err := m.NewOutput(ctx, sp)
	if err != nil {
		m.Registry.Release(speakerID, userID)
		m.freeStopped(ctx, userID, old)
		return nil, err
	}
	p, err := m.lib.TransferPlayer(ctx, userID, speakerID)
	if err != nil || p == nil {
		out.Close()
		m.Registry.Release(speakerID, userID)
		m.freeStopped(ctx, userID, old)
		return nil, err
	}
	m.start(userID, speakerID, out)
	return p, nil
}

// freeStopped pauses the player and frees its speaker when the transfer to
// another speaker failed after the old speaker was stopped: no device plays
// the sound now, so none must show it as playing.
func (m *Manager) freeStopped(ctx context.Context, userID string, old *library.PlayerState) {
	if old == nil || !library.IsCastDevice(old.ActiveDevice) {
		return
	}
	np, err := m.lib.ReleaseDevice(ctx, userID, old.ActiveDevice)
	if err != nil || np == nil {
		return
	}
	v := np.View()
	v["by"], v["seek"] = "", false
	m.events.Publish(events.Event{Topic: "player", Data: v, UserID: userID})
}

// Wake starts a renderer when the user's active device is a speaker that has
// none (it was paused for a long time); the player plays again.
func (m *Manager) Wake(ctx context.Context, userID, userName string) error {
	p, err := m.lib.Player(ctx, userID)
	if err != nil || p == nil || !library.IsCastDevice(p.ActiveDevice) || m.running(userID) {
		return err
	}
	sp, ok := m.Registry.Get(p.ActiveDevice)
	if !ok {
		return ErrUnknown
	}
	if err := m.Registry.Claim(sp.ID, userID, userName); err != nil {
		return err
	}
	out, err := m.NewOutput(ctx, sp)
	if err != nil {
		m.Registry.Release(sp.ID, userID)
		return err
	}
	m.start(userID, sp.ID, out)
	return nil
}

func (m *Manager) running(userID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.renderers[userID]
	if r == nil {
		return false
	}
	select {
	case <-r.Done():
		return false
	default:
		return true
	}
}

func (m *Manager) start(userID, speakerID string, out Output) {
	r := StartRenderer(Deps{Lib: m.lib, Events: m.events, Registry: m.Registry, Log: m.log,
		MediaPath: func(t library.Track) string { return m.lib.FilePath(&t) }}, userID, speakerID, out)
	m.mu.Lock()
	m.renderers[userID] = r
	m.mu.Unlock()
	go func() {
		<-r.Done()
		m.mu.Lock()
		if m.renderers[userID] == r {
			delete(m.renderers, userID)
		}
		m.mu.Unlock()
	}()
}

// StopUser ends the user's renderer (the sound went to a browser tab).
func (m *Manager) StopUser(userID string) {
	m.mu.Lock()
	r := m.renderers[userID]
	m.mu.Unlock()
	if r != nil {
		r.Stop()
		<-r.Done()
	}
}

// SubmitPin passes the code shown on the speaker to the user's renderer;
// false when no renderer of the user waits for one.
func (m *Manager) SubmitPin(userID, speakerID, pin string) bool {
	m.mu.Lock()
	r := m.renderers[userID]
	m.mu.Unlock()
	return r != nil && r.speaker == speakerID && r.SubmitPin(pin)
}

// SpeakerVolumes returns the group the user plays on and the volume of each
// of its speakers ("" when the user plays on no group).
func (m *Manager) SpeakerVolumes(userID string) (string, map[string]float64) {
	r := m.groupRenderer(userID)
	if r == nil {
		return "", nil
	}
	return r.speaker, r.SpeakerVolumes()
}

// SetSpeakerVolume sets the volume (0…1) of one speaker of the group the
// user plays on; false when the speaker is in no group of the user.
func (m *Manager) SetSpeakerVolume(userID, speakerID string, v float64) bool {
	r := m.groupRenderer(userID)
	if r == nil || !slices.Contains(strings.Split(r.speaker, ","), speakerID) {
		return false
	}
	r.SetSpeakerVolume(speakerID, v)
	return true
}

// groupRenderer is the user's running renderer when it plays on a group.
func (m *Manager) groupRenderer(userID string) *Renderer {
	m.mu.Lock()
	r := m.renderers[userID]
	m.mu.Unlock()
	if r == nil || !strings.Contains(r.speaker, ",") {
		return nil
	}
	select {
	case <-r.Done():
		return nil
	default:
		return r
	}
}

// Close ends all renderers (server stop).
func (m *Manager) Close() {
	m.mu.Lock()
	users := make([]string, 0, len(m.renderers))
	for u := range m.renderers {
		users = append(users, u)
	}
	m.mu.Unlock()
	for _, u := range users {
		m.StopUser(u)
	}
}

// defaultBaseURL is http://<LAN IP>:<port>: the first private IPv4 address
// outside Docker's own networks (172.16.0.0/12), else any private one.
func defaultBaseURL(httpAddr string) string {
	_, port, err := net.SplitHostPort(httpAddr)
	if err != nil || port == "" {
		port = "8080"
	}
	return "http://" + net.JoinHostPort(LanIP(), port)
}

// LanIP returns the server's address in the home network ("127.0.0.1" when
// none is found).
func LanIP() string {
	addrs, _ := net.InterfaceAddrs()
	docker := netip.MustParsePrefix("172.16.0.0/12")
	fallback := ""
	for _, a := range addrs {
		pfx, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		ip := pfx.Addr()
		if !ip.Is4() || !ip.IsPrivate() {
			continue
		}
		if !docker.Contains(ip) {
			return ip.String()
		}
		if fallback == "" {
			fallback = ip.String()
		}
	}
	if fallback == "" {
		return "127.0.0.1"
	}
	return fallback
}
