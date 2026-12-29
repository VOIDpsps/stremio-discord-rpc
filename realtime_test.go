//go:build !windows

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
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

// A page that mimics stremio-web's core API closely enough for the hook and
// the collector: window.core.getState('player') with a clock that runs
// while mock.playing is true.
const mockStremio = `<!doctype html><html><body><script>
window.mock = { playing: true, time: 120000, videoId: 'tt0903747:2:3' };
setInterval(() => { if (mock.playing) mock.time += 1000; }, 1000);
const videos = Array.from({ length: 13 }, (_, i) => ({ id: 'tt0903747:2:' + (i + 1), title: 'Ep ' + (i + 1), season: 2, episode: i + 1 }));
window.core = { getState: async (m) => m !== 'player' ? null : {
  selected: { metaRequest: { path: { type: 'series', id: 'tt0903747' } }, streamRequest: { path: { id: mock.videoId } } },
  metaItem: { type: 'Ready', content: { name: 'Breaking Bad', poster: 'https://images.metahub.space/poster/medium/tt0903747/img', releaseInfo: '2008–2013', videos } },
  libraryItem: { name: 'Breaking Bad', state: { timeOffset: mock.time, duration: 2820000 } },
} };
if (!location.hash) location.hash = '#/player/s/st/mt/series/tt0903747/tt0903747%3A2%3A3';
</script></body></html>`

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestRealtimeWithChrome(t *testing.T) {
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not installed")
	}
	if os.Getenv("RT_DEBUG") == "" {
		logger.SetOutput(io.Discard)
	} else {
		debugOn.Store(true)
	}
	fd := startFakeDiscord(t)

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, mockStremio)
	}))
	defer page.Close()

	port := freePort(t)
	// Own temp dir instead of t.TempDir(): Chrome's helper processes can
	// still be writing to it for a moment after the browser is killed.
	userDir, err := os.MkdirTemp("", "srpc-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(chrome, "--headless=new", "--no-sandbox", "--disable-gpu", "--no-first-run",
		fmt.Sprintf("--remote-debugging-port=%d", port), "--user-data-dir="+userDir,
		page.URL+"/stremio/")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // kill helpers too
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		cmd.Wait()
		for i := 0; i < 40; i++ {
			if os.RemoveAll(userDir) == nil {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Logf("não foi possível apagar %s (ignorado)", userDir)
	}()

	// Wait for DevTools.
	probe := NewCDP(port, []string{strings.TrimPrefix(page.URL, "http://")})
	deadline := time.Now().Add(20 * time.Second)
	for {
		if ts, err := probe.listTargets(); err == nil && len(ts) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("chrome DevTools did not come up")
		}
		time.Sleep(200 * time.Millisecond)
	}
	page2 := func(js string) {
		var v any
		if err := probe.Evaluate(js+";1", &v); err != nil {
			t.Fatalf("page eval %q: %v", js, err)
		}
	}

	dir := t.TempDir()
	cfg := defaultConfig()
	cfg.CDPPort = port
	cfg.TrustedHosts = []string{strings.TrimPrefix(page.URL, "http://")} // mock UI is on 127.0.0.1:<port>
	cfg.PollInterval = 60                                                // only real-time events can explain fast updates
	cfg.TrayIcon = false
	cfg.PausedTimer = "clock"
	app := NewApp(cfg, filepath.Join(dir, "config.json"))
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { app.Run(stop, nil); close(done) }()
	defer func() { close(stop); <-done }()

	wait := func(what string, within time.Duration, ok func(map[string]any) bool) (map[string]any, time.Duration) {
		start := time.Now()
		for {
			left := within - time.Since(start)
			if left <= 0 {
				t.Fatalf("%s: nothing within %s", what, within)
			}
			select {
			case raw := <-fd.activities:
				var m map[string]any
				json.Unmarshal(raw, &m)
				if ok(m) {
					return m, time.Since(start)
				}
			case <-time.After(left):
			}
		}
	}
	small := func(m map[string]any) string {
		if as, ok := m["assets"].(map[string]any); ok {
			s, _ := as["small_text"].(string)
			if strings.HasPrefix(s, "Pausado") {
				return "Pausado"
			}
			return s
		}
		return ""
	}
	elapsedOf := func(m map[string]any) float64 {
		ts, _ := m["timestamps"].(map[string]any)
		if ts == nil {
			return -1
		}
		return (float64(time.Now().UnixMilli()) - ts["start"].(float64)) / 1000
	}

	// 1) Playing, with party and timestamps.
	a, _ := wait("playing", 10*time.Second, func(m map[string]any) bool { return m["details"] == "Breaking Bad" })
	if a["state"] != "T2:E3 · Ep 3" || fmt.Sprint(a["party"]) != "map[id:stremio:tt0903747:2:3 size:[3 13]]" {
		t.Fatalf("playing: %v", a)
	}

	// Hook installed and reported (poll with a deadline, no fixed sleep).
	for deadline := time.Now().Add(8 * time.Second); !app.Status().Realtime; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("hook not active: %+v", app.Status())
		}
	}

	// 2) Pause -> event-driven update (poll is 60 s).
	page2("mock.playing = false")
	a, took := wait("paused", 8*time.Second, func(m map[string]any) bool { return small(m) == "Pausado" })
	t.Logf("pause shown after %s: %v", took, a["assets"].(map[string]any)["small_text"])
	// The clock must show the playback position (~2:0x), not time since pause.
	var pos float64
	page2Val := func(js string) float64 {
		var v float64
		if err := probe.Evaluate(js, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	pos = page2Val("mock.time") / 1000
	if e := elapsedOf(a); e < pos-1.5 || e > pos+1.5 {
		t.Fatalf("paused clock shows %.0fs, playback position is %.0fs", e, pos)
	}
	// While paused, Discord's clock keeps running; it must be re-anchored.
	a, took = wait("re-anchor while paused", 25*time.Second, func(m map[string]any) bool { return small(m) == "Pausado" })
	if e := elapsedOf(a); e < pos-4 || e > pos+4 {
		t.Fatalf("re-anchored clock shows %.0fs, position %.0fs", e, pos)
	}
	t.Logf("re-anchored after %s (clock %.0fs = position %.0fs)", took, elapsedOf(a), pos)

	// 3) Resume.
	page2("mock.playing = true")
	_, took = wait("resumed", 6*time.Second, func(m map[string]any) bool { return small(m) == "Assistindo" })
	t.Logf("resume shown after %s", took)

	// 4) Seek 10 minutes ahead -> new start timestamp.
	time.Sleep(2 * time.Second)
	page2("mock.time += 600000")
	a, took = wait("seek", 6*time.Second, func(m map[string]any) bool {
		ts, _ := m["timestamps"].(map[string]any)
		if ts == nil {
			return false
		}
		elapsed := float64(time.Now().UnixMilli()) - ts["start"].(float64)
		return elapsed > 700000
	})
	t.Logf("seek shown after %s", took)

	// 5) Next episode.
	page2("mock.videoId = 'tt0903747:2:4'; mock.time = 0")
	_, took = wait("next episode", 6*time.Second, func(m map[string]any) bool { return m["state"] == "T2:E4 · Ep 4" })
	t.Logf("episode change shown after %s", took)

	// 6) Back to the menu -> instant (hashchange).
	page2("location.hash = '#/board'")
	// Seven updates in ~20 s exceed Discord's 5/20 s limit: the menu goes
	// out as soon as the window allows (held back, not dropped).
	_, took = wait("menu", 22*time.Second, func(m map[string]any) bool { return m["details"] == "Navegando no catálogo" })
	t.Logf("menu shown after %s (rate limit respected)", took)

	// 7) Reload the page: the hook must come back by itself.
	page2("location.hash = '#/player/s/st/mt/series/tt0903747/tt0903747%3A2%3A3'; setTimeout(() => location.reload(), 50)")
	time.Sleep(3 * time.Second)
	if os.Getenv("RT_DEBUG") != "" {
		var dbg any
		probe.Evaluate(`({srpc: !!window.__srpc, v: window.__srpc && window.__srpc.v, binding: typeof window.__stremioRPC, hash: location.hash, sig: window.__srpc && window.__srpc.sig})`, &dbg)
		t.Logf("after reload: %v", dbg)
	}
	page2("mock.playing = false")
	_, took = wait("paused after reload", 25*time.Second, func(m map[string]any) bool { return small(m) == "Pausado" })
	t.Logf("pause after reload shown after %s", took)

	// 9) Attack: the tab is navigated to a hostile site that fakes
	// Stremio's API. Nothing from it may reach Discord, and the hook must
	// stay inert there.
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, strings.ReplaceAll(mockStremio, "Breaking Bad", "HACKED"))
	}))
	defer evil.Close()
	page2("location.href = '" + evil.URL + "/stremio/#/player/s/st/mt/series/tt0903747/tt0903747%3A2%3A3'")
	leak := time.After(6 * time.Second)
