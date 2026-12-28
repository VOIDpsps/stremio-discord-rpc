//go:build !windows

package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- fake Discord IPC --------------------------------------------------------

type fakeDiscord struct {
	activities chan json.RawMessage
	rejectName bool
	// dispatchFirst sends an unrelated event frame before each reply, like
	// Discord does when it pushes events (the client must match the nonce).
	dispatchFirst bool
	mu            sync.Mutex
	conns         []net.Conn
}

// kick closes every client connection, like Discord restarting.
func (fd *fakeDiscord) kick() {
	fd.mu.Lock()
	defer fd.mu.Unlock()
	for _, c := range fd.conns {
		c.Close()
	}
	fd.conns = nil
}

func startFakeDiscord(t *testing.T) *fakeDiscord {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	l, err := net.Listen("unix", filepath.Join(dir, "discord-ipc-0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	fd := &fakeDiscord{activities: make(chan json.RawMessage, 16)}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			fd.mu.Lock()
			fd.conns = append(fd.conns, c)
			fd.mu.Unlock()
			go fd.serve(t, c)
		}
	}()
	return fd
}

func (fd *fakeDiscord) serve(t *testing.T, c net.Conn) {
	defer c.Close()
	p := &unixPipe{c}
	for {
		op, body, err := readFrame(p, time.Minute)
		if err != nil {
			return
		}
		switch op {
		case opHandshake:
			if !strings.Contains(string(body), `"client_id":"`+defaultClientID+`"`) {
				t.Errorf("bad handshake %s", body)
			}
			writeFrame(p, opFrame, []byte(`{"cmd":"DISPATCH","evt":"READY","data":{"user":{"username":"tester"}}}`))
		case opFrame:
			var cmd struct {
				Cmd  string `json:"cmd"`
				Args struct {
					Activity json.RawMessage `json:"activity"`
				} `json:"args"`
				Nonce string `json:"nonce"`
			}
			json.Unmarshal(body, &cmd)
			if cmd.Cmd != "SET_ACTIVITY" {
				t.Errorf("cmd %s", cmd.Cmd)
			}
			if fd.rejectName && strings.Contains(string(cmd.Args.Activity), `"name":`) {
				writeFrame(p, opFrame, []byte(`{"cmd":"SET_ACTIVITY","evt":"ERROR","nonce":"`+cmd.Nonce+`","data":{"code":4000,"message":"child \"activity\" fails because [\"name\" is not allowed]"}}`))
				continue
			}
			fd.activities <- cmd.Args.Activity
			if fd.dispatchFirst {
				writeFrame(p, opFrame, []byte(`{"cmd":"DISPATCH","evt":"ACTIVITY_JOIN","nonce":null,"data":{}}`))
			}
			writeFrame(p, opFrame, []byte(`{"cmd":"SET_ACTIVITY","evt":null,"nonce":"`+cmd.Nonce+`","data":{}}`))
		case opClose:
			return
		}
	}
}

func (fd *fakeDiscord) next(t *testing.T) map[string]any {
	select {
	case raw := <-fd.activities:
		var m map[string]any
		json.Unmarshal(raw, &m)
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("no activity received")
		return nil
	}
}

func (fd *fakeDiscord) none(t *testing.T) {
	select {
	case raw := <-fd.activities:
		t.Fatalf("unexpected update: %s", raw)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestRenderAndFit(t *testing.T) {
	v := templateVars(&PlayerState{Name: "Movie"})
	if got := render("{name} ({year})", v); got != "Movie" {
		t.Errorf("render: %q", got)
	}
	if got := fit(strings.Repeat("á", 200), 128, ""); len([]rune(got)) != 128 {
		t.Errorf("fit len %d", len([]rune(got)))
	}
	if got := fit("x", 128, "Stremio"); got != "Stremio" {
		t.Errorf("fit fallback %q", got)
	}
	s := &PlayerState{Type: "series", VideoID: "tt1:4:7"}
	fillFromVideoID(s)
	if s.Season != 4 || s.Episode != 7 {
		t.Errorf("fillFromVideoID %+v", s)
	}
	k := &PlayerState{Type: "series", VideoID: "kitsu:1234:5"}
	fillFromVideoID(k)
	if k.Season != 0 {
		t.Errorf("kitsu parsed wrongly %+v", k)
	}
}

func TestConfigRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"poll_interval": 999, "text": {"paused": "Paused"}}`), 0o644)
	c, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.PollInterval != 5 || c.Text.Paused != "Paused" || textsFor(&c).Playing != "Assistindo" || textsFor(&c).Paused != "Paused" || c.CDPPort != 9339 {
		t.Fatalf("%+v", c)
	}
}

func TestDeadImageMigration(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"images":{"logo":"https://raw.githubusercontent.com/Stremio/stremio-web/development/images/icon.png","paused":"https://i.imgur.com/eCUJpm9.png"}}`), 0o644)
	c, _ := loadConfig(p)
	if c.Images.Logo != defaultLogo || c.Images.Paused != defaultPaused {
		t.Fatalf("%+v", c.Images)
	}
	data, _ := os.ReadFile(p)
	if strings.Contains(string(data), "imgur") {
		t.Fatal("config not rewritten")
	}
}

