package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// TMDBClient localizes titles and episode names (e.g. pt-BR) by IMDb id.
// Used only when config.tmdb.api_key is set.
// Lookups run in the background (never blocking the main loop); notify
// triggers a refresh when a result arrives.
type TMDBClient struct {
	key, lang string
	http      *http.Client
	mu        sync.Mutex
	cache     map[string]tmdbEntry
	inflight  map[string]bool
	notify    chan<- struct{}
	warned    bool // an invalid key was already reported
}

type tmdbEntry struct {
	value string
	tvID  int
	at    time.Time
}

func NewTMDB(cfg TMDB) *TMDBClient {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil
	}
	return &TMDBClient{
		key: strings.TrimSpace(cfg.APIKey), lang: cfg.Language,
		http:     &http.Client{Timeout: 6 * time.Second},
		cache:    map[string]tmdbEntry{},
		inflight: map[string]bool{},
	}
}

func (t *TMDBClient) get(path string, q url.Values, out any) error {
	if q == nil {
		q = url.Values{}
	}
	q.Set("language", t.lang)
	req, _ := http.NewRequest("GET", "https://api.themoviedb.org/3"+path+"?"+q.Encode(), nil)
	// v4 "read access tokens" are JWTs; v3 keys are 32 hex chars.
	if strings.Count(t.key, ".") == 2 {
		req.Header.Set("Authorization", "Bearer "+t.key)
	} else {
		q.Set("api_key", t.key)
		req.URL.RawQuery = q.Encode()
	}
	resp, err := t.http.Do(req)
	if err != nil {
		// url.Error embeds the request URL, which holds the v3 api_key.
		return errors.New(redact(err.Error()))
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		t.mu.Lock()
		first := !t.warned
		t.warned = true
		t.mu.Unlock()
		if first {
			logf("TMDB recusou a chave (HTTP %d): confira tmdb.api_key — títulos ficam no idioma do addon", resp.StatusCode)
		}
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("TMDB HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

// cached returns what is cached for key (possibly empty) and starts one
// background fetch when it is missing or stale.
func (t *TMDBClient) cached(key string, fetch func() (tmdbEntry, error)) tmdbEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.cache[key]
	ttl := 12 * time.Hour
	if ok && e.value == "" {
		ttl = 10 * time.Minute
	}
	if (!ok || time.Since(e.at) >= ttl) && !t.inflight[key] {
		t.inflight[key] = true
		go func() {
			ne, err := fetch()
			if err != nil {
				debugf("TMDB: %s", redact(err.Error()))
			}
			ne.at = time.Now()
			t.mu.Lock()
			t.cache[key] = ne
			delete(t.inflight, key)
			notify := t.notify
			t.mu.Unlock()
			if ne.value != "" && notify != nil {
				select {
				case notify <- struct{}{}:
				default:
				}
			}
		}()
	}
	return e
}

// title returns the localized movie/series title and, for series, the TMDB
// tv id needed to look up episode names.
func (t *TMDBClient) title(imdbID string) tmdbEntry {
	return t.cached("find/"+imdbID, func() (tmdbEntry, error) {
		var r struct {
			Movies []struct {
				Title string `json:"title"`
			} `json:"movie_results"`
			TV []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"tv_results"`
		}
		err := t.get("/find/"+url.PathEscape(imdbID), url.Values{"external_source": {"imdb_id"}}, &r)
		switch {
		case err != nil:
			return tmdbEntry{}, err
		case len(r.TV) > 0:
			return tmdbEntry{value: r.TV[0].Name, tvID: r.TV[0].ID}, nil
		case len(r.Movies) > 0:
			return tmdbEntry{value: r.Movies[0].Title}, nil
		}
		return tmdbEntry{}, nil
	})
}

func (t *TMDBClient) episode(tvID, season, episode int) string {
	key := fmt.Sprintf("ep/%d/%d/%d", tvID, season, episode)
	return t.cached(key, func() (tmdbEntry, error) {
		var r struct {
			Name string `json:"name"`
		}
		err := t.get(fmt.Sprintf("/tv/%d/season/%d/episode/%d", tvID, season, episode), nil, &r)
		return tmdbEntry{value: r.Name}, err
	}).value
}

// localize overwrites name / episode name with TMDB's localized values.
func (t *TMDBClient) localize(s *PlayerState) {
	if t == nil || !strings.HasPrefix(s.ID, "tt") {
		return
	}
	e := t.title(s.ID)
	if v := cleanText(e.value); v != "" {
		s.Name = v
	}
	if s.Type == "series" && e.tvID > 0 && s.Season > 0 && s.Episode > 0 {
		if name := cleanText(t.episode(e.tvID, s.Season, s.Episode)); name != "" && !genericEpisodeName(name) {
			s.EpisodeName = name
		}
	}
}

// TMDB returns "Episódio 5" when a translation is missing; keep the
// original name in that case.
func genericEpisodeName(n string) bool {
	l := strings.ToLower(n)
	for _, p := range []string{"episódio ", "episodio ", "episode "} {
		if strings.HasPrefix(l, p) && strings.Trim(l[len(p):], "0123456789 ") == "" {
			return true
		}
	}
	return false
}
