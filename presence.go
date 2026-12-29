package main

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const activityWatching = 3

// Tracker keeps state between updates: pause detection (fallback when the
// page hook is not available), stable timestamps and idle timers.
type Tracker struct {
	key          string
	wasPaused    bool // paused state of the previous update
	durKey       string
	dur          float64 // longest duration seen for durKey (ms)
	lastTime     float64
	lastMove     time.Time
	startMS      int64
	pausedSince  time.Time
	menuSince    time.Time // when the current stretch in the menu began
	sessionStart time.Time // when Stremio was opened
	watched      bool      // something was played since Stremio opened
}

func NewTracker() *Tracker { return &Tracker{} }

// stremioOpened sets the menu timer to when Stremio was opened: the process
// start time (or, without it, the page's load time) if it looks valid,
// otherwise the moment it was detected.
func (t *Tracker) stremioOpened(openedAtMS int64, now time.Time) {
	if openedAtMS > 0 && openedAtMS <= now.UnixMilli() && now.Sub(time.UnixMilli(openedAtMS)) < 7*24*time.Hour {
		t.sessionStart = time.UnixMilli(openedAtMS)
		return
	}
	t.sessionStart = now
}

func (t *Tracker) isPaused(s *PlayerState, now time.Time) bool {
	key := s.Type + "/" + s.ID + "/" + s.VideoID
	if key != t.key {
		t.key, t.lastTime, t.lastMove, t.startMS = key, s.Time, now, 0
		if s.Paused != nil {
			return *s.Paused
		}
		return false
	}
	if s.Time != t.lastTime {
		t.lastTime, t.lastMove = s.Time, now
	}
	if s.Paused != nil {
		return *s.Paused
	}
	if !s.Core || s.Duration <= 0 {
		return false // no clock information: assume playing
	}
	// The core updates the time offset roughly every second while playing.
	return now.Sub(t.lastMove) >= 3*time.Second
}

// timestamps follows time_display. Start is kept stable while the playback
// position is consistent, so Discord isn't updated just because ms moved.
//
// tolerance is how far the derived start may drift before it is re-sent:
// 3 s while playing (catches seeks); while paused the clock Discord shows
// keeps running on its own (paused_timer "clock"), so it is re-sent once it has drifted ≥8 s
// (about every 8-10 s, depending on poll_interval and the re-anchor timer).
func (t *Tracker) timestamps(mode string, s *PlayerState, now time.Time, tolerance int64) *Timestamps {
	if mode == "none" || !s.Core || s.Time <= 0 && s.Duration <= 0 {
		return nil
	}
	start := now.UnixMilli() - int64(s.Time)
	if t.startMS != 0 && abs64(start-t.startMS) < tolerance {
		start = t.startMS
	}
	t.startMS = start
	end := int64(0)
	if s.Duration > s.Time {
		end = start + int64(s.Duration)
	}
	switch mode {
	case "elapsed":
		return &Timestamps{Start: start}
	case "remaining":
		if end == 0 {
			return &Timestamps{Start: start}
		}
		return &Timestamps{End: end}
	}
	return &Timestamps{Start: start, End: end}
}

func (t *Tracker) reset() {
	t.key, t.startMS, t.pausedSince, t.wasPaused = "", 0, time.Time{}, false
}

// stremioClosed forgets everything tied to the Stremio session.
func (t *Tracker) stremioClosed() {
	t.reset()
	t.sessionStart, t.menuSince, t.watched = time.Time{}, time.Time{}, false
	t.durKey, t.dur = "", 0
}

