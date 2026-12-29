package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// "Skip intro" button inside Stremio's player. The times come from open
// community databases: TheIntroDB for series (IMDb ids) and AniSkip for
// anime (MyAnimeList ids; Kitsu ids are converted through Kitsu's API).
// Stremio has its own button for some accounts: when it has data for the
// episode, hook.js leaves the screen to it.

// skipSegment is sent to hook.js. End 0 = until the end of the video.
type skipSegment struct {
	Type  string  `json:"type"`  // intro, recap or credits
	Start float64 `json:"start"` // ms
	End   float64 `json:"end"`   // ms

	length float64 // duration of the video the times were taken from (0 = unknown)
}

// Times taken from a cut whose length differs more than this are not used.
const skipMaxDrift = 20_000 // ms

type skipEntry struct {
	segs []skipSegment
	ok   bool // false: lookup failed, try again sooner
	at   time.Time
}

type SkipClient struct {
	http                       *http.Client
	introDB, aniSkip, kitsuAPI string // API roots (overridden in tests)
	notify                     chan<- struct{}

	mu       sync.Mutex
	cache    map[string]skipEntry
	inflight map[string]bool
}

func NewSkipClient(notify chan<- struct{}) *SkipClient {
	return &SkipClient{
		http:     &http.Client{Timeout: 8 * time.Second},
		introDB:  "https://api.theintrodb.org/v2",
		aniSkip:  "https://api.aniskip.com/v2",
		kitsuAPI: "https://kitsu.io/api/edge",
		notify:   notify,
		cache:    map[string]skipEntry{},
		inflight: map[string]bool{},
	}
}

// skipRef identifies an episode for the lookup.
type skipRef struct {
	source          string // "tt", "mal" or "kitsu"
	id              string
	season, episode int
}

// skipRefFor returns the episode being watched, if any database covers it.
func skipRefFor(s *PlayerState) (skipRef, bool) {
	if s.Route != "player" || s.Type == "movie" || s.Episode <= 0 {
		return skipRef{}, false
	}
	if imdbIDRe.MatchString(s.ID) {
		return skipRef{"tt", s.ID, s.Season, s.Episode}, s.Season > 0
	}
	p := strings.SplitN(s.ID, ":", 3)
	if _, link := animeURL(s.ID); link != "" && (p[0] == "mal" || p[0] == "kitsu") {
		return skipRef{p[0], p[1], 0, s.Episode}, true
	}
	return skipRef{}, false
}

// Get returns the known segments and starts a background lookup if needed.
func (c *SkipClient) Get(ref skipRef, durationMS float64) []skipSegment {
	key := fmt.Sprintf("%s/%s/%d/%d", ref.source, ref.id, ref.season, ref.episode)
	c.mu.Lock()
	defer c.mu.Unlock()
	e, found := c.cache[key]
	ttl := 6 * time.Hour
	if !e.ok {
		ttl = 5 * time.Minute
	}
	if (!found || time.Since(e.at) >= ttl) && !c.inflight[key] {
		c.inflight[key] = true
		go func() {
			segs, err := c.fetch(ref)
			if err != nil {
				debugf("pular abertura: %v", err)
			}
			c.mu.Lock()
			c.cache[key] = skipEntry{segs: segs, ok: err == nil, at: time.Now()}
			delete(c.inflight, key)
			c.mu.Unlock()
			if len(segs) > 0 && c.notify != nil {
				select {
				case c.notify <- struct{}{}:
				default:
				}
			}
		}()
	}
	return pickSegments(e.segs, durationMS)
}

// pickSegments keeps one segment per type — the one taken from the video
// closest in length to this one — and drops impossible ones.
func pickSegments(all []skipSegment, dur float64) []skipSegment {
	best := map[string]skipSegment{}
	drift := func(s skipSegment) float64 {
		if s.length <= 0 || dur <= 0 {
			return 0
		}
		return math.Abs(s.length - dur)
	}
	for _, s := range all {
		switch {
		case s.Start < 0 || s.End != 0 && s.End <= s.Start:
			continue
		case s.Type != "credits" && (s.End == 0 || s.End-s.Start > 10*60_000):
			continue
		case dur > 0 && s.Start >= dur:
			continue
		case drift(s) > skipMaxDrift:
			continue
		}
		if b, ok := best[s.Type]; !ok || drift(s) < drift(b) {
			best[s.Type] = s
		}
	}
	var out []skipSegment
	for _, t := range []string{"recap", "intro", "credits"} {
		if s, ok := best[t]; ok {
			out = append(out, s)
		}
	}
	return out
}

