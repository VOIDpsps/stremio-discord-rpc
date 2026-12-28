package main

import (
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// Trust: which DevTools pages may be read.
// ---------------------------------------------------------------------------

// defaultTrustedHosts are the origins Stremio's UI is served from. Entries
// are "host" (https, the host or any subdomain of it) or "host:port"
// (http or https, exact host and port — for local UIs).
var defaultTrustedHosts = []string{"stremio.com", "strem.io", "127.0.0.1:11470", "localhost:11470"}

// trustedPage reports whether rawURL belongs to Stremio's UI.
func trustedPage(rawURL string, trusted []string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, t := range trusted {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			continue
		}
		if strings.Contains(t, ":") { // exact host:port, http allowed (loopback UIs)
			if (u.Scheme == "http" || u.Scheme == "https") && strings.ToLower(u.Host) == t {
				return true
			}
			continue
		}
		if u.Scheme == "https" && (host == t || strings.HasSuffix(host, "."+t)) {
			return true
		}
	}
	return false
}

// loopbackWS reports whether a webSocketDebuggerUrl points back to the same
// local DevTools port (a rogue server could point it anywhere).
func loopbackWS(raw string, port int) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "ws" || u.User != nil {
		return false
	}
	h := u.Hostname()
	if h != "127.0.0.1" && h != "localhost" && h != "[::1]" && h != "::1" {
		return false
	}
	return u.Port() == itoaPort(port) && strings.HasPrefix(u.Path, "/devtools/")
}

func itoaPort(p int) string {
	if p <= 0 {
		return ""
	}
	var b [8]byte
	i := len(b)
	for p > 0 {
		i--
		b[i] = byte('0' + p%10)
		p /= 10
	}
	return string(b[i:])
}

// ---------------------------------------------------------------------------
// Sanitizing data that comes from the page / addons (attacker-controlled).
// ---------------------------------------------------------------------------

const maxText = 512

// cleanText removes control characters, bidi overrides and zero-width
// characters (spoofing / log forging) and caps the length.
func cleanText(s string) string {
	if s == "" {
		return s
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			r = ' '
		case unicode.IsControl(r),
			r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, // bidi
			r == 0x200B || r == 0x200C || r == 0x200D || r == 0xFEFF || r == 0x2060: // zero width
			continue
		}
		b.WriteRune(r)
		if n++; n >= maxText {
			break
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]{1,64}(:[A-Za-z0-9_.\-]{1,64}){0,3}$`)

// cleanID keeps ids like tt0903747, tt0903747:1:2, kitsu:7442:5.
func cleanID(s string) string {
	if idRe.MatchString(s) {
		return s
	}
	return ""
}

// cleanImageURL accepts only plain https URLs short enough for Discord.
func cleanImageURL(s string) string {
	if s == "" || len(s) > 256 || strings.ContainsAny(s, " \t\r\n\"'<>\\") {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	return s
}

var typeRe = regexp.MustCompile(`^[a-z]{1,16}$`)
var routeRe = regexp.MustCompile(`^[a-z_\-]{1,32}$`)

// sanitizeState cleans every field read from Stremio's page.
func sanitizeState(s *PlayerState) {
	if !routeRe.MatchString(s.Route) {
		s.Route = "board"
	}
	if !typeRe.MatchString(s.Type) {
		s.Type = ""
	}
	s.ID, s.VideoID = cleanID(s.ID), cleanID(s.VideoID)
	s.Error, s.HookError, s.Runtime = cleanText(s.Error), cleanText(s.HookError), cleanText(s.Runtime)
	s.Title, s.Name, s.Year = cleanText(s.Title), cleanText(s.Name), cleanText(s.Year)
	s.EpisodeName = cleanText(s.EpisodeName)
	s.Poster, s.Thumbnail, s.Background = cleanImageURL(s.Poster), cleanImageURL(s.Thumbnail), cleanImageURL(s.Background)
	clampInt := func(v *int, max int) {
		if *v < 0 || *v > max {
			*v = 0
		}
	}
	clampInt(&s.Season, 1000)
	clampInt(&s.Episode, 100000)
	clampInt(&s.SeasonEps, 100000)
	clampF := func(v *float64) {
		if *v < 0 || *v > 7*24*3600*1000 || *v != *v {
			*v = 0
		}
	}
	clampF(&s.Time)
	clampF(&s.Duration)
}

// ---------------------------------------------------------------------------
// Event throttle: coalesces bursts and caps the refresh rate, so a page
// flooding the binding can neither starve nor overload the main loop.
// ---------------------------------------------------------------------------

type throttle struct {
	delay, minGap time.Duration
	timer         *time.Timer
	pending       bool
	last          time.Time
}

func newThrottle(delay, minGap time.Duration) *throttle {
	t := &throttle{delay: delay, minGap: minGap, timer: time.NewTimer(time.Hour)}
	t.timer.Stop()
	return t
}

// Trigger schedules one refresh; further triggers before it fires are
// merged into it (the timer is NOT pushed back, unlike a debounce).
func (t *throttle) Trigger() {
	if t.pending {
		return
	}
	t.pending = true
	wait := t.delay
	if gap := t.minGap - time.Since(t.last); gap > wait {
		wait = gap
	}
	t.timer.Reset(wait)
}

func (t *throttle) C() <-chan time.Time { return t.timer.C }

// Done must be called after the refresh ran.
func (t *throttle) Done() { t.pending, t.last = false, time.Now() }

// ---------------------------------------------------------------------------
// Secrets.
// ---------------------------------------------------------------------------

var apiKeyRe = regexp.MustCompile(`(?i)(api_key=)[^&\s"]+`)

// redact removes secrets from strings destined for logs.
func redact(s string) string { return apiKeyRe.ReplaceAllString(s, "${1}***") }
