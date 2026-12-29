package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBadges(t *testing.T) {
	// Every default badge is a file of this repository, square and opaque
	// (Discord crops it to a circle).
	for _, u := range []string{defaultPlaying, defaultPaused, defaultDevice, defaultMenu, defaultPrivate} {
		f, err := os.Open(filepath.Join("assets", "card", strings.TrimPrefix(u, cardIcons)))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil || img.Bounds().Dx() != 512 || img.Bounds().Dy() != 512 {
			t.Fatalf("%s: %v", u, err)
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0xffff {
			t.Errorf("%s: transparent corner", u)
		}
		if cleanImageURL(u) == "" {
			t.Errorf("%s: refused by our own check", u)
		}
	}

	now := time.Now()
	movie := func(paused bool) *PlayerState {
		return &PlayerState{Route: "player", Type: "movie", ID: "tt1", VideoID: "tt1", Name: "X", Core: true, Time: 1000, Duration: 9000, Paused: &paused}
	}
	detail := &PlayerState{Route: "detail", Type: "movie", ID: "tt1", Name: "X"}
	badge := func(cfg Config, s *PlayerState) string {
		if s.Route == "detail" {
			return BuildMenu(&cfg, s, NewTracker(), now).Assets.SmallImage
		}
		return BuildPlayer(&cfg, s, NewTracker(), now).Assets.SmallImage
	}
	cfg := defaultConfig()
	private := cfg
	private.Privacy.Enabled = true
	custom := cfg
	custom.Images.Logo = "https://example.com/me.png"
	custom.Images.Paused = "https://example.com/pause.png"
	own := cfg
	own.Images.Playing = "https://example.com/play.png"
	for name, c := range map[string]struct{ got, want string }{
		"playing":         {badge(cfg, movie(false)), defaultPlaying},
		"paused":          {badge(cfg, movie(true)), defaultPaused},
		"title page":      {badge(cfg, detail), defaultMenu},
		"private":         {badge(private, movie(false)), defaultPrivate},
		"private paused":  {badge(private, movie(true)), defaultPaused},
		"custom logo":     {badge(custom, movie(false)), "https://example.com/me.png"},
		"custom logo, p.": {badge(custom, detail), "https://example.com/me.png"},
		"custom pause":    {badge(custom, movie(true)), "https://example.com/pause.png"},
		"custom playing":  {badge(own, movie(false)), "https://example.com/play.png"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %s, want %s", name, c.got, c.want)
		}
	}

	// The old default stored in config.json moves to the new badge.
	old := defaultConfig()
	old.Images.Paused = "https://cdn.jsdelivr.net/gh/jdecked/twemoji@15.1.0/assets/72x72/23f8.png"
	old.normalize()
	if old.Images.Paused != defaultPaused {
		t.Errorf("old emoji kept: %s", old.Images.Paused)
	}
}
