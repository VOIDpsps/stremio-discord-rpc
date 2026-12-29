//go:build !windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testKey = "SECRETSESSIONKEY123=="

// fakeAPI imitates api.strem.io for the library collection.
type fakeAPI struct {
	mu      sync.Mutex
	items   map[string]map[string]any
	mtimes  map[string]int64
	expired bool
	calls   int
	srv     *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{items: map[string]map[string]any{}, mtimes: map[string]int64{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		var b struct {
			AuthKey    string   `json:"authKey"`
			Collection string   `json:"collection"`
			IDs        []string `json:"ids"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		if f.expired || b.AuthKey != testKey || b.Collection != "libraryItem" {
			io.WriteString(w, `{"error":{"message":"Session does not exist","code":1}}`)
			return
		}
		var res any
		switch r.URL.Path {
		case "/datastoreMeta":
			l := [][]any{}
			for id, m := range f.mtimes {
				l = append(l, []any{id, m})
			}
			res = l
		case "/datastoreGet":
			l := []any{}
			for _, id := range b.IDs {
				l = append(l, f.items[id])
			}
			res = l
		}
		json.NewEncoder(w).Encode(map[string]any{"result": res})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// push stores an item as a device would: lag = _mtime − lastWatched.
func (f *fakeAPI) push(id, typ, video string, at time.Time, lag time.Duration, offset, dur float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	iso := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000000Z") }
	f.mtimes[id] = at.UnixMilli()
	f.items[id] = map[string]any{"_id": id, "name": "Title " + id, "type": typ, "poster": "https://example.com/p.jpg", "_mtime": iso(at),
		"state": map[string]any{"lastWatched": iso(at.Add(-lag)), "timeOffset": offset, "duration": dur, "video_id": video}}
}

func newTestRemote(f *fakeAPI) *Remote {
	r := NewRemote(testKey, make(chan struct{}, 1))
	r.base = f.srv.URL + "/"
	return r
}

func pollAt(t *testing.T, r *Remote, now time.Time) *PlayerState {
	t.Helper()
	if err := r.poll(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	s, _ := r.Current(now)
	return s
}

// The sequence measured on a real phone on 2026-12-28.
func TestRemoteRealPhoneSequence(t *testing.T) {
	logger.SetOutput(io.Discard)
	f := newFakeAPI(t)
	r := newTestRemote(f)
	at := func(s string) time.Time {
		x, err := time.Parse("15:04:05.000", s)
		if err != nil {
			t.Fatal(err)
		}
		return time.Date(2026, 12, 28, x.Hour(), x.Minute(), x.Second(), x.Nanosecond(), time.UTC)
	}
	const film, fdur = "tt32558705", 9495616
	f.push(film, "movie", film, at("23:38:04.604"), 0, 2018064, fdur)

	// First look 27 s after the push: already playing, at the right spot.
	s := pollAt(t, r, at("23:38:31.604"))
	if s == nil || s.ID != film || s.Time != 2018064+27000 {
		t.Fatalf("baseline: %+v", s)
	}
	// Between pushes the position runs with the clock.
	if s, _ := r.Current(at("23:40:31.604")); s == nil || s.Time != 2018064+147000 {
		t.Fatalf("between pushes: %+v", s)
	}
	f.push(film, "movie", film, at("23:41:05.441"), 0, 2198121, fdur)
	if s = pollAt(t, r, at("23:41:06.441")); s == nil || s.Time != 2198121+1000 {
		t.Fatalf("second push: %+v", s)
	}
	// Pause: last_watched 2 s older than the push.
	f.push(film, "movie", film, at("23:47:29.951"), 2009*time.Millisecond, 2580617, fdur)
	if s = pollAt(t, r, at("23:47:31.917")); s != nil {
		t.Fatalf("paused but shown: %+v", s)
	}
	// Resume: next proof that it is playing.
	f.push(film, "movie", film, at("23:51:23.938"), 0, 2582639, fdur)
	if s = pollAt(t, r, at("23:51:27.086")); s == nil {
		t.Fatal("resume not shown")
	}
	// Left the player 62 s after resuming: same as loading, so it stays until
	// another title is opened (below) or the next push is overdue.
	f.push(film, "movie", film, at("23:52:25.944"), 1745*time.Millisecond, 2642735, fdur)
	if s = pollAt(t, r, at("23:52:26.911")); s == nil {
		t.Fatal("early stop: must wait")
	}
	// Another title opened (last watched 8 days before): not proof yet.
	const show = "tt0804484"
	f.push(show, "series", show+":3:4", at("23:54:01.666"), 8*24*time.Hour, 1, 3010675)
	if s = pollAt(t, r, at("23:54:01.922")); s != nil {
		t.Fatalf("opened but not playing yet: %+v", s)
	}
	f.push(show, "series", show+":3:4", at("23:54:24.033"), 0, 13717, 2915204)
	if s = pollAt(t, r, at("23:54:26.910")); s == nil || s.VideoID != show+":3:4" {
		t.Fatalf("new title: %+v", s)
	}
	f.push(show, "series", show+":3:4", at("23:55:13.725"), 3003*time.Millisecond, 53382, 2915204)
	// Only 50 s after the start: may be loading, so it stays until the next
	// push (23:57:24) is overdue.
	if s = pollAt(t, r, at("23:55:16.936")); s == nil {
		t.Fatal("early stop: must wait for the next push")
	}
	if s, _ = r.Current(at("23:57:50.000")); s != nil {
		t.Fatalf("stopped but shown: %+v", s)
	}
}

// Reported on 2026-12-28: a stream that starts, waits for data and goes on.
// The phone says nothing when it resumes.
func TestRemoteLoadingAtStart(t *testing.T) {
	logger.SetOutput(io.Discard)
	start := time.Now()
	at := func(sec int) time.Time { return start.Add(time.Duration(sec) * time.Second) }
	setup := func() (*fakeAPI, *Remote) {
		f := newFakeAPI(t)
		r := newTestRemote(f)
		pollAt(t, r, at(-20))
		f.push("tt1", "movie", "tt1", at(0), 0, 60000, 7200000)
		if pollAt(t, r, at(2)) == nil {
			t.Fatal("start not shown")
		}
		f.push("tt1", "movie", "tt1", at(9), 2*time.Second, 67000, 7200000)
		if s := pollAt(t, r, at(12)); s == nil || s.Time != 67000 {
			t.Fatalf("loading: the card must stay: %+v", s)
		}
		return f, r
	}

	f, r := setup()
	if s, _ := r.Current(at(170)); s == nil {
		t.Fatal("hidden before the next push was due")
	}
	f.push("tt1", "movie", "tt1", at(181), 0, 210000, 7200000) // it did go on
	if s := pollAt(t, r, at(185)); s == nil || s.Time != 214000 {
		t.Fatalf("not re-anchored: %+v", s)
	}
	f.push("tt1", "movie", "tt1", at(240), 2*time.Second, 267000, 7200000) // a later stop is a pause or an exit
	if s := pollAt(t, r, at(245)); s != nil {
		t.Fatalf("later stop still shown: %+v", s)
	}

	// The user had left instead: gone once the push does not come.
	_, r = setup()
	if s, _ := r.Current(at(206)); s != nil {
		t.Fatal("shown although no push came")
	}
	// Or opened something else: gone at once.
	f, r = setup()
	f.push("tt2", "series", "tt2:1:1", at(30), 24*time.Hour, 1, 0)
	if s := pollAt(t, r, at(32)); s != nil {
		t.Fatalf("moved on but still shown: %+v", s)
	}
}

func TestRemoteExpiryEndAndClock(t *testing.T) {
	logger.SetOutput(io.Discard)
	f := newFakeAPI(t)
	r := newTestRemote(f)
	now := time.Now()
	f.push("tt1", "movie", "tt1", now.Add(-time.Hour), 0, 1000, 7200000)
	if s := pollAt(t, r, now); s != nil {
		t.Fatal("an hour-old push is not playing")
	}
	// A device whose clock is 2 hours ahead: still detected, sane position.
	f.push("tt1", "movie", "tt1", now.Add(2*time.Hour), 0, 60000, 7200000)
	s := pollAt(t, r, now.Add(10*time.Second))
	if s == nil || s.Time < 60000 || s.Time > 75000 {
		t.Fatalf("skewed clock: %+v", s)
	}
	if s, _ := r.Current(now.Add(5 * time.Minute)); s != nil {
		t.Fatal("no news for 5 min: must expire (device lost power or network)")
	}
	// Ends when the video ends.
	f.push("tt1", "movie", "tt1", now.Add(3*time.Hour), 0, 7190000, 7200000)
	pollAt(t, r, now.Add(20*time.Second))
	if s, _ := r.Current(now.Add(40 * time.Second)); s != nil {
		t.Fatal("past the end of the video")
	}
	// Adding another title to the library does not stop what is playing.
	f.push("tt1", "movie", "tt1", now.Add(4*time.Hour), 0, 60000, 7200000)
	pollAt(t, r, now.Add(50*time.Second))
	f.push("tt2", "movie", "", now.Add(4*time.Hour), time.Hour, 0, 0)
	if s := pollAt(t, r, now.Add(60*time.Second)); s == nil || s.ID != "tt1" {
		t.Fatalf("unrelated change: %+v", s)
	}
}

// What this PC plays also goes to the library: never another device.
func TestRemoteIgnoresThisPC(t *testing.T) {
	logger.SetOutput(io.Discard)
	f := newFakeAPI(t)
	r := newTestRemote(f)
	now := time.Now()
	f.push("tt1", "movie", "tt1", now, 0, 1000, 7200000)
	r.SetLocal(true, "tt1")
	if r.ready() {
		t.Fatal("must not poll while this PC plays")
	}
	if s, _ := r.Current(now); s != nil {
		t.Fatal("this PC has priority")
	}
	r.SetLocal(false, "") // Stremio crashed: the last push still looks alive
	if s := pollAt(t, r, now.Add(5*time.Second)); s != nil {
		t.Fatalf("own playback reported as another device: %+v", s)
	}
	// The same film continued on the phone afterwards is shown.
	f.push("tt1", "movie", "tt1", now.Add(90*time.Second), 0, 91000, 7200000)
	if s := pollAt(t, r, now.Add(95*time.Second)); s == nil {
		t.Fatal("continued on the phone: not shown")
	}
}

func fakeSessionStore(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s", "session.bin")
	op, opr, oun, oau, oapi := sessionPathFn, protectFn, unprotectFn, autostartFn, remoteAPI
	t.Cleanup(func() { sessionPathFn, protectFn, unprotectFn, autostartFn, remoteAPI = op, opr, oun, oau, oapi })
	remoteAPI = "http://127.0.0.1:1/" // never the real service
	xor := func(b []byte) ([]byte, error) {
		o := bytes.Clone(b)
		for i := range o {
			o[i] ^= 0x5a
		}
		return o, nil
	}
	sessionPathFn = func() (string, error) { return path, nil }
	protectFn, unprotectFn = xor, xor
	autostartFn = func(bool) error { return nil }
	return path
}

func TestSessionStore(t *testing.T) {
	logger.SetOutput(io.Discard)
	path := fakeSessionStore(t)
	if loadSession() != "" {
		t.Fatal("nothing stored yet")
	}
	if err := saveSession(testKey); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte(testKey)) {
		t.Fatal("key stored in plain text")
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if loadSession() != testKey {
		t.Fatal("round trip")
	}
	// If Windows refuses to encrypt, nothing may be written.
	protectFn = func([]byte) ([]byte, error) { return nil, errors.New("no DPAPI") }
	deleteSession()
	if saveSession(testKey) == nil {
		t.Fatal("must fail without encryption")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("wrote the key without encryption")
	}
	if err := deleteSession(); err != nil {
		t.Fatal("deleting nothing is not an error")
	}
}

func TestRemoteExpiredSessionIsForgotten(t *testing.T) {
	var buf syncBuf
	logger.SetOutput(&buf)
	path := fakeSessionStore(t)
	saveSession(testKey)
	f := newFakeAPI(t)
	f.expired = true
	r := newTestRemote(f)
	if err := r.poll(context.Background(), time.Now()); !errors.Is(err, errSessionExpired) {
		t.Fatalf("err = %v", err)
	}
	if r.HasSession() || r.ready() {
		t.Fatal("refused key still in use")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("refused key still on disk")
	}
	if r.SetKey(testKey) {
		t.Fatal("refused key taken again")
	}
	if !r.SetKey("ANOTHERKEY456") {
		t.Fatal("new sign-in not taken")
	}
}

// The key must not reach another host through a redirect, nor the log.
func TestAttackSessionKeyRedirectAndLog(t *testing.T) {
	var buf syncBuf
	logger.SetOutput(&buf)
	debugOn.Store(true)
	defer debugOn.Store(false)
	hit := false
	evil := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer evil.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL, http.StatusTemporaryRedirect)
	}))
	defer redir.Close()
	r := NewRemote(testKey, nil)
	r.base = redir.URL + "/"
	r.Start()
	time.Sleep(300 * time.Millisecond)
	r.Stop()
	if hit {
		t.Fatal("VULNERÁVEL: chave enviada ao destino do redirecionamento")
	}
	if !strings.Contains(buf.String(), "outros aparelhos") || strings.Contains(buf.String(), testKey) {
		t.Fatalf("log: %s", buf.String())
	}
}

// End to end without Stremio on the PC: card, disappearance, priority text.
func TestOtherDeviceCardWithStremioClosed(t *testing.T) {
	logger.SetOutput(io.Discard)
	fakeSessionStore(t)
	saveSession(testKey)
	fd := startFakeDiscord(t)
	f := newFakeAPI(t)
	f.push("tt1", "movie", "tt1", time.Now().Add(-10*time.Second), 0, 600000, 7200000)
	cfg := defaultConfig()
	cfg.CDPPort = freePort(t)
	cfg.OtherDevices, cfg.OtherDevicesBackground = true, true
	app := NewApp(cfg, filepath.Join(t.TempDir(), "config.json"))
	app.remote.base = f.srv.URL + "/"
	app.meta.base = "http://127.0.0.1:1"
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { app.Run(stop, nil); close(done) }()
	defer func() { close(stop); <-done }()

	a := fd.next(t)
	as, _ := a["assets"].(map[string]any)
	if a["details"] != "Title tt1" || as["small_text"] != "Assistindo em outro aparelho" || as["small_image"] != defaultDevice {
		t.Fatalf("card: %v", a)
	}
	ts := a["timestamps"].(map[string]any)
	if e := time.Now().UnixMilli() - int64(ts["start"].(float64)); e < 605000 || e > 620000 {
		t.Fatalf("elapsed %d ms", e)
	}
	for end := time.Now().Add(5 * time.Second); !app.Status().OtherDevice || app.Status().Stremio; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("status: %+v", app.Status())
		}
	}
	app.remote.mu.Lock()
	app.remote.since = time.Now().Add(-10 * time.Minute) // well past the start
	app.remote.mu.Unlock()
	f.push("tt1", "movie", "tt1", time.Now(), 2*time.Second, 612000, 7200000)
	app.remote.wake <- struct{}{}
	for end := time.Now().Add(5 * time.Second); app.Status().OtherDevice; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("card still shown after the phone stopped")
		}
	}
}

// Privacy settings cover other devices too.
func TestOtherDevicePrivacy(t *testing.T) {
	logger.SetOutput(io.Discard)
	fakeSessionStore(t)
	f := newFakeAPI(t)
	now := time.Now()
	f.push("tt1", "movie", "tt1", now, 0, 600000, 7200000)
	cfg := defaultConfig()
	cfg.OtherDevices = true
	app := NewApp(cfg, filepath.Join(t.TempDir(), "config.json"))
	app.remote = newTestRemote(f)
	pollAt(t, app.remote, now)
	cfg.Privacy.Enabled = true
	b, _ := json.Marshal(app.remoteActivity(&cfg, now))
	if strings.Contains(string(b), "tt1") || strings.Contains(string(b), "outro aparelho") || strings.Contains(string(b), "device.png") || !strings.Contains(string(b), "Stremio") {
		t.Fatalf("privacy: %s", b)
	}
	cfg.Privacy.Enabled = false
	cfg.Privacy.Blacklist, cfg.Privacy.BlacklistMode = []string{"tt1"}, "hide"
	if a := app.remoteActivity(&cfg, now); a != nil {
		t.Fatalf("blacklisted title shown: %+v", a)
	}
}

// Turning the option on keeps the shortcut-mode process alive after Stremio
// closes; turning it off deletes the session and lets it leave.
func TestLifecycleOtherDevices(t *testing.T) {
	path := fakeSessionStore(t)
	var mu sync.Mutex
	var auto []bool
	autostartFn = func(on bool) error { mu.Lock(); auto = append(auto, on); mu.Unlock(); return nil }
	oldNotify := notifyFn
	notifyFn = func(string) {}
	defer func() { notifyFn = oldNotify }()

	buf, open, closeS, stop, done := lifecycleHarness(t, "launch")
	c, _ := readConfig(harnessCfgPath)
	c.OtherDevices, c.OtherDevicesBackground = true, true
	saveConfig(harnessCfgPath, c)
	saveSession("INVALIDATEDKEY1") // no network in this test: never accepted
	open()
	time.Sleep(300 * time.Millisecond)
	closeS()
	select {
	case <-done:
		t.Fatalf("left with Stremio although other_devices is on:\n%s", buf.String())
	case <-time.After(700 * time.Millisecond):
	}
	mu.Lock()
	if len(auto) == 0 || !auto[0] {
		t.Fatal("not set to start with Windows")
	}
	mu.Unlock()
	if _, err := os.Stat(path); err != nil {
		t.Fatal("session should still be stored")
	}
	stop()
	<-done

	// Switching off from the tray.
	app := NewApp(c, harnessCfgPath)
	stop2, res := make(chan struct{}), make(chan bool, 1)
	go func() { res <- app.Run(stop2, nil) }()
	app.Send(cmdToggleBackground)
	select {
	case quit := <-res:
		if quit || !app.restart {
			t.Fatalf("quit=%v restart=%v", quit, app.restart)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("session did not start over")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("session kept after turning the option off")
	}
	if auto[len(auto)-1] {
		t.Fatal("still starts with Windows")
	}
}

// Without the background option nothing stays behind: StremioRPC leaves with
// Stremio, stores no session and undoes what 2.6.1 had set up.
func TestLifecycleOtherDevicesOnlyWithStremio(t *testing.T) {
	path := fakeSessionStore(t)
	var mu sync.Mutex
	last := true
	autostartFn = func(on bool) error { mu.Lock(); last = on; mu.Unlock(); return nil }
	_, open, closeS, _, done := lifecycleHarness(t, "launch")
	c, _ := readConfig(harnessCfgPath)
	c.OtherDevices = true
	saveConfig(harnessCfgPath, c)
	saveSession(testKey) // left by 2.6.1
	open()
	time.Sleep(400 * time.Millisecond)
	closeS()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("still running after Stremio closed")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("session still stored")
	}
	mu.Lock()
	defer mu.Unlock()
	if last {
		t.Fatal("still starts with Windows")
	}
}

// run_mode always + other_devices without background: Stremio closed means
// no polling and no card.
func TestOtherDevicesNeedStremioOpen(t *testing.T) {
	logger.SetOutput(io.Discard)
	fakeSessionStore(t)
	saveSession(testKey)
	cfg := defaultConfig()
	cfg.CDPPort = freePort(t)
	cfg.OtherDevices = true
	app := NewApp(cfg, filepath.Join(t.TempDir(), "config.json"))
	if app.remote.HasSession() {
		t.Fatal("stored session used without the background option")
	}
	app.remote.SetKey(testKey) // read from Stremio while it was open
	app.refresh()              // Stremio is gone
	if app.remote.HasSession() || app.Status().OtherDevice {
		t.Fatal("still following other devices")
	}
}
