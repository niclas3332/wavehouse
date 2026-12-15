package cast

import (
	"context"
	"log/slog"
	"time"

	ccdns "github.com/vishen/go-chromecast/dns"

	"github.com/niclas3332/wavehouse/internal/airplay/discovery"
)

// How often the network is searched for Chromecasts, and how long one search
// listens for answers. AirPlay receivers are watched all the time.
const (
	chromecastEvery  = 30 * time.Second
	chromecastListen = 5 * time.Second
	airplayEvery     = 10 * time.Second
)

// Discover finds speakers in the network and keeps the registry up to date
// until ctx ends.
func Discover(ctx context.Context, r *Registry, log *slog.Logger) {
	ap := discovery.New(airplayEvery, 2*time.Second)
	ap.Start()
	defer ap.Stop()
	tick := time.NewTicker(chromecastEvery)
	defer tick.Stop()
	findChromecasts(ctx, r, log)
	for {
		select {
		case <-ctx.Done():
			return
		case snap := <-ap.Updates():
			var list []Speaker
			for _, d := range snap {
				if s, ok := airplaySpeaker(d); ok {
					list = append(list, s)
				}
			}
			r.SetAirPlay(list)
		case <-tick.C:
			findChromecasts(ctx, r, log)
			r.Prune()
		}
	}
}

func findChromecasts(ctx context.Context, r *Registry, log *slog.Logger) {
	lctx, cancel := context.WithTimeout(ctx, chromecastListen)
	defer cancel()
	entries, err := ccdns.DiscoverCastDNSEntries(lctx, nil)
	if err != nil {
		log.Warn("searching Chromecasts failed", "err", err)
		return
	}
	for e := range entries {
		if e.UUID == "" || e.AddrV4 == nil || e.Port <= 0 || e.Port > 65535 {
			continue
		}
		name := e.DeviceName
		if name == "" {
			name = e.Name
		}
		r.Upsert(Speaker{ID: chromecastID(e.UUID), Kind: "chromecast", Name: name, Model: e.Device,
			Host: e.AddrV4.String(), Port: uint16(e.Port)})
	}
}
