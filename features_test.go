//go:build !windows

package main

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func playing(id, vid string) *PlayerState {
	f := false
	return &PlayerState{
		Route: "player", Type: "series", ID: id, VideoID: vid, Core: true,
		Time: 120000, Duration: 2820000, Paused: &f,
		Name: "Breaking Bad", Poster: "https://images.metahub.space/poster/medium/tt0903747/img",
		Year: "2008–2013", EpisodeName: "Bit by a Dead Bee", Season: 2, Episode: 3, SeasonEps: 13,
		Thumbnail: "https://episodes.metahub.space/tt0903747/2/3/w780.jpg",
	}
}

func TestPresenceFeatures(t *testing.T) {
	now := time.Now()
	base := defaultConfig()

	// Default: party, clickable fields, IMDb + Stremio buttons.
	a := BuildPlayer(&base, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now)
	if a.Party == nil || a.Party.Size != [2]int{3, 13} {
		t.Fatalf("party: %+v", a.Party)
	}
	if a.DetailsURL != "https://www.imdb.com/title/tt0903747/" || !strings.Contains(a.StateURL, "web.stremio.com") || a.Assets.LargeURL == "" {
		t.Fatalf("urls: %q %q %q", a.DetailsURL, a.StateURL, a.Assets.LargeURL)
	}
	if len(a.Buttons) != 2 || a.Name != "" {
		t.Fatalf("buttons/name: %+v %q", a.Buttons, a.Name)
	}

	// Time display modes.
	for mode, want := range map[string][2]bool{"elapsed_total": {true, true}, "elapsed": {true, false}, "remaining": {false, true}} {
		c := base
		c.TimeDisplay = mode
		ts := BuildPlayer(&c, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now).Timestamps
		if (ts.Start != 0) != want[0] || (ts.End != 0) != want[1] {
			t.Errorf("%s: %+v", mode, ts)
		}
	}
	c := base
	c.TimeDisplay = "none"
	if BuildPlayer(&c, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now).Timestamps != nil {
		t.Error("none should hide timestamps")
	}

	// Custom activity name and episode artwork.
	c = base
	c.ActivityName = "{name}"
	c.LargeImage = "episode"
	a = BuildPlayer(&c, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now)
	if a.Name != "Breaking Bad" || !strings.Contains(a.Assets.LargeImage, "episodes.metahub") {
		t.Fatalf("name/large image: %q %q", a.Name, a.Assets.LargeImage)
	}

	// Privacy mode: nothing identifying.
	c = base
	c.Privacy.Enabled = true
	a = BuildPlayer(&c, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now)
	b, _ := json.Marshal(a)
	if strings.Contains(string(b), "Breaking") || strings.Contains(string(b), "imdb") || a.Details != "Assistindo algo no Stremio" {
		t.Fatalf("privacy leaked: %s", b)
	}

	// Privacy mode paused: the clock stays "time in Stremio" (Discord would
	// otherwise count from the pause) and shows no position.
	tr := NewTracker()
	tr.stremioOpened(now.Add(-30*time.Minute).UnixMilli(), now)
	ps := playing("tt0903747", "tt0903747:2:3")
	paused := true
	ps.Paused = &paused
	a = BuildPlayer(&c, ps, tr, now)
	if a.Timestamps == nil || a.Timestamps.Start != now.Add(-30*time.Minute).UnixMilli() || a.Timestamps.End != 0 {
		t.Fatalf("privacy paused clock: %+v", a.Timestamps)
	}
	if a.Assets.SmallText != "Pausado" {
		t.Fatalf("privacy paused text: %q", a.Assets.SmallText)
	}

	// Blacklist by id (privacy) and by title (hide).
	c = base
	c.Privacy.Blacklist = []string{"tt0903747"}
	if a := BuildPlayer(&c, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now); a == nil || a.Details != textsFor(&c).Privacy {
		t.Fatalf("blacklist privacy: %+v", a)
	}
	c.Privacy.Blacklist = []string{"breaking"}
	c.Privacy.BlacklistMode = "hide"
	if a := BuildPlayer(&c, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now); a != nil {
		t.Fatalf("blacklist hide: %+v", a)
	}
	// Hidden type.
	c = base
	c.Privacy.HideTypes = []string{"series"}
	if a := BuildPlayer(&c, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now); a.Details != textsFor(&c).Privacy {
		t.Fatalf("hide type: %+v", a)
	}

	// Anime (Kitsu): episode-only state, Kitsu button, no IMDb.
	s := playing("kitsu:7442", "kitsu:7442:5")
	s.Season, s.Episode, s.SeasonEps, s.EpisodeName = 0, 0, 0, "Fumble"
	fillFromVideoID(s)
	a = BuildPlayer(&base, s, NewTracker(), now)
	if a.State != "Ep. 5 · Fumble" || len(a.Buttons) != 2 || a.Buttons[0].Label != "Ver no Kitsu" || a.Buttons[0].URL != "https://kitsu.app/anime/7442" {
		t.Fatalf("anime: %q %+v", a.State, a.Buttons)
	}

	// Paused for longer than clear_paused_after_min -> cleared.
	c = base
	c.ClearPausedAfterMin = 10
	tr = NewTracker()
	p := playing("tt0903747", "tt0903747:2:3")
	yes := true
	p.Paused = &yes
	if BuildPlayer(&c, p, tr, now) == nil {
		t.Fatal("cleared too early")
	}
	if BuildPlayer(&c, p, tr, now.Add(11*time.Minute)) != nil {
		t.Fatal("not cleared after 10 min paused")
	}

	// Menu idle timeout.
	c = base
	c.ClearMenuAfterMin = 5
	tr = NewTracker()
	if BuildMenu(&c, &PlayerState{Route: "board"}, tr, now) == nil || BuildMenu(&c, &PlayerState{Route: "board"}, tr, now.Add(6*time.Minute)) != nil {
		t.Fatal("menu idle timeout")
	}
}