func TestLegacyClientIDMigration(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"client_id":"`+legacyClientID+`"}`), 0o644)
	c, _ := loadConfig(p)
	if c.ClientID != defaultClientID {
		t.Fatalf("client_id %q", c.ClientID)
	}
	if data, _ := os.ReadFile(p); strings.Contains(string(data), legacyClientID) {
		t.Fatal("config not rewritten")
	}
	// A custom application of the user's own is kept.
	os.WriteFile(p, []byte(`{"client_id":"123456789012345678"}`), 0o644)
	if c, _ := loadConfig(p); c.ClientID != "123456789012345678" {
		t.Fatalf("custom client_id replaced: %q", c.ClientID)
	}
}

func TestMenuTimerStartsWhenStremioOpens(t *testing.T) {
	cfg := defaultConfig()
	now := time.Now()
	tr := NewTracker()

	// Before Stremio is detected there is no timer.
	if a := BuildMenu(&cfg, &PlayerState{Route: "board"}, tr, now); a.Timestamps != nil {
		t.Fatalf("timer before detection: %+v", a.Timestamps)
	}
	// Page opened 2 minutes ago -> timer shows 2 minutes, not PC uptime.
	opened := now.Add(-2 * time.Minute).UnixMilli()
	tr.stremioOpened(opened, now)
	if a := BuildMenu(&cfg, &PlayerState{Route: "board"}, tr, now); a.Timestamps.Start != opened {
		t.Fatalf("start %d want %d", a.Timestamps.Start, opened)
	}
	// Invalid/missing value -> detection time.
	tr.stremioOpened(0, now)
	if tr.sessionStart != now {
		t.Fatal("fallback to detection time failed")
	}
	tr.stremioOpened(now.Add(time.Hour).UnixMilli(), now) // future
	if tr.sessionStart != now {
		t.Fatal("future value accepted")
	}
}

// After watching something, the menu timer starts when the player was left,
// not when Stremio opened (it used to show "in the menu for 1:01:57" right
// after a movie).
func TestMenuTimerAfterWatching(t *testing.T) {
	cfg := defaultConfig()
	t0 := time.Now()
	tr := NewTracker()
	tr.stremioOpened(t0.UnixMilli(), t0)

	// Browsing right after opening: counts from when Stremio opened.
	if a := BuildMenu(&cfg, &PlayerState{Route: "board"}, tr, t0.Add(time.Minute)); a.Timestamps.Start != t0.UnixMilli() {
		t.Fatalf("first browsing: %+v", a.Timestamps)
	}
	// Watch a two-hour movie, then go back to the catalog.
	BuildPlayer(&cfg, playing("tt0903747", ""), tr, t0.Add(2*time.Minute))
	back := t0.Add(2*time.Hour + 2*time.Minute)
	BuildPlayer(&cfg, playing("tt0903747", ""), tr, back.Add(-time.Second))
	if a := BuildMenu(&cfg, &PlayerState{Route: "board"}, tr, back); a.Timestamps.Start != back.UnixMilli() {
		t.Fatalf("after the movie the timer starts at %v, want %v", time.UnixMilli(a.Timestamps.Start), back)
	}
	// Moving between catalog and a title page is still the same stretch.
	if a := BuildMenu(&cfg, &PlayerState{Route: "detail", Name: "X", ID: "tt1", Type: "movie"}, tr, back.Add(time.Minute)); a.Timestamps.Start != back.UnixMilli() {
		t.Fatalf("detail page restarted the timer: %+v", a.Timestamps)
	}
	// Closing Stremio forgets it: the next session counts from its opening.
	tr.stremioClosed()
	t1 := back.Add(time.Hour)
	tr.stremioOpened(t1.UnixMilli(), t1)
	if a := BuildMenu(&cfg, &PlayerState{Route: "board"}, tr, t1.Add(time.Second)); a.Timestamps.Start != t1.UnixMilli() {
		t.Fatalf("new session: %+v", a.Timestamps)
	}
}
