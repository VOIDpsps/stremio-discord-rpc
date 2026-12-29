//go:build !windows

package main

import (
	"strings"
	"testing"
	"time"
)

func TestPausedPositionAsText(t *testing.T) {
	cfg, tr, now, p := defaultConfig(), NewTracker(), time.Now(), true
	state := func(typ string, at time.Time) *Activity {
		s := playing("tt0903747", "tt0903747:2:3")
		s.Type, s.Year, s.Time, s.Paused = typ, "2026", 2660000, &p
		return BuildPlayer(&cfg, s, tr, at)
	}
	a := state("movie", now)
	if a.State != "Pausado em 44:20 de 47:00 · 2026" {
		t.Fatalf("movie: %q", a.State)
	}
	// Nothing changes while paused, so nothing is re-sent and nothing jumps.
	b := state("movie", now.Add(10*time.Minute))
	if b.State != a.State || *b.Timestamps != *a.Timestamps || a.Timestamps.Start != now.UnixMilli() || a.Timestamps.End != 0 {
		t.Fatalf("clock moved: %+v %+v", a.Timestamps, b.Timestamps)
	}
	tr = NewTracker()
	if got := state("series", now).State; !strings.HasPrefix(got, "Pausado em 44:20 de 47:00 · T2:E3") {
		t.Fatalf("series: %q", got)
	}
	cfg.PausedTimer = "frozen"
	f, g := state("movie", now), state("movie", now.Add(time.Minute))
	if f.Timestamps.End-f.Timestamps.Start != 2660000 || *f.Timestamps != *g.Timestamps || f.State != a.State {
		t.Fatalf("frozen: %+v %+v %q", f.Timestamps, g.Timestamps, f.State)
	}
	cfg.PausedTimer = "none"
	if a := state("movie", now); a.Timestamps != nil || a.State != "2026" {
		t.Fatalf("none: %+v", a)
	}
	// The old default becomes the new one; an explicit choice stays.
	for in, want := range map[string]string{"position": "text", "clock": "clock", "frozen": "frozen", "none": "none", "x": "text"} {
		c := defaultConfig()
		c.PausedTimer = in
		c.normalize()
		if c.PausedTimer != want {
			t.Errorf("%s → %s, want %s", in, c.PausedTimer, want)
		}
	}
}
