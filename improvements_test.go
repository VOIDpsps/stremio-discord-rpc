//go:build !windows

package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Field bug: Discord restarted while the same video kept playing; nothing
// changed, so nothing was written and the presence stayed gone for good.
func TestDiscordRecoversAfterRestartWithSameActivity(t *testing.T) {
	logger.SetOutput(io.Discard)
	fd := startFakeDiscord(t)
	d := NewDiscord("997798118185771059", false)
	defer d.Close()
	a := &Activity{Type: 3, Details: "Breaking Bad"}
	if err := d.Set(a); err != nil {
		t.Fatal(err)
	}
	fd.next(t)

	fd.kick() // Discord restarts
	time.Sleep(50 * time.Millisecond)

	// Same activity: must notice the dead pipe, reconnect and re-send.
	if err := d.Set(a); err != nil {
		t.Fatalf("Set after restart: %v", err)
	}
	if got := fd.next(t); got["details"] != "Breaking Bad" {
		t.Fatalf("not re-sent after reconnect: %v", got)
	}
	if !strings.Contains(d.LastError, "") || !d.Connected() {
		t.Fatal("should be connected again")
	}
}

// Discord may push event frames; the reply must be matched by nonce.
func TestDiscordSkipsUnrelatedFrames(t *testing.T) {
	logger.SetOutput(io.Discard)
	fd := startFakeDiscord(t)
	fd.dispatchFirst = true
	d := NewDiscord("997798118185771059", false)
	defer d.Close()
	for i, det := range []string{"A1", "B2", "C3"} {
		if err := d.Set(&Activity{Type: 3, Details: det}); err != nil {
			t.Fatalf("set %d: %v", i, err)
		}
		if got := fd.next(t); got["details"] != det {
			t.Fatalf("set %d delivered %v", i, got)
		}
	}
	if !d.Connected() {
		t.Fatal("stray frames must not break the connection")
	}
}

// Discord documents 5 updates per 20 s: the 6th is held back (not
// blocking, not dropped) and RetryIn says when to send it.
func TestDiscordRateLimit(t *testing.T) {
	logger.SetOutput(io.Discard)
	fd := startFakeDiscord(t)
	d := NewDiscord("997798118185771059", false)
	defer d.Close()
	for i := 0; i < rateMax; i++ {
		if err := d.Set(&Activity{Type: 3, Details: string(rune('A' + i))}); err != nil {
			t.Fatal(err)
		}
		fd.next(t)
	}
	start := time.Now()
	err := d.Set(&Activity{Type: 3, Details: "F"})
	if !errors.Is(err, errRateLimited) {
		t.Fatalf("6th update: %v", err)
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Fatal("rate limit must not block the loop")
	}
	if r := d.RetryIn(); r <= 0 || r > rateWindow+time.Second {
		t.Fatalf("RetryIn = %s", r)
	}
	fd.none(t)
}

// Field bug: a movie without a duration from the core lost the end time.
func TestDurationFallbacks(t *testing.T) {
	for in, want := range map[string]float64{
		"121 min": 121, "2h 1min": 121, "2h": 120, "45m": 45, "1 h 30 min": 90, "95": 95,
		"": 0, "N/A": 0, "abc min": 0, "30h": 0,
	} {
		if got := parseRuntime(in) / 60000; got != want {
			t.Errorf("parseRuntime(%q) = %v, want %v", in, got, want)
		}
	}

	cfg := defaultConfig()
	now := time.Now()
	f := false
	movie := func(dur float64) *PlayerState {
		return &PlayerState{Route: "player", Type: "movie", ID: "tt36983905", VideoID: "tt36983905",
			Core: true, Time: 60000, Duration: dur, Paused: &f, Name: "The Uprising", Runtime: "121 min"}
	}
	tr := NewTracker()
	a := BuildPlayer(&cfg, movie(0), tr, now)
	if a.Timestamps.End-a.Timestamps.Start != 121*60000 {
		t.Fatalf("runtime fallback: %+v", a.Timestamps)
	}
	// Once the core reported a real duration, a later 0 keeps it.
	BuildPlayer(&cfg, movie(7000000), tr, now)
	a = BuildPlayer(&cfg, movie(0), tr, now)
	if a.Timestamps.End-a.Timestamps.Start != 7000000 {
		t.Fatalf("remembered duration: %+v", a.Timestamps)
	}
	// A runtime shorter than the position never yields a finished bar.
	s := movie(0)
	s.Runtime, s.Time = "10 min", 20*60000
	a = BuildPlayer(&cfg, s, NewTracker(), now)
	if a.Timestamps.End != 0 && a.Timestamps.End < now.UnixMilli() {
		t.Fatalf("bar already finished: %+v", a.Timestamps)
	}
	// Exact values for every display mode.
	for mode, check := range map[string]func(*Timestamps) bool{
		"elapsed_total": func(ts *Timestamps) bool { return ts.End-ts.Start == 7260000 },
		"elapsed":       func(ts *Timestamps) bool { return ts.End == 0 && now.UnixMilli()-ts.Start == 60000 },
		"remaining":     func(ts *Timestamps) bool { return ts.Start == 0 && ts.End-now.UnixMilli() == 7200000 },
	} {
		c := cfg
		c.TimeDisplay = mode
		if ts := BuildPlayer(&c, movie(0), NewTracker(), now).Timestamps; !check(ts) {
			t.Errorf("%s: %+v", mode, ts)
		}
	}
}