func (c *SkipClient) fetch(ref skipRef) ([]skipSegment, error) {
	if ref.source == "tt" {
		return c.fetchIntroDB(ref)
	}
	mal := ref.id
	if ref.source == "kitsu" {
		var err error
		if mal, err = c.malFromKitsu(ref.id); err != nil || mal == "" {
			return nil, err
		}
	}
	return c.fetchAniSkip(mal, ref.episode)
}

func (c *SkipClient) fetchIntroDB(ref skipRef) ([]skipSegment, error) {
	type span struct {
		Start *float64 `json:"start_ms"`
		End   *float64 `json:"end_ms"`
	}
	var r struct{ Intro, Recap, Credits []span }
	q := url.Values{"imdb_id": {ref.id}, "season": {strconv.Itoa(ref.season)}, "episode": {strconv.Itoa(ref.episode)}}
	if found, err := c.get(c.introDB+"/media?"+q.Encode(), &r); err != nil || !found {
		return nil, err
	}
	var out []skipSegment
	add := func(typ string, spans []span) {
		for _, s := range spans {
			seg := skipSegment{Type: typ}
			if s.Start != nil {
				seg.Start = *s.Start
			} else if typ == "credits" {
				continue // unknown start: could cut the episode short
			}
			if s.End != nil {
				seg.End = *s.End
			}
			out = append(out, seg)
		}
	}
	add("intro", r.Intro)
	add("recap", r.Recap)
	add("credits", r.Credits)
	return out, nil
}

func (c *SkipClient) malFromKitsu(id string) (string, error) {
	var r struct {
		Data []struct {
			Attributes struct {
				ExternalID string `json:"externalId"`
			} `json:"attributes"`
		} `json:"data"`
	}
	q := url.Values{"filter[externalSite]": {"myanimelist/anime"}}
	found, err := c.get(c.kitsuAPI+"/anime/"+id+"/mappings?"+q.Encode(), &r)
	if err != nil || !found || len(r.Data) == 0 {
		return "", err
	}
	mal := r.Data[0].Attributes.ExternalID
	if _, err := strconv.ParseUint(mal, 10, 32); err != nil {
		return "", nil
	}
	return mal, nil
}

func (c *SkipClient) fetchAniSkip(mal string, episode int) ([]skipSegment, error) {
	var r struct {
		Results []struct {
			Interval struct {
				Start float64 `json:"startTime"` // s
				End   float64 `json:"endTime"`
			} `json:"interval"`
			Type   string  `json:"skipType"`
			Length float64 `json:"episodeLength"`
		} `json:"results"`
	}
	// episodeLength=0 returns every known version; pickSegments chooses.
	q := url.Values{"types[]": {"op", "ed", "mixed-op", "mixed-ed", "recap"}, "episodeLength": {"0"}}
	found, err := c.get(fmt.Sprintf("%s/skip-times/%s/%d?%s", c.aniSkip, mal, episode, q.Encode()), &r)
	if err != nil || !found {
		return nil, err
	}
	// "mixed-*" (the opening/ending plays over the story) is left out:
	// skipping it would skip part of the episode.
	types := map[string]string{"op": "intro", "ed": "credits", "recap": "recap"}
	var out []skipSegment
	for _, x := range r.Results {
		if t := types[x.Type]; t != "" {
			out = append(out, skipSegment{Type: t, Start: x.Interval.Start * 1000, End: x.Interval.End * 1000, length: x.Length * 1000})
		}
	}
	return out, nil
}

// get decodes a JSON answer; found=false on 404 (episode not in the database).
func (c *SkipClient) get(u string, out any) (found bool, err error) {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", appName+"/"+version)
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("%s: HTTP %d", req.URL.Host, resp.StatusCode)
	}
	return true, json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

// skipCall is the JS that hands the segments of a video to hook.js
// (null = no button).
func skipCall(videoID string, segs []skipSegment, lang string) string {
	arg := "null"
	if len(segs) > 0 {
		b, err := json.Marshal(map[string]any{
			"video": videoID,
			"segs":  segs,
			"labels": map[string]string{
				"intro":   msgIn(lang, mSkipIntro),
				"recap":   msgIn(lang, mSkipRecap),
				"credits": msgIn(lang, mSkipCredits),
			},
		})
		if err == nil {
			arg = string(b)
		}
	}
	return "window.__srpc && window.__srpc.setSkip && window.__srpc.setSkip(" + arg + ");\n"
}