// duration fills a missing playback duration: the longest value Stremio
// reported for this video (it sometimes reports 0 for a while), else the
// catalog runtime ("121 min"), so the progress bar still has an end.
func (t *Tracker) duration(s *PlayerState) {
	key := s.ID + "/" + s.VideoID
	if key != t.durKey {
		t.durKey, t.dur = key, 0
	}
	if s.Duration > t.dur {
		t.dur = s.Duration
	}
	switch {
	case s.Duration > 0:
	case t.dur > 0:
		s.Duration = t.dur
	default:
		if d := parseRuntime(s.Runtime); d > 0 {
			s.Duration, s.DurationEstimated = d, true
		}
	}
	if s.Duration > 0 && s.Duration < s.Time {
		s.Duration = s.Time // runtime estimate shorter than reality: never show a finished bar
	}
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// BuildPlayer creates the activity for the player screen. nil = clear.
func BuildPlayer(cfg *Config, s *PlayerState, tr *Tracker, now time.Time) *Activity {
	tx := textsFor(cfg)
	tr.menuSince = time.Time{}
	tr.watched = true
	tr.duration(s)
	paused := tr.isPaused(s, now)
	if paused != tr.wasPaused {
		// Play↔pause: anchor the clock to the exact position right away
		// instead of keeping a start that only drifted within tolerance.
		tr.startMS = 0
		tr.wasPaused = paused
	}
	if paused {
		if tr.pausedSince.IsZero() {
			tr.pausedSince = now
		}
		if !cfg.ShowWhenPaused {
			return nil
		}
		if m := cfg.ClearPausedAfterMin; m > 0 && now.Sub(tr.pausedSince) >= time.Duration(m)*time.Minute {
			return nil
		}
	} else {
		tr.pausedSince = time.Time{}
	}

	if p := &cfg.Privacy; p.Enabled || p.hiddenType(s.Type) || p.blacklisted(s.ID, s.Name) {
		if !p.Enabled && p.BlacklistMode == "hide" && p.blacklisted(s.ID, s.Name) {
			return nil
		}
		return buildPrivate(cfg, paused, tr, now)
	}

	vars := templateVars(s)
	a := &Activity{
		Type:              activityWatching,
		StatusDisplayType: statusDisplay(cfg.StatusDisplay),
		Details:           fit(render(tx.Details, vars), 128, "Stremio"),
		Assets: &Assets{
			LargeImage: imageOr(s.Poster, cfg.Images.Logo),
			LargeText:  fit(render(tx.LargeText, vars), 128, ""),
		},
	}
	if cfg.ActivityName != "" {
		a.Name = fit(render(cfg.ActivityName, vars), 128, "")
	}
	if cfg.LargeImage == "episode" && s.Thumbnail != "" {
		a.Assets.LargeImage = imageOr(s.Thumbnail, a.Assets.LargeImage)
	}

	switch {
	case s.Type != "series":
		a.State = fit(render(tx.StateMovie, vars), 128, "")
	default:
		a.State = fit(seriesState(cfg, s, vars), 128, "")
		if cfg.ShowEpisodeProgress && s.Episode > 0 && s.SeasonEps >= s.Episode {
			a.Party = &Party{ID: "stremio:" + s.VideoID, Size: [2]int{s.Episode, s.SeasonEps}}
		}
	}

	if paused {
		a.Assets.SmallImage = cfg.Images.Paused
		a.Assets.SmallText = fit(render(tx.Paused, vars), 128, msgIn(resolveLang(cfg.Language), mPausedShort))
		if s.Time <= 0 { // position unknown: no "--:--"
			a.Assets.SmallText = msgIn(resolveLang(cfg.Language), mPausedShort)
		}
		switch cfg.PausedTimer {
		case "clock":
			a.Timestamps = tr.timestamps(cfg.TimeDisplay, s, now, 8000)
		case "text", "frozen":
			at := a.Assets.SmallText // "Paused at 44:20 of 2:39:00"
			if s.Time > 0 && s.Duration <= 0 {
				at = msgIn(resolveLang(cfg.Language), mPausedAt, clock(s.Time))
			}
			a.State = fit(strings.TrimSuffix(at+" · "+a.State, " · "), 128, at)
			since := tr.pausedSince.UnixMilli()
			a.Timestamps = &Timestamps{Start: since} // time since the pause
			if cfg.PausedTimer == "frozen" && s.Time > 0 {
				// Discord stops the clock only when the end has passed, and
				// shows that end as the total.
				a.Timestamps = &Timestamps{Start: since - int64(s.Time), End: since}
			}
		}
	} else {
		small := cfg.Images.badge(cfg.Images.Playing, defaultPlaying)
		if cfg.ShowEpisodeThumb && s.Type == "series" && s.Thumbnail != "" {
			small = imageOr(s.Thumbnail, small)
		}
		a.Assets.SmallImage = small
		a.Assets.SmallText = fit(tx.Playing, 128, "")
		a.Timestamps = tr.timestamps(cfg.TimeDisplay, s, now, 3000)
	}

	// Clickable title / episode line / poster.
	info := imdbURL(s.ID)
	site, animeLink := animeURL(s.ID)
	if info == "" {
		info = animeLink
	}
	stremio := stremioURL(cfg.LinkTarget, s.Type, s.ID, s.VideoID)
	webLink := stremioURL("web", s.Type, s.ID, s.VideoID)
	a.DetailsURL = info
	a.StateURL = webLink
	a.Assets.LargeURL = webLink

	if cfg.ShowButtons {
		switch {
		case imdbURL(s.ID) != "":
			a.Buttons = append(a.Buttons, Button{Label: fit(tx.ButtonInfo, 32, "IMDb"), URL: info})
		case animeLink != "":
			label := render(tx.ButtonAnime, map[string]string{"{site}": site})
			a.Buttons = append(a.Buttons, Button{Label: fit(label, 32, site), URL: animeLink})
		}
		if stremio != "" {
			a.Buttons = append(a.Buttons, Button{Label: fit(tx.ButtonStremio, 32, "Stremio"), URL: stremio})
		}
	}
	return a
}

// buildPrivate is the privacy-mode activity: no title, art or links.
func buildPrivate(cfg *Config, paused bool, tr *Tracker, now time.Time) *Activity {
	tx := textsFor(cfg)
	a := &Activity{
		Type:              activityWatching,
		StatusDisplayType: statusDisplay("name"),
		Details:           fit(tx.Privacy, 128, "Stremio"),
		Assets: &Assets{LargeImage: cfg.Images.Logo, LargeText: "Stremio",
			SmallImage: firstNonEmpty(cfg.Images.Private, defaultPrivate), SmallText: "Stremio"},
	}
	if paused {
		a.Assets.SmallImage = cfg.Images.Paused
		a.Assets.SmallText = msgIn(resolveLang(cfg.Language), mPausedShort) // no position: text.paused may hold {position}
	}
	// Same clock playing or paused: time in Stremio. Without timestamps
	// Discord would count from the pause instead.
	if !tr.sessionStart.IsZero() {
		a.Timestamps = &Timestamps{Start: tr.sessionStart.UnixMilli()}
	}
	return a
}

// BuildMenu creates the activity for any non-player screen. nil = clear.
func BuildMenu(cfg *Config, s *PlayerState, tr *Tracker, now time.Time) *Activity {
	tx := textsFor(cfg)
	tr.reset()
	if !cfg.ShowInMenu {
		return nil
	}
	if tr.menuSince.IsZero() {
		tr.menuSince = now
	}
	if m := cfg.ClearMenuAfterMin; m > 0 && now.Sub(tr.menuSince) >= time.Duration(m)*time.Minute {
		return nil
	}
	a := &Activity{
		Type:              activityWatching,
		StatusDisplayType: statusDisplay("name"),
		Details:           fit(tx.MenuDetails, 128, "Stremio"),
		State:             fit(tx.MenuState, 128, ""),
		Timestamps:        menuTimestamps(tr),
		Assets:            &Assets{LargeImage: cfg.Images.Logo, LargeText: "Stremio"},
	}
	p := &cfg.Privacy
	if s != nil && s.Route == "detail" && s.Name != "" && !p.Enabled && !p.hiddenType(s.Type) && !p.blacklisted(s.ID, s.Name) {
		a.Details = fit(tx.DetailPage, 128, "Stremio")
		a.State = fit(s.Name, 128, "")
		a.Assets.LargeImage = imageOr(s.Poster, cfg.Images.Logo)
		a.Assets.LargeText = fit(s.Name, 128, "")
		a.Assets.LargeURL = stremioURL("web", s.Type, s.ID, "")
		a.Assets.SmallImage = cfg.Images.badge(cfg.Images.Menu, defaultMenu)
		a.Assets.SmallText = "Stremio"
	}
	return a
}

// menuTimestamps: time in the menu. Right after Stremio opens, browsing
// began when Stremio opened; after watching something, it begins when the
// player was left (not when Stremio opened, which would add the whole
// movie to the menu time).
func menuTimestamps(tr *Tracker) *Timestamps {
	start := tr.sessionStart
	if tr.watched {
		start = tr.menuSince
	}
	if start.IsZero() {
		return nil
	}
	return &Timestamps{Start: start.UnixMilli()}
}

func seriesState(cfg *Config, s *PlayerState, vars map[string]string) string {
	tx := textsFor(cfg)
	switch {
	case s.Season == 0 && s.Episode == 0:
		return firstNonEmpty(s.EpisodeName, s.Title)
	case s.Season == 0:
		return render(tx.StateAnime, vars)
	}
	return render(tx.StateSeries, vars)
}

func templateVars(s *PlayerState) map[string]string {
	name := firstNonEmpty(s.Name, s.Title, "Stremio")
	return map[string]string{
		"{name}":         name,
		"{year}":         s.Year,
		"{season}":       itoaOrEmpty(s.Season),
		"{episode}":      itoaOrEmpty(s.Episode),
		"{episode_name}": s.EpisodeName,
		"{type}":         s.Type,
		"{title}":        s.Title,
		"{position}":     clock(s.Time),
		"{duration}":     clock(s.Duration),
	}
}

func itoaOrEmpty(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// render substitutes placeholders and tidies leftovers of empty values
// such as "Name ()" or "T1:E2 · ".
func render(tpl string, vars map[string]string) string {
	// One pass: values (which may come from addons) are never re-expanded.
	pairs := make([]string, 0, 2*len(vars))
	for k, v := range vars {
		pairs = append(pairs, k, v)
	}
	tpl = strings.NewReplacer(pairs...).Replace(tpl)
	for _, junk := range []string{"()", "[]", "( )"} {
		tpl = strings.ReplaceAll(tpl, junk, "")
	}
	return strings.Trim(tpl, " ·•-|:–—")
}

// fit enforces Discord's 2..max character limits (counted in runes).
func fit(s string, limit int, fallback string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) < 2 {
		s = fallback
	}
	if s == "" {
		return ""
	}
	if utf8.RuneCountInString(s) < 2 {
		s += " "
	}
	if utf8.RuneCountInString(s) > limit {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:limit-1])) + "…"
	}
	return s
}

func imageOr(u, fallback string) string {
	if strings.HasPrefix(u, "https://") && len(u) <= 256 {
		return u
	}
	return fallback
}

func statusDisplay(mode string) *int {
	v := 0
	switch mode {
	case "state":
		v = 1
	case "details":
		v = 2
	}
	return &v
}

var imdbIDRe = regexp.MustCompile(`^tt[0-9]{1,10}$`)

func imdbURL(id string) string {
	if imdbIDRe.MatchString(id) {
		return "https://www.imdb.com/title/" + id + "/"
	}
	return ""
}

func stremioURL(target, typ, id, videoID string) string {
	if typ == "" || id == "" {
		return ""
	}
	path := "/detail/" + url.PathEscape(typ) + "/" + url.PathEscape(id)
	if videoID != "" && videoID != id {
		path += "/" + url.PathEscape(videoID)
	}
	if target == "app" {
		return "stremio://" + path
	}
	u := "https://web.stremio.com/#" + path
	if len(u) > 512 {
		return ""
	}
	return u
}