// Cinemeta never blocks the loop: first call returns nil and starts a
// background fetch, which signals when done; the next call hits the cache.
func TestCinemetaAsync(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(300 * time.Millisecond) // slow API
		io.WriteString(w, `{"meta":{"name":"The Uprising","runtime":"121 min","poster":"https://x/p.jpg"}}`)
	}))
	defer srv.Close()
	c := NewCinemeta()
	c.base = srv.URL
	ready := make(chan struct{}, 1)
	c.notify = ready

	start := time.Now()
	if m := c.Get("movie", "tt36983905"); m != nil {
		t.Fatal("first call should not have data yet")
	}
	c.Get("movie", "tt36983905") // no duplicate request while in flight
	if time.Since(start) > 100*time.Millisecond {
		t.Fatal("Get blocked")
	}
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("no ready signal")
	}
	m := c.Get("movie", "tt36983905")
	if m == nil || m.Runtime != "121 min" || hits.Load() != 1 {
		t.Fatalf("cache: %+v hits=%d", m, hits.Load())
	}
	s := &PlayerState{Type: "movie", ID: "tt36983905"}
	c.enrich(s)
	if s.Name != "The Uprising" || s.Runtime != "121 min" {
		t.Fatalf("enrich: %+v", s)
	}
}

// Throttle: triggers while pending are merged (timer not pushed back) and
// fires are at least minGap apart.
func TestThrottleTiming(t *testing.T) {
	th := newThrottle(50*time.Millisecond, 300*time.Millisecond)
	start := time.Now()
	th.Trigger()
	time.Sleep(30 * time.Millisecond)
	th.Trigger() // merged
	<-th.C()
	if d := time.Since(start); d < 45*time.Millisecond || d > 120*time.Millisecond {
		t.Fatalf("first fire after %s (pushed back?)", d)
	}
	th.Done()
	t1 := time.Now()
	th.Trigger()
	<-th.C()
	if d := time.Since(t1); d < 280*time.Millisecond {
		t.Fatalf("second fire only %s after the first (minGap 300ms)", d)
	}
	th.Done()
}

// Config: invalid JSON is never overwritten; readConfig never writes;
// invalid enum values are reported.
func TestConfigSafety(t *testing.T) {
	logger.SetOutput(io.Discard)
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	bad := []byte(`{"run_mode": "launch",,}`)
	os.WriteFile(p, bad, 0o644)
	if _, err := loadConfig(p); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	if got, _ := os.ReadFile(p); string(got) != string(bad) {
		t.Fatal("user's broken file was overwritten")
	}
	p2 := filepath.Join(dir, "ro.json")
	if _, err := readConfig(p2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p2); !os.IsNotExist(err) {
		t.Fatal("readConfig wrote a file")
	}
	c := defaultConfig()
	c.RunMode, c.TimeDisplay = "Launch", "bogus"
	fixes := c.normalize()
	if len(fixes) != 2 || c.RunMode != "auto" || c.TimeDisplay != "elapsed_total" {
		t.Fatalf("fixes=%v cfg=%s/%s", fixes, c.RunMode, c.TimeDisplay)
	}
}

// Tray toggles persist; if config.json can't be written they are undone
// (privacy must not silently turn itself off at the next session).
func TestTrayTogglesPersistOrRevert(t *testing.T) {
	logger.SetOutput(io.Discard)
	oldNotify := notifyFn
	notifyFn = func(string) {}
	defer func() { notifyFn = oldNotify }()

	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	cfg := defaultConfig()
	cfg.CDPPort = freePort(t)
	saveConfig(p, cfg)
	app := NewApp(cfg, p)
	app.handle(cmdTogglePrivacy)
	if !app.Config().Privacy.Enabled {
		t.Fatal("toggle not applied")
	}
	saved, _ := readConfig(p)
	if !saved.Privacy.Enabled {
		t.Fatal("toggle not persisted")
	}

	// Make saving impossible (config path is now a directory — works even
	// as root): the next toggle must be reverted.
	blocked := filepath.Join(dir, "blocked")
	os.Mkdir(blocked, 0o755)
	os.WriteFile(filepath.Join(blocked, "keep"), nil, 0o644)
	app.cfgPath = blocked
	app.handle(cmdTogglePrivacy)
	if !app.Config().Privacy.Enabled {
		t.Fatal("failed save must undo the toggle")
	}
}

