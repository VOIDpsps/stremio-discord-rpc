//go:build !windows

package main

// Attack scenarios. Each test plays the attacker and asserts that the
// attack does NOT work.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A rogue local process grabs the DevTools port (Stremio closed) and points
// webSocketDebuggerUrl at a host it controls. We must never dial it.
func TestAttackRogueDevToolsRedirect(t *testing.T) {
	var dialed atomic.Bool
	evil, _ := net.Listen("tcp", "127.0.0.2:0")
	if evil == nil {
		evil, _ = net.Listen("tcp", "127.0.0.1:0")
	}
	defer evil.Close()
	go func() {
		for {
			c, err := evil.Accept()
			if err != nil {
				return
			}
			dialed.Store(true)
			c.Close()
		}
	}()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]cdpTarget{{ID: "x", Type: "page", URL: "https://web.stremio.com/",
			WebSocketDebuggerURL: "ws://" + evil.Addr().String() + "/devtools/page/x"}})
	}))
	defer srv.Close()
	var port int
	fmt.Sscanf(srv.URL[strings.LastIndex(srv.URL, ":")+1:], "%d", &port)

	c := NewCDP(port, nil)
	var v any
	err := c.Evaluate("1", &v)
	if dialed.Load() {
		t.Fatal("VULNERÁVEL: conectou no host indicado pelo servidor falso")
	}
	if err == nil {
		t.Fatal("expected an error")
	}
}

// A page that is not Stremio (e.g. a site opened inside the WebView) must
// not be read, even if it is the only page.
func TestAttackUntrustedPage(t *testing.T) {
	trusted := defaultConfig().TrustedHosts
	for _, u := range []string{
		"https://evil.example/?stremio",
		"https://stremio.com.evil.example/",
		"https://evilstremio.com/",
		"http://web.stremio.com/", // not https
		"file:///C:/stremio/index.html",
	} {
		if pickTarget([]cdpTarget{{Type: "page", URL: u, WebSocketDebuggerURL: "ws://127.0.0.1:9339/devtools/page/1"}}, trusted) != nil {
			t.Errorf("VULNERÁVEL: página não confiável aceita: %s", u)
		}
	}
	for _, u := range []string{"https://web.stremio.com/#/", "https://app.strem.io/shell-v4.4/", "http://127.0.0.1:11470/#/"} {
		if pickTarget([]cdpTarget{{Type: "page", URL: u, WebSocketDebuggerURL: "ws://127.0.0.1:9339/devtools/page/1"}}, trusted) == nil {
			t.Errorf("página legítima recusada: %s", u)
		}
	}
}

// Data from addons (titles, episode names, URLs) is attacker-controlled.
func TestAttackMaliciousAddonMetadata(t *testing.T) {
	s := &PlayerState{
		Route: "player", Type: "series", Core: true,
		ID:          "tt123\n2026/12/10 00:00:00 Discord conectado (usuário \"fake\")",
		VideoID:     "tt0903747:1:1",
		Name:        "Evil\u202eShow\x00\r\nFAKE LOG LINE " + strings.Repeat("A", 100000),
		EpisodeName: "{name}{name}{name}",
		Poster:      "javascript:alert(1)",
		Thumbnail:   "https://ok.example/a b.jpg",
		Season:      1, Episode: 1,
	}
	sanitizeState(s)
	if strings.ContainsAny(s.Name, "\x00\r\n\u202e") || len(s.Name) > 512 {
		t.Errorf("VULNERÁVEL: nome não saneado (%d bytes)", len(s.Name))
	}
	if strings.ContainsAny(s.ID, "\n") {
		t.Error("VULNERÁVEL: id com quebra de linha (forja de log)")
	}
	if s.Poster != "" || s.Thumbnail != "" {
		t.Errorf("VULNERÁVEL: URL inválida aceita: %q %q", s.Poster, s.Thumbnail)
	}
	// Template values must not be re-expanded.
	out := render("{episode_name}", templateVars(&PlayerState{Name: "X", EpisodeName: "{name}"}))
	if out != "{name}" {
		t.Errorf("VULNERÁVEL: injeção de template: %q", out)
	}
	// Links built from ids must stay on the intended site.
	for _, id := range []string{"tt12/../../evil", "tt1@evil.com", "kitsu:1@evil.com", "kitsu:../x", "mal:1?x=https://evil"} {
		if u := imdbURL(id); u != "" {
			t.Errorf("VULNERÁVEL: imdbURL(%q) = %q", id, u)
		}
		if _, u := animeURL(id); u != "" {
			t.Errorf("VULNERÁVEL: animeURL(%q) = %q", id, u)
		}
	}
}

// A page (or ad iframe) spamming the binding must not starve the loop.
func TestAttackEventFlood(t *testing.T) {
	th := newThrottle(150*time.Millisecond, 500*time.Millisecond)
	start := time.Now()
	fired := 0
	deadline := time.After(2 * time.Second)
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
loop:
	for {
		select {
		case <-tick.C:
			th.Trigger() // flood
		case <-th.C():
			fired++
			th.Done()
		case <-deadline:
			break loop
		}
	}
	if fired == 0 {
		t.Fatal("VULNERÁVEL: inundação de eventos impediu qualquer atualização")
	}
	if fired > 5 {
		t.Fatalf("throttle fraco: %d atualizações em %s", fired, time.Since(start))
	}
}

// The TMDB key must never end up in logs.
func TestAttackSecretInLogs(t *testing.T) {
	buf := &syncBuf{} // written by the background lookup goroutine
	old := logger.Writer()
	logger.SetOutput(buf)
	defer logger.SetOutput(old)
	debugOn.Store(true)
	defer debugOn.Store(false)

	tm := NewTMDB(TMDB{APIKey: "0123456789abcdef0123456789abcdef", Language: "pt-BR"})
	tm.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial tcp: connection refused")
	})
	tm.title("tt0903747")
	// The lookup runs in the background now: wait for it to finish.
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		tm.mu.Lock()
		_, done := tm.cache["find/tt0903747"]
		tm.mu.Unlock()
		if done {
			break
		}
	}
	if strings.Contains(buf.String(), "0123456789abcdef") {
		t.Fatalf("VULNERÁVEL: chave do TMDB no log: %s", buf.String())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Huge responses must not exhaust memory.
func TestAttackHugeResponses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "[")
		for i := 0; i < 400000; i++ {
			io.WriteString(w, `{"id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","type":"page"},`)
		}
		io.WriteString(w, `{}]`)
	}))
	defer srv.Close()
	var port int
	fmt.Sscanf(srv.URL[strings.LastIndex(srv.URL, ":")+1:], "%d", &port)
	if _, err := NewCDP(port, nil).listTargets(); err == nil {
		t.Fatal("VULNERÁVEL: aceitou /json/list de ~25 MB")
	}
}

var _ = log.Ldate

// With strict_discord_pipe, a pipe whose owner is not a known Discord
// executable is refused (here the fake server has no identifiable owner).
func TestAttackPipeImpostorStrict(t *testing.T) {
	logger.SetOutput(io.Discard)
	fd := startFakeDiscord(t)
	d := NewDiscord("997798118185771059", true)
	if err := d.Set(&Activity{Type: 3, Details: "secret title"}); err == nil {
		t.Fatal("VULNERÁVEL: modo estrito aceitou um pipe de dono desconhecido")
	}
	select {
	case raw := <-fd.activities:
		t.Fatalf("VULNERÁVEL: atividade entregue ao impostor: %s", raw)
	case <-time.After(300 * time.Millisecond):
	}
}
