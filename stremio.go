package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed collect.js
var collectJS string

// PlayerState is what collect.js returns.
type PlayerState struct {
	Route       string  `json:"route"`
	Type        string  `json:"type"`
	ID          string  `json:"id"`
	VideoID     string  `json:"videoId"`
	Core        bool    `json:"core"`
	OpenedAt    int64   `json:"openedAt"` // Unix ms when Stremio's page loaded
	Error       string  `json:"error"`
	Time        float64 `json:"time"`     // ms
	Duration    float64 `json:"duration"` // ms
	Paused      *bool   `json:"paused"`
	Title       string  `json:"title"`
	Name        string  `json:"name"`
	Poster      string  `json:"poster"`
	Year        string  `json:"year"`
	EpisodeName string  `json:"episodeName"`
	Thumbnail   string  `json:"thumbnail"`
	Season      int     `json:"season"`
	SeasonEps   int     `json:"seasonEpisodes"`
	Background  string  `json:"background"`
	Hook        bool    `json:"hook"`
	Runtime     string  `json:"runtime"` // catalog runtime, e.g. "121 min"
	HookError   string  `json:"hookError"`

	DurationEstimated bool `json:"-"` // Duration came from Runtime
	Episode           int  `json:"episode"`
}

// ---------------------------------------------------------------------------
// Cinemeta fallback (only used when the core didn't give us metadata).
// ---------------------------------------------------------------------------

type cinemetaVideo struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Title     string      `json:"title"`
	Season    json.Number `json:"season"`
	Episode   json.Number `json:"episode"`
	Thumbnail string      `json:"thumbnail"`
}

type cinemetaMeta struct {
	Name        string          `json:"name"`
	Poster      string          `json:"poster"`
	Year        json.RawMessage `json:"year"`
	ReleaseInfo string          `json:"releaseInfo"`
	Runtime     string          `json:"runtime"`
	Videos      []cinemetaVideo `json:"videos"`
}

type cacheEntry struct {
	meta *cinemetaMeta
	at   time.Time
}

// Cinemeta looks metadata up in the background: Get never blocks the main
// loop (a slow lookup used to freeze events, the tray and Stop for up to
// 8 s). When a lookup finishes, a signal on notify triggers a refresh.
type Cinemeta struct {
	http     *http.Client
	mu       sync.Mutex
	cache    map[string]cacheEntry
	inflight map[string]bool
	notify   chan<- struct{}
	base     string // API root (overridden in tests)
}

func NewCinemeta() *Cinemeta {
	return &Cinemeta{
		http:     &http.Client{Timeout: 8 * time.Second},
		cache:    map[string]cacheEntry{},
		inflight: map[string]bool{},
		base:     "https://v3-cinemeta.strem.io",
	}
}

// Get returns the cached metadata (possibly nil) and, when it is missing or
// stale, starts one background fetch for it.
func (c *Cinemeta) Get(typ, id string) *cinemetaMeta {
	if (typ != "movie" && typ != "series") || !strings.HasPrefix(id, "tt") {
		return nil
	}
	key := typ + "/" + id
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.cache[key]
	// Failed lookups are retried after 5 min, successful ones kept 6 h.
	ttl := 6 * time.Hour
	if ok && e.meta == nil {
		ttl = 5 * time.Minute
	}
	if (!ok || time.Since(e.at) >= ttl) && !c.inflight[key] {
		c.inflight[key] = true
		go func() {
			m := c.fetch(typ, id)
			c.mu.Lock()
			c.cache[key] = cacheEntry{meta: m, at: time.Now()}
			delete(c.inflight, key)
			notify := c.notify
			c.mu.Unlock()
			if m != nil && notify != nil {
				select {
				case notify <- struct{}{}:
				default:
				}
			}
		}()
	}
	return e.meta
}

func (c *Cinemeta) fetch(typ, id string) *cinemetaMeta {
	u := fmt.Sprintf("%s/meta/%s/%s.json", c.base, typ, url.PathEscape(id))
	resp, err := c.http.Get(u)
	if err != nil {
		debugf("cinemeta: %v", err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		debugf("cinemeta: HTTP %d para %s/%s", resp.StatusCode, typ, id)
		return nil
	}
	var body struct {
		Meta *cinemetaMeta `json:"meta"`
	}
	// Long series (1000+ episodes) are ~2 MB; cap well above that.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&body); err != nil {
		debugf("cinemeta decode: %v", err)
		return nil
	}
	return body.Meta
}