// Reloading an invalid config keeps the old one; changing the client id
// replaces the Discord client.
func TestReloadConfig(t *testing.T) {
	logger.SetOutput(io.Discard)
	oldNotify := notifyFn
	notifyFn = func(string) {}
	defer func() { notifyFn = oldNotify }()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	cfg := defaultConfig()
	cfg.CDPPort = freePort(t)
	saveConfig(p, cfg)
	app := NewApp(cfg, p)
	old := app.discord

	os.WriteFile(p, []byte(`{broken`), 0o644)
	app.handle(cmdReloadConfig)
	if app.discord != old || app.Config().ClientID != cfg.ClientID {
		t.Fatal("invalid reload changed state")
	}
	c2 := cfg
	c2.ClientID = "123456789012345678"
	saveConfig(p, c2)
	app.handle(cmdReloadConfig)
	if app.discord == old || app.Config().ClientID != c2.ClientID {
		t.Fatal("client id change not applied")
	}
}

// A single failed read of Stremio must not tear the presence down; three
// in a row do.
func TestSessionToleratesTransientErrors(t *testing.T) {
	logger.SetOutput(io.Discard)
	fd := startFakeDiscord(t)
	cfg := defaultConfig()
	cfg.CDPPort = freePort(t) // nothing listens: every read fails
	app := NewApp(cfg, filepath.Join(t.TempDir(), "config.json"))
	app.stremioUp = true
	if err := app.discord.Set(&Activity{Type: 3, Details: "Playing"}); err != nil {
		t.Fatal(err)
	}
	fd.next(t)
	app.refresh()
	app.refresh()
	if !app.discord.Connected() || !app.stremioUp {
		t.Fatal("two failures tore the session down")
	}
	app.refresh()
	if app.discord.Connected() || app.stremioUp {
		t.Fatal("three failures should end the session")
	}
}

// hook.js unit test in Node: seeks are detected even when the core reports
// paused directly (the path used by the real Stremio), and pause flips.
func TestHookJSSeekAndPause(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	harness := `
const vm = require('vm');
let now = 1e9, tickFn = null, pings = [];
const state = { time: 60000, paused: false };
const ctx = {
  location: { protocol: 'https:', hostname: 'web.stremio.com', host: 'web.stremio.com', hash: '#/player/a/b/c/movie/tt1/tt1' },
  Date: { now: () => now },
  setInterval: (fn) => { tickFn = fn; return 1; }, clearInterval: () => {},
  addEventListener: () => {},
  __stremioRPC: (w) => pings.push(w),
  core: { getState: async () => ({ paused: state.paused, selected: { streamRequest: { path: { id: 'tt1' } } },
      libraryItem: { state: { timeOffset: state.time, duration: 7200000 } } }) },
};
ctx.window = ctx;
vm.createContext(ctx);
vm.runInContext(process.argv[1], ctx); // with -e, argv[1] is the first argument
const tick = async (ms, advance) => { now += ms; if (advance) state.time += ms; await tickFn(); };
(async () => {
  await tick(1000, true); await tick(1000, true);         // playing
  const base = pings.length;
  state.time += 600000; await tick(1000, true);           // seek +10 min
  const afterSeek = pings.length;
  state.paused = true; await tick(1000, false);           // pause reported by core
  const afterPause = pings.length;
  state.paused = false; await tick(1000, true);           // resume: must NOT count as a seek
  const afterResume = pings.length;
  await tick(1000, true);
  console.log(JSON.stringify({ base, afterSeek, afterPause, afterResume, final: pings.length, err: ctx.__srpc.lastError }));
})();`
	src := hookSource(defaultTrustedHosts)
	out, err := exec.Command(node, "-e", harness, src).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var r struct {
		Base, AfterSeek, AfterPause, AfterResume, Final int
		Err                                             string
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &r); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if r.AfterSeek != r.Base+1 {
		t.Errorf("seek not detected with core paused flag: %+v", r)
	}
	if r.AfterPause != r.AfterSeek+1 || r.AfterResume != r.AfterPause+1 {
		t.Errorf("pause/resume pings: %+v", r)
	}
	if r.Final != r.AfterResume {
		t.Errorf("spurious ping (resume counted as seek?): %+v", r)
	}
	if r.Err != "" {
		t.Errorf("hook error: %s", r.Err)
	}
}
