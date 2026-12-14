package jobs

import (
	"context"
	"strings"

	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/matcher"
	"github.com/niclas3332/wavehouse/internal/media"
	"github.com/niclas3332/wavehouse/internal/ytdlp"
)

// targetOf is the song a source item asks for.
func targetOf(it *library.ExternalItem) matcher.Target {
	t := matcher.Target{Title: it.Title, DurationMs: it.DurationMs}
	for _, a := range strings.Split(it.Artist, ", ") {
		if a = strings.TrimSpace(a); a != "" {
			t.Artists = append(t.Artists, a)
		}
	}
	return t
}

// pausedServices returns the services that wait now (rate limit, refused downloads).
func (s *Service) pausedServices(ctx context.Context) (map[string]bool, error) {
	pauses, err := s.Lib.Pauses(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, p := range pauses {
		out[p.Service] = true
	}
	return out, nil
}

// without drops the candidates of the given services (order stays).
func without(list []matcher.Candidate, services map[string]bool) []matcher.Candidate {
	if len(services) == 0 {
		return list
	}
	out := make([]matcher.Candidate, 0, len(list))
	for _, c := range list {
		if !services[media.Ref(c.Ref).Service()] {
			out = append(out, c)
		}
	}
	return out
}

// switchService looks for the song of a source item at a service that is not
// paused, when the service of ref is paused: first among the stored
// candidates, then with a new search at the other services the admin turned
// on. A passing song is queued for download in place of ref. One search runs
// at a time, so a paused queue does not start many searches at once.
func (s *Service) switchService(ctx context.Context, itemID int64, ref media.Ref, userID string) (bool, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	it, err := s.Lib.Item(ctx, itemID)
	if err != nil {
		return false, err
	}
	if it.Status != "downloading" && it.Status != "pending" || it.MediaRef != "" && it.MediaRef != ref.String() {
		return false, nil // done, cancelled or switched meanwhile
	}
	st, err := s.Lib.GetSettings(ctx)
	if err != nil {
		return false, err
	}
	ms := st.Matcher()
	paused, err := s.pausedServices(ctx)
	if err != nil {
		return false, err
	}
	paused[ref.Service()] = true
	target := targetOf(it)
	stored := without(it.Candidates, paused)
	matcher.Sort(stored)
	pick := matcher.Pick(stored, ms)
	all := it.Candidates
	if pick == nil && s.Catalog != nil {
		var results []ytdlp.Info
		query := matcher.Query(target)
		for _, svc := range []string{media.SoundCloud, media.Bandcamp} {
			if !st.Matches(svc) || paused[svc] {
				continue
			}
			list, err := s.Catalog.MatchCandidates(ctx, svc, query, 6)
			if err != nil {
				s.Log.Warn("search other service", "service", svc, "err", err)
			}
			results = append(results, list...)
		}
		seen := map[string]bool{}
		merged := []matcher.Candidate{}
		for _, c := range append(matcher.Rank(target, results, ms), it.Candidates...) {
			if !seen[c.Ref] {
				seen[c.Ref] = true
				merged = append(merged, c)
			}
		}
		matcher.Sort(merged)
		all = merged
		pick = matcher.Pick(without(merged, paused), ms)
	}
	if pick == nil {
		return false, nil
	}
	choice := *pick
	keep := all
	if len(keep) > 5 {
		keep = keep[:5]
	}
	found := false
	for _, c := range keep {
		found = found || c.Ref == choice.Ref
	}
	if !found {
		keep = append(keep, choice)
	}
	if err := s.Lib.SetItemMatch(ctx, it.ID, keep, media.Ref(choice.Ref)); err != nil {
		return false, err
	}
	s.Log.Info("service paused: song taken from another service", "item", it.ID, "from", ref, "to", choice.Ref)
	s.publish("downloads", "")
	return true, s.insert(ctx, DownloadArgs{ItemID: it.ID, Ref: choice.Ref, UserID: userID})
}
