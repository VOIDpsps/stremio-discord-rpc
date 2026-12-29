//go:build !windows

package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Answers captured from the real services on 2026-12-28.
func fakeSkipServer(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/media" && q.Get("imdb_id") == "tt0903747" && q.Get("season") == "2":
			io.WriteString(w, `{"tmdb_id":1396,"type":"tv","season":2,"episode":3,"intro":[{"start_ms":121000,"end_ms":331126}],"credits":[{"start_ms":2748809,"end_ms":null}]}`)
		case r.URL.Path == "/anime/7442/mappings" && q.Get("filter[externalSite]") == "myanimelist/anime":
			io.WriteString(w, `{"data":[{"attributes":{"externalSite":"myanimelist/anime","externalId":"16498"}}]}`)
		case r.URL.Path == "/skip-times/16498/1" && len(q["types[]"]) == 5:
			io.WriteString(w, `{"found":true,"results":[
			{"interval":{"startTime":47.365,"endTime":137.365},"skipType":"op","episodeLength":1540.061},
			{"interval":{"startTime":100,"endTime":190},"skipType":"op","episodeLength":1446},
			{"interval":{"startTime":1342.795,"endTime":1430.616},"skipType":"ed","episodeLength":1446.9973},
			{"interval":{"startTime":75,"endTime":135},"skipType":"mixed-op","episodeLength":1420}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func testSkipClient(t *testing.T, notify chan struct{}) *SkipClient {
	s := fakeSkipServer(t)
	c := NewSkipClient(notify)
	c.introDB, c.aniSkip, c.kitsuAPI = s.URL, s.URL, s.URL
	return c
}

func TestSkipLookup(t *testing.T) {
	notify := make(chan struct{}, 1)
	c := testSkipClient(t, notify)
	get := func(s *PlayerState) []skipSegment {
		s.Route = "player"
		ref, ok := skipRefFor(s)
		if !ok {
			return nil
		}
		if got := c.Get(ref, s.Duration); got != nil {
			t.Fatal("first call must not block")
		}
		select {
		case <-notify:
		case <-time.After(3 * time.Second):
		}
		return c.Get(ref, s.Duration)
	}
	bb := get(&PlayerState{Type: "series", ID: "tt0903747", Season: 2, Episode: 3, Duration: 2820000})
	if fmt.Sprint(bb) != "[{intro 121000 331126 0} {credits 2.748809e+06 0 0}]" {
		t.Fatalf("series: %v", bb)
	}
	// Anime: Kitsu id → MAL, version with the closest length, no mixed-op.
	an := get(&PlayerState{Type: "series", ID: "kitsu:7442", Episode: 1, Duration: 1447000})
	if len(an) != 2 || an[0].Type != "intro" || an[0].Start != 100000 || an[1].Type != "credits" {
		t.Fatalf("anime: %v", an)
	}
	// A cut with a very different length: nothing is better than wrong.
	if x := pickSegments([]skipSegment{{Type: "intro", Start: 1, End: 90000, length: 1500000}}, 1300000); x != nil {
		t.Fatalf("wrong cut used: %v", x)
	}
	for _, s := range []*PlayerState{
		{Type: "movie", ID: "tt1", Episode: 1, Season: 1}, {Type: "series", ID: "tt1", Season: 1},
		{Type: "series", ID: "anidb:1", Episode: 1}, {Type: "series", ID: "kitsu:../x", Episode: 1}} {
		s.Route = "player"
		if _, ok := skipRefFor(s); ok {
			t.Errorf("unexpected lookup for %+v", s)
		}
	}
}

// Untrusted numbers from the databases.
func TestSkipRejectsBadSegments(t *testing.T) {
	bad := []skipSegment{{Type: "intro", Start: -5, End: 10}, {Type: "intro", Start: 10, End: 5}, {Type: "intro", Start: 1, End: 0},
		{Type: "recap", Start: 0, End: 3_000_000}, {Type: "credits", Start: 9_000_000}}
	if got := pickSegments(bad, 2_800_000); got != nil {
		t.Fatalf("accepted: %v", got)
	}
}

// The real button in a real browser: appears during the intro, seeks through
// Stremio's shell message, does not let the click reach the player, and
// yields to Stremio's own button.
func TestSkipButtonWithChrome(t *testing.T) {
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not installed")
	}
	logger.SetOutput(io.Discard)
	startFakeDiscord(t)
	mock := strings.Replace(mockStremio, "window.mock = {", `window.posted = []; window.pageClicks = 0;
document.addEventListener('click', () => pageClicks++); document.addEventListener('mousedown', () => pageClicks++);
window.chrome = window.chrome || {}; window.chrome.webview = { postMessage: (m) => posted.push(m) };
window.mock = { own: null, `, 1)
	mock = strings.Replace(mock, "playing: true", "playing: false", 1) // resumed: saved position known, video still loading
	mock = strings.Replace(mock, "libraryItem: {", "introOutro: mock.own, libraryItem: {", 1)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, mock)
	}))
	defer page.Close()
	host := strings.TrimPrefix(page.URL, "http://")
	port := freePort(t)
	userDir, _ := os.MkdirTemp("", "srpc-skip-")
	cmd := exec.Command(chrome, "--headless=new", "--no-sandbox", "--disable-gpu", "--no-first-run",
		fmt.Sprintf("--remote-debugging-port=%d", port), "--user-data-dir="+userDir, page.URL+"/stremio/")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		cmd.Wait()
		for i := 0; i < 20 && os.RemoveAll(userDir) != nil; i++ {
			time.Sleep(250 * time.Millisecond)
		}
	}()
	probe := NewCDP(port, []string{host})
	eval := func(js string) string {
		var v any
		if err := probe.Evaluate("("+js+") ?? 'null'", &v); err != nil {
			return "ERR " + err.Error()
		}
		return fmt.Sprint(v)
	}
	until := func(what, js, want string) {
		t.Helper()
		got := ""
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			if got = eval(js); got == want {
				return
			}
		}
		t.Fatalf("%s: got %q, want %q", what, got, want)
	}
	until("page", "typeof mock", "object")

	cfg := defaultConfig()
	cfg.CDPPort, cfg.TrustedHosts, cfg.PollInterval, cfg.SkipButton = port, []string{host}, 1, true
	app := NewApp(cfg, filepath.Join(t.TempDir(), "config.json"))
	app.skip = testSkipClient(t, app.metaReady)
	app.meta.base = "http://127.0.0.1:1"
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { app.Run(stop, nil); close(done) }()
	defer func() { close(stop); <-done }()

	const btn = "[...document.querySelectorAll('button')].map((b) => b.textContent).join()"
	until("segments delivered", "typeof __srpc.setSkip", "function")
	time.Sleep(4 * time.Second)
	if got := eval(btn); got != "" {
		t.Fatalf("button shown while the video is still loading: %q", got)
	}
	eval("mock.playing = true")
	until("button", btn, "Pular abertura")
	// A real mouse click, at the button's position.
	var pos struct{ X, Y float64 }
	if err := probe.Evaluate("(() => { const r = document.querySelector('button').getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()", &pos); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"mousePressed", "mouseReleased"} {
		if _, err := probe.call("Input.dispatchMouseEvent", map[string]any{"type": typ, "x": pos.X, "y": pos.Y, "button": "left", "clickCount": 1}); err != nil {
			t.Fatal(err)
		}
	}
	until("seek message", "posted[0]", `{"id":0,"type":6,"args":["mpv-set-prop",["time-pos",331.126]]}`)
	until("click kept from the player", "pageClicks", "0")
	// The player dropped that seek: the clock goes on inside the intro.
	until("seek sent again", "posted.length >= 2 && posted[1] === posted[0]", "true")
	until("hidden after use", btn, "")
	eval("mock.time = 331200, posted.length = 0")
	time.Sleep(4 * time.Second)
	if got := eval("posted.length"); got != "0" {
		t.Fatalf("still seeking after it landed: %s", got)
	}

	eval("mock.time = 2750000")
	until("credits", btn, "Pular créditos")
	eval("mock.own = { intro: null, outro: 2748000 }")
	until("Stremio's own data has priority", btn, "")
	eval("mock.own = null")
	until("back", btn, "Pular créditos")
	eval("location.hash = '#/board'")
	until("gone outside the player", btn, "")
}