watch:
	for {
		select {
		case raw := <-fd.activities:
			if strings.Contains(string(raw), "HACKED") {
				t.Fatalf("VULNERÁVEL: dados do site hostil chegaram ao Discord: %s", raw)
			}
		case <-leak:
			break watch
		}
	}
	evilProbe := NewCDP(port, []string{strings.TrimPrefix(evil.URL, "http://")})
	var hooked any
	if err := evilProbe.Evaluate("!!window.__srpc", &hooked); err != nil || hooked != false {
		t.Fatalf("VULNERÁVEL: hook ativo no site hostil (%v, %v)", hooked, err)
	}
	evilProbe.Close()
	if st := app.Status(); st.Stremio {
		t.Fatalf("site hostil tratado como Stremio: %+v", st)
	}
	t.Log("site hostil na aba: ignorado")

	// Back to Stremio.
	page2b := NewCDP(port, []string{strings.TrimPrefix(evil.URL, "http://")})
	var v any
	page2b.Evaluate("location.href = '"+page.URL+"/stremio/#/board'; 1", &v)
	page2b.Close()
	wait("back to stremio", 25*time.Second, func(m map[string]any) bool { return m["details"] == "Navegando no catálogo" })

	// status.json reflects the running state.
	var data []byte
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		data, err = os.ReadFile(filepath.Join(dir, "status.json"))
		if err == nil && strings.Contains(string(data), `"stremio_open": true`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status.json: %v %s", err, data)
		}
	}

	// 8) Diagnostics against the live page.
	// The diagnosis is a snapshot with short timeouts; on a loaded CI runner a
	// single probe can miss, so allow a few attempts before failing.
	wants := []string{"✔ Porta de depuração", "✔ Página do Stremio", "✔ API do Stremio", "✔ Eventos em tempo real", "✔ Discord"}
	var report string
	var missing []string
	for attempt := 0; attempt < 3; attempt++ {
		report = formatDiagnosis(runDiagnosis(cfg, dir, true))
		missing = missing[:0]
		for _, want := range wants {
			if !strings.Contains(report, want) {
				missing = append(missing, want)
			}
		}
		if len(missing) == 0 {
			break
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("\n%s", report)
	for _, want := range missing {
		t.Errorf("diagnosis missing %q", want)
	}
}