func (m *cinemetaMeta) year() string {
	if m.ReleaseInfo != "" {
		return m.ReleaseInfo
	}
	var s string
	if json.Unmarshal(m.Year, &s) == nil {
		return s
	}
	var n int
	if json.Unmarshal(m.Year, &n) == nil && n > 0 {
		return strconv.Itoa(n)
	}
	return ""
}

// enrich fills metadata gaps in s using Cinemeta.
func (c *Cinemeta) enrich(s *PlayerState) {
	needMeta := s.Name == "" || s.Poster == "" || s.Duration <= 0 && s.Runtime == ""
	needEp := s.Type == "series" && (s.EpisodeName == "" || s.Season == 0 || s.SeasonEps == 0)
	if !needMeta && !needEp {
		return
	}
	defer fillFromVideoID(s)
	m := c.Get(s.Type, s.ID)
	if m == nil {
		if s.Name == "" {
			s.Name = s.Title
		}
		return
	}
	if s.Name == "" {
		s.Name = m.Name
	}
	if s.Poster == "" {
		s.Poster = m.Poster
	}
	if s.Year == "" {
		s.Year = m.year()
	}
	if s.Runtime == "" {
		s.Runtime = m.Runtime
	}
	if s.Type == "series" {
		for _, v := range m.Videos {
			if v.ID != s.VideoID {
				continue
			}
			if s.EpisodeName == "" {
				s.EpisodeName = firstNonEmpty(v.Name, v.Title)
			}
			if s.Thumbnail == "" {
				s.Thumbnail = v.Thumbnail
			}
			if s.Season == 0 {
				n, _ := v.Season.Int64()
				s.Season = int(n)
			}
			if s.Episode == 0 {
				n, _ := v.Episode.Int64()
				s.Episode = int(n)
			}
			break
		}
		if s.SeasonEps == 0 && s.Season > 0 {
			for _, v := range m.Videos {
				se, _ := v.Season.Int64()
				ep, _ := v.Episode.Int64()
				if int(se) == s.Season && ep > 0 {
					s.SeasonEps++
				}
			}
		}
	}
}

// fillFromVideoID parses season/episode from video ids when nothing better
// is known: IMDb "tt0903747:1:2" (season 1, ep. 2) and anime catalogs
// "kitsu:7442:5" / "mal:...:5" / "anilist:...:5" (ep. 5, no season).
func fillFromVideoID(s *PlayerState) {
	if s.Season != 0 || s.Episode != 0 {
		return
	}
	p := strings.Split(s.VideoID, ":")
	switch {
	case len(p) == 3 && strings.HasPrefix(p[0], "tt"):
		se, err1 := strconv.Atoi(p[1])
		ep, err2 := strconv.Atoi(p[2])
		if err1 == nil && err2 == nil {
			s.Season, s.Episode = se, ep
		}
	case len(p) == 3 && animeSites[p[0]] != "":
		if ep, err := strconv.Atoi(p[2]); err == nil {
			s.Episode = ep
		}
	}
}

// animeSites maps Stremio anime id prefixes to the site's display name.
var animeSites = map[string]string{"kitsu": "Kitsu", "mal": "MyAnimeList", "anilist": "AniList", "anidb": "AniDB"}

func animeURL(id string) (site, url string) {
	p := strings.SplitN(id, ":", 3)
	if len(p) < 2 || len(p[1]) > 10 || strings.Trim(p[1], "0123456789") != "" || p[1] == "" {
		return "", "" // anime ids are numeric; anything else could steer the link
	}
	switch p[0] {
	case "kitsu":
		return "Kitsu", "https://kitsu.app/anime/" + p[1]
	case "mal":
		return "MyAnimeList", "https://myanimelist.net/anime/" + p[1]
	case "anilist":
		return "AniList", "https://anilist.co/anime/" + p[1]
	case "anidb":
		return "AniDB", "https://anidb.net/anime/" + p[1]
	}
	return "", ""
}

var runtimeRe = regexp.MustCompile(`(?i)^\s*(?:(\d{1,2})\s*h(?:ours?|rs?)?)?\s*(?:(\d{1,3})\s*m(?:in(?:utes?|s)?)?)?\s*$`)

// parseRuntime turns catalog runtimes ("121 min", "2h 1min", "1h", "45m",
// or a bare number of minutes) into milliseconds; 0 when unknown.
func parseRuntime(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 && n < 1000 {
		return float64(n) * 60000
	}
	m := runtimeRe.FindStringSubmatch(s)
	if m == nil || m[1] == "" && m[2] == "" {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mins, _ := strconv.Atoi(m[2])
	total := h*60 + mins
	if total <= 0 || total > 24*60 {
		return 0
	}
	return float64(total) * 60000
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