func TestDiscordDropsRefusedName(t *testing.T) {
	logger.SetOutput(io.Discard)
	fd := startFakeDiscord(t)
	fd.rejectName = true
	d := NewDiscord(defaultClientID, false)
	defer d.Close()
	a := &Activity{Type: 3, Name: "Breaking Bad", Details: "Breaking Bad"}
	if err := d.Set(a); err != nil {
		t.Fatal(err)
	}
	got := fd.next(t)
	if _, has := got["name"]; has || got["details"] != "Breaking Bad" {
		t.Fatalf("got %v", got)
	}
	if !d.noName {
		t.Fatal("noName not set")
	}
}

func TestBlacklistMatching(t *testing.T) {
	p := Privacy{Blacklist: []string{"tt1234567", "kitsu:99", "Office"}}
	cases := []struct {
		id, name string
		want     bool
	}{
		{"tt1234567", "", true},
		{"tt12345678", "", false},
		{"kitsu:99", "", true},
		{"tt1", "The Office", true},
		{"tt1", "Officer Down", true}, // substring by design
		{"tt2", "Lost", false},
	}
	for _, c := range cases {
		if got := p.blacklisted(c.id, c.name); got != c.want {
			t.Errorf("%s/%s = %v", c.id, c.name, got)
		}
	}
}

func TestGenericEpisodeName(t *testing.T) {
	for n, want := range map[string]bool{"Episódio 5": true, "Episode 12": true, "Episódio Final": false, "Pilot": false} {
		if genericEpisodeName(n) != want {
			t.Errorf("%q", n)
		}
	}
}

// Entering pause re-anchors the clock to the exact position immediately
// (a start kept within the 8 s tolerance would run ahead of the video).
func TestPauseReanchorsImmediately(t *testing.T) {
	cfg := defaultConfig()
	cfg.PausedTimer = "clock"
	tr := NewTracker()
	t0 := time.Now()
	s := playing("tt0903747", "tt0903747:2:3")
	s.Time = 120000
	BuildPlayer(&cfg, s, tr, t0) // playing, start = t0-120s
	yes := true
	p := playing("tt0903747", "tt0903747:2:3")
	p.Time, p.Paused = 120000, &yes // stopped at 2:00, detected 4 s later
	t1 := t0.Add(4 * time.Second)
	a := BuildPlayer(&cfg, p, tr, t1)
	if got := t1.UnixMilli() - a.Timestamps.Start; got != 120000 {
		t.Fatalf("paused clock shows %dms, want 120000", got)
	}
}
