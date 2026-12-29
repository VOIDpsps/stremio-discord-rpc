package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Commands sent by the tray icon to the main loop.
type command int

const (
	cmdTogglePause command = iota
	cmdTogglePrivacy
	cmdToggleMenu
	cmdReloadConfig
	cmdDiagnose
	cmdQuit
	cmdToggleDevices
	cmdToggleSkip
	cmdToggleBackground

	// cmdSetLang+0 sets "auto"; cmdSetLang+1+i sets supportedLangs[i].
	cmdSetLang command = 100
)

// langCommand returns the command that selects lang ("auto" or one of
// supportedLangs).
func langCommand(lang string) command {
	for i, l := range supportedLangs {
		if l == lang {
			return cmdSetLang + 1 + command(i)
		}
	}
	return cmdSetLang
}

// Status is what the tray shows and what status.json contains (the
// diagnostics read it to tell what the running instance is doing).
type Status struct {
	Version     string    `json:"version"`
	UpdatedAt   time.Time `json:"updated_at"`
	Stremio     bool      `json:"stremio_open"`
	Realtime    bool      `json:"realtime_events"`
	Discord     bool      `json:"discord_connected"`
	DiscordUser string    `json:"discord_user,omitempty"`
	PausedByYou bool      `json:"paused_by_user"`
	PausedUntil time.Time `json:"paused_until,omitempty"`
	Privacy     bool      `json:"privacy_mode"`
	ShowInMenu  bool      `json:"show_in_menu"`
	OtherDevice bool      `json:"other_device"` // the card shows another device
	Route       string    `json:"route,omitempty"`
	Summary     string    `json:"summary"`
	LastError   string    `json:"last_error,omitempty"`
	Activity    *Activity `json:"activity"`
}

type App struct {
	cfgPath string
	dir     string

	mu     sync.Mutex // guards cfg and status
	cfg    Config
	status Status

	discord *Discord
	cdp     *CDP
	meta    *Cinemeta
	tmdb    *TMDBClient
	tracker *Tracker

	remote      *Remote  // other devices; nil when off
	remoteTrack *Tracker // timestamps of the other device's playback
	sessionAt   time.Time
	remoteShown bool
	restart     bool // the session must start over (other_devices changed)

	skip      *SkipClient
	skipRef   skipRef // episode in the player at the last read
	skipVideo string
	skipDur   float64

	pausedUntil    time.Time
	reanchor       *time.Timer // re-syncs Discord's clock while the video is paused
	retry          *time.Timer // re-sends after Discord's rate limit window
	failures       int         // consecutive failed reads of Stremio
	lastDiscordErr string
	lastStatusErr  string
	lastHookErr    string
	metaReady      chan struct{} // metadata fetched in the background
	stremioUp      bool
	lastErr        string
	lastStatus     string
	cmds           chan command
	onStatus       func(Status) // tray refresh hook
}

func NewApp(cfg Config, cfgPath string) *App {
	a := &App{
		cfgPath:   cfgPath,
		dir:       filepath.Dir(cfgPath),
		cfg:       cfg,
		discord:   NewDiscord(cfg.ClientID, cfg.StrictDiscordPipe),
		cdp:       NewCDP(cfg.CDPPort, cfg.TrustedHosts),
		meta:      NewCinemeta(),
		tmdb:      NewTMDB(tmdbConfig(&cfg)),
		tracker:   NewTracker(),
		cmds:      make(chan command, 8),
		reanchor:  stoppedTimer(),
		retry:     stoppedTimer(),
		metaReady: make(chan struct{}, 1),
	}
	a.remoteTrack = NewTracker()
	a.skip = NewSkipClient(a.metaReady)
	if cfg.OtherDevices {
		key := ""
		if cfg.background() {
			key = loadSession()
		}
		a.remote = NewRemote(key, a.metaReady)
	}
	return a
}

func stoppedTimer() *time.Timer {
	t := time.NewTimer(time.Hour)
	t.Stop()
	return t
}

func (a *App) Config() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

func (a *App) Status() Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.status
}

func (a *App) Send(c command) {
	select {
	case a.cmds <- c:
	default:
	}
}

// Run is one session. It returns when Stremio closes (ended; quit=false),
// when other_devices was switched (a.restart), or when the user quits /
// --stop is used (quit=true). ended may be nil.
func (a *App) Run(stop, ended <-chan struct{}) (quit bool) {
	// Close the clients current at exit (apply() may have replaced them).
	defer func() { a.discord.Close(); a.cdp.Close() }()
	a.meta.notify = a.metaReady
	if a.tmdb != nil {
		a.tmdb.notify = a.metaReady
	}

	cfg := a.Config()
	ticker := time.NewTicker(time.Duration(cfg.PollInterval) * time.Second)
	defer ticker.Stop()
	// Events are coalesced: first one schedules a refresh 150 ms later and
	// refreshes are at least 400 ms apart, however much the page pings.
	events := newThrottle(150*time.Millisecond, 400*time.Millisecond)

	if a.remote != nil {
		a.remote.Start()
		defer a.remote.Stop()
	}

	a.refresh()
	for {
		select {
		case <-stop:
			logf("encerrando")
			a.discord.Close()
			return true
		case <-ended:
			a.discord.Close() // presence disappears with Stremio
			return false
		case <-ticker.C:
			a.refresh()
		case why := <-a.cdp.Events:
			debugf("evento da página: %s", cleanText(why))
			events.Trigger()
		case <-events.C():
			a.refresh()
			events.Done()
		case <-a.reanchor.C:
			a.refresh()
		case <-a.retry.C:
			a.refresh()
		case <-a.metaReady:
			a.refresh() // titles/posters/runtime arrived from Cinemeta/TMDB
		case c := <-a.cmds:
			if a.handle(c) {
				return true
			}
			if a.restart {
				return false
			}
			ticker.Reset(time.Duration(a.Config().PollInterval) * time.Second)
		}
	}
}

// handle runs a tray command; true means quit.
func (a *App) handle(c command) bool {
	switch c {
	case cmdQuit:
		logf("encerrado pelo menu da bandeja")
		a.discord.Close()
		return true
	case cmdTogglePause:
		if time.Now().Before(a.pausedUntil) {
			a.pausedUntil = time.Time{}
			logf("Rich Presence retomado")
		} else {
			a.pausedUntil = time.Now().Add(time.Hour)
			logf("Rich Presence pausado por 1 hora")
		}
	case cmdTogglePrivacy:
		a.toggle(func(c *Config) *bool { return &c.Privacy.Enabled }, "modo privacidade")
	case cmdToggleMenu:
		a.toggle(func(c *Config) *bool { return &c.ShowInMenu }, "mostrar no menu")
	case cmdToggleSkip:
		a.toggle(func(c *Config) *bool { return &c.SkipButton }, "botão de pular abertura")
	case cmdToggleBackground:
		if !a.Config().OtherDevices {
			return false // greyed out in the menu
		}
		was := a.Config().background()
		a.toggle(func(c *Config) *bool { return &c.OtherDevicesBackground }, "outros aparelhos com o Stremio fechado")
		if on := a.Config().background(); on != was {
			a.otherDevicesChanged()
			if on {
				go notifyFn(T(mBackgroundOn))
			}
			return false
		}
	case cmdToggleDevices:
		was := a.Config().OtherDevices
		a.toggle(func(c *Config) *bool { return &c.OtherDevices }, "outros aparelhos")
		if on := a.Config().OtherDevices; on != was {
			a.otherDevicesChanged()
			if on {
				msg := mDevicesOn
				if a.Config().background() { // it was already on underneath
					msg = mBackgroundOn
				}
				go notifyFn(T(msg))
			}
			return false
		}
	case cmdReloadConfig:
		cfg, err := loadConfig(a.cfgPath)
		if err != nil {
			notifyFn(T(mConfigInvalid, err))
			return false
		}
		a.apply(cfg)
		logf("configurações recarregadas")
	case cmdDiagnose:
		go func() { notifyFn(formatDiagnosis(runDiagnosis(a.Config(), a.dir, true))) }()
		return false
	default:
		if i := int(c - cmdSetLang); i >= 0 && i <= len(supportedLangs) {
			lang := "auto"
			if i > 0 {
				lang = supportedLangs[i-1]
			}
			a.setLanguage(lang)
		}
	}
	a.refresh()
	return false
}

// toggle flips a boolean setting and persists it. If config.json cannot be
// written the change is undone and the user told — otherwise e.g. privacy
// mode would silently turn itself off again at the next Stremio session.
func (a *App) toggle(field func(*Config) *bool, name string) {
	a.mu.Lock()
	f := field(&a.cfg)
	*f = !*f
	cfg := a.cfg
	a.mu.Unlock()
	if err := saveConfig(a.cfgPath, cfg); err != nil {
		a.mu.Lock()
		*field(&a.cfg) = !*f
		a.mu.Unlock()
		logf("não foi possível salvar %s: %v", name, err)
		go notifyFn(T(mSaveFailed, err))
		return
	}
	logf("%s: %v", name, *field(&cfg))
}

// setLanguage switches the card and interface language and persists it; if
// config.json cannot be written the old language is kept and the user told.
func (a *App) setLanguage(lang string) {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	old := cfg.Language
	cfg.Language = lang
	if err := saveConfig(a.cfgPath, cfg); err != nil {
		logf("não foi possível salvar o idioma: %v", err)
		go notifyFn(T(mSaveFailed, err))
		return
	}
	a.apply(cfg)
	logf("idioma: %s → %s (%s)", old, lang, resolveLang(lang))
}

// apply swaps in a new config, rebuilding clients whose settings changed.
func (a *App) apply(cfg Config) {
	a.mu.Lock()
	old := a.cfg
	a.cfg = cfg
	a.mu.Unlock()
	debugOn.Store(cfg.Debug || debugOn.Load())
	if cfg.ClientID != old.ClientID || cfg.StrictDiscordPipe != old.StrictDiscordPipe {
		a.discord.Close()
		a.discord = NewDiscord(cfg.ClientID, cfg.StrictDiscordPipe)
	}
	if cfg.CDPPort != old.CDPPort || strings.Join(cfg.TrustedHosts, ",") != strings.Join(old.TrustedHosts, ",") {
		a.cdp.Close()
		a.cdp = NewCDP(cfg.CDPPort, cfg.TrustedHosts)
	}
	setUILang(cfg.Language)
	if cfg.OtherDevices != old.OtherDevices || cfg.background() != old.background() {
		a.otherDevicesChanged()
	}
	if tmdbConfig(&cfg) != tmdbConfig(&old) {
		a.tmdb = NewTMDB(tmdbConfig(&cfg))
		if a.tmdb != nil {
			a.tmdb.notify = a.metaReady
		}
	}
}

// otherDevicesChanged applies the new other_devices values outside this
// session (stored key, start with Windows) and asks for a new session,
// since the setting decides whether StremioRPC outlives Stremio.
func (a *App) otherDevicesChanged() {
	cfg := a.Config()
	syncOtherDevices(&cfg)
	a.restart = true
}

// syncOtherDevices makes the stored session and the start with Windows match
// the setting. In the auto/always modes install.bat owns the latter.
func syncOtherDevices(cfg *Config) {
	if !cfg.background() {
		if err := deleteSession(); err != nil {
			logf("não foi possível apagar a sessão guardada: %v", err)
		}
	}
	if cfg.RunMode == "launch" {
		if err := autostartFn(cfg.background()); err != nil && !errors.Is(err, errUnsupported) {
			logf("iniciar com o Windows (%v): %v", cfg.background(), err)
		}
	}
}

// captureSession keeps the session in use equal to the one signed in to
// Stremio on this PC (checked when Stremio opens and once a minute). It is
// stored only for other_devices_background.
func (a *App) captureSession(cfg *Config, now time.Time) {
	if a.remote == nil || now.Sub(a.sessionAt) < time.Minute {
		return
	}
	a.sessionAt = now
	var s struct{ State, Key string }
	if err := a.cdp.Evaluate(sessionJS, &s); err != nil {
		debugf("sessão do Stremio: %v", err)
		return
	}
	switch {
	case s.State == "in" && validSessionKey(s.Key):
		if a.remote.SetKey(s.Key) {
			if cfg.background() {
				if err := saveSession(s.Key); err != nil {
					logf("não foi possível guardar a sessão do Stremio: %v", err)
					return
				}
			}
			logf("outros aparelhos: conta do Stremio conectada")
		}
	case s.State == "out":
		if a.remote.SetKey("") {
			logf("outros aparelhos: conta do Stremio desconectada")
		}
		if err := deleteSession(); err != nil {
			logf("não foi possível apagar a sessão guardada: %v", err)
		}
	}
}

// remoteActivity is the card for what another device plays, or nil.
func (a *App) remoteActivity(cfg *Config, now time.Time) *Activity {
	if a.remote == nil {
		return nil
	}
	st, since := a.remote.Current(now)
	if st == nil {
		a.remoteTrack.reset()
		return nil
	}
	sanitizeState(st)
	if st.ID == "" {
		return nil
	}
	a.meta.enrich(st)
	a.tmdb.localize(st)
	sanitizeState(st)
	a.remoteTrack.sessionStart = since
	act := BuildPlayer(cfg, st, a.remoteTrack, now)
	// Not on the privacy card, which says nothing about how it is watched.
	if act != nil && act.Assets.SmallImage == cfg.Images.badge(cfg.Images.Playing, defaultPlaying) {
		act.Assets.SmallImage = firstNonEmpty(cfg.Images.Device, defaultDevice)
	}
	if act != nil && act.DetailsURL+act.StateURL != "" && cfg.Text.Playing == "" {
		act.Assets.SmallText = msgIn(resolveLang(cfg.Language), mOnOtherDevice)
	}
	return act
}

// skipJS hands hook.js the segments of the episode in the player.
func (a *App) skipJS(cfg *Config) string {
	var segs []skipSegment
	if cfg.SkipButton && a.skipVideo != "" {
		segs = a.skip.Get(a.skipRef, a.skipDur)
	}
	return skipCall(a.skipVideo, segs, resolveLang(cfg.Language))
}

// noteEpisode remembers what is in the player for the next skipJS.
func (a *App) noteEpisode(cfg *Config, st *PlayerState) {
	ref, ok := skipRefFor(st)
	if !ok || !cfg.SkipButton {
		a.skipVideo = ""
		return
	}
	a.skipRef, a.skipVideo, a.skipDur = ref, st.VideoID, st.Duration
	if st.DurationEstimated {
		a.skipDur = 0
	}
	a.skip.Get(ref, a.skipDur) // start the lookup now
}

// send delivers the activity to Discord.
func (a *App) send(act *Activity) {
	switch err := a.discord.Set(act); {
	case err == nil:
		a.lastDiscordErr = ""
	case errors.Is(err, errRateLimited):
		a.retry.Reset(a.discord.RetryIn()) // the latest activity goes out then
	default:
		if msg := err.Error(); msg != a.lastDiscordErr {
			logf("Discord: %v", err) // deduplicated: repeats only when the reason changes
			a.lastDiscordErr = msg
		}
	}
}

func (a *App) refresh() {
	cfg := a.Config()
	now := time.Now()

	if now.Before(a.pausedUntil) {
		a.discord.Close()
		a.remoteShown = false
		a.setStatus(cfg, nil, T(mStatusPausedUntil, a.pausedUntil.Format("15:04")))
		return
	}

	expr := collectJS
	if cfg.Realtime {
		expr = hookSource(cfg.TrustedHosts) + ";\n" + a.skipJS(&cfg) + collectJS
	}
	var st PlayerState
	// Evaluate refuses (without running anything) when the browser reports
	// that the tab is not on a trusted Stremio origin; the connection stays
	// open so navigating back is noticed instantly.
	err := a.cdp.Evaluate(expr, &st)
	sanitizeState(&st)
	if err != nil {
		var untrusted ErrUntrustedPage
		a.failures++
		// One timeout, a reload in progress or a hiccup must not tear the
		// session down (the card would blink and the timer restart). Only
		// give up after 3 failures in a row — or at once when the tab shows
		// a page that is not Stremio.
		if a.stremioUp && a.failures < 3 && !errors.As(err, &untrusted) && !(cfg.background() && stremioGone()) {
			debugf("falha temporária ao ler o Stremio (%d/3): %v", a.failures, err)
			return
		}
		if a.stremioUp {
			logf("Stremio fechado ou inacessível (%v)", err)
		} else if msg := err.Error(); msg != a.lastErr {
			logf("aguardando o Stremio: %v", err) // deduplicated: only when the reason changes
			a.lastErr = msg
		}
		a.stremioUp = false
		a.tracker.stremioClosed()
		a.reanchor.Stop()
		a.skipVideo, a.sessionAt = "", time.Time{}
		waiting := T(mStatusWaiting)
		if a.remote != nil && !cfg.background() {
			a.remote.SetKey("") // only while Stremio is open; read again then
		} else if a.remote != nil {
			a.remote.SetLocal(false, "")
			if act := a.remoteActivity(&cfg, now); act != nil {
				a.send(act)
				a.remoteShown = true
				a.setStatus(cfg, nil, summarizePlaying(act, a.discord))
				return
			}
			if !a.remote.HasSession() {
				waiting = T(mStatusNoSession)
			}
		}
		a.remoteShown = false
		// Nothing to show: drop the Discord connection so the card goes away.
		a.discord.Close()
		a.setStatus(cfg, nil, waiting)
		return
	}
	a.failures = 0
	if st.HookError != a.lastHookErr {
		if st.HookError != "" {
			logf("eventos em tempo real com erro na página: %s (seguindo pela leitura periódica)", st.HookError)
		}
		a.lastHookErr = st.HookError
	}
	if !a.stremioUp {
		opened := stremioStartedAt() // Windows process start; survives page reloads
		if opened == 0 {
			opened = st.OpenedAt
		}
		a.tracker.stremioOpened(opened, now)
		logf("Stremio detectado (aberto às %s, eventos em tempo real: %v)",
			a.tracker.sessionStart.Format("15:04:05"), st.Hook)
		a.stremioUp, a.lastErr = true, ""
	}

	a.captureSession(&cfg, now)
	act := a.build(&cfg, &st, now)
	a.noteEpisode(&cfg, &st)
	a.remoteShown = false
	if a.remote != nil {
		local := st.Route == "player" && st.ID != ""
		a.remote.SetLocal(local, st.ID)
		if !local {
			if other := a.remoteActivity(&cfg, now); other != nil {
				act, a.remoteShown = other, true
			}
		}
	}
	a.send(act)
	// Paused with a position clock: Discord keeps counting on its own, so
	// come back in 10 s (if no poll came first) to pull it back.
	if cfg.PausedTimer == "clock" && act != nil && act.Timestamps != nil && !a.tracker.pausedSince.IsZero() {
		a.reanchor.Reset(10 * time.Second)
	} else {
		a.reanchor.Stop()
	}
	if a.remoteShown {
		a.setStatus(cfg, &st, summarizePlaying(act, a.discord))
		return
	}
	a.setStatus(cfg, &st, summarize(&st, act, a.discord))
}

func (a *App) build(cfg *Config, st *PlayerState, now time.Time) *Activity {
	switch st.Route {
	case "player":
		if st.ID == "" {
			return BuildMenu(cfg, st, a.tracker, now)
		}
		a.meta.enrich(st)
		a.tmdb.localize(st)
		sanitizeState(st) // Cinemeta data is external too
		debugf("player: %s %s (%s) t=%.0fs/%.0fs core=%v hook=%v pausado=%v %s",
			st.Type, st.ID, st.VideoID, st.Time/1000, st.Duration/1000, st.Core, st.Hook, deref(st.Paused), st.Error)
		return BuildPlayer(cfg, st, a.tracker, now)
	case "detail":
		if st.ID != "" {
			if m := a.meta.Get(st.Type, st.ID); m != nil {
				st.Name, st.Poster = m.Name, m.Poster
			}
			a.tmdb.localize(st)
			sanitizeState(st)
		}
	}
	return BuildMenu(cfg, st, a.tracker, now)
}

func deref(b *bool) any {
	if b == nil {
		return "?"
	}
	return *b
}

func summarize(st *PlayerState, act *Activity, d *Discord) string {
	switch {
	case !d.Connected():
		return T(mStatusNoDiscord)
	case act == nil:
		return T(mStatusHidden)
	case st.Route == "player":
		return summarizePlaying(act, d)
	}
	return T(mStatusMenu)
}

func summarizePlaying(act *Activity, d *Discord) string {
	if !d.Connected() {
		return T(mStatusNoDiscord)
	}
	s := act.Details
	if act.State != "" {
		s += " · " + act.State
	}
	return s
}

func (a *App) setStatus(cfg Config, st *PlayerState, summary string) {
	s := Status{
		Version:     version,
		UpdatedAt:   time.Now(),
		Stremio:     st != nil,
		Discord:     a.discord.Connected(),
		DiscordUser: a.discord.User,
		PausedByYou: time.Now().Before(a.pausedUntil),
		Privacy:     cfg.Privacy.Enabled,
		ShowInMenu:  cfg.ShowInMenu,
		OtherDevice: a.remoteShown,
		Summary:     summary,
		LastError:   a.discord.LastError,
		Activity:    a.discord.LastActivity,
	}
	if s.PausedByYou {
		s.PausedUntil = a.pausedUntil
	}
	if st != nil {
		s.Realtime, s.Route = st.Hook, st.Route
	}

	a.mu.Lock()
	a.status = s
	a.mu.Unlock()

	// Persist only real changes (not the timestamp).
	cmp := s
	cmp.UpdatedAt = time.Time{}
	b, _ := json.Marshal(cmp)
	if string(b) == a.lastStatus {
		return
	}
	a.lastStatus = string(b)
	if data, err := json.MarshalIndent(s, "", "  "); err == nil {
		path := filepath.Join(a.dir, "status.json")
		err := os.WriteFile(path+".tmp", data, 0o644)
		if err == nil {
			err = os.Rename(path+".tmp", path) // atomic: readers never see half a file
		}
		if err != nil && err.Error() != a.lastStatusErr {
			logf("não foi possível gravar status.json: %v", err)
		}
		if err != nil {
			a.lastStatusErr = err.Error()
		} else {
			a.lastStatusErr = ""
		}
	}
	if a.onStatus != nil {
		a.onStatus(s)
	}
	debugf("status: %s", summary)
}

func (s Status) Tooltip() string {
	t := fmt.Sprintf("StremioRPC %s\n%s", s.Version, s.Summary)
	if s.Privacy {
		t += "\n" + T(mTooltipPrivacy)
	}
	// NOTIFYICONDATA.szTip holds 128 UTF-16 units.
	if r := []rune(t); len(r) > 120 {
		t = string(r[:119]) + "…"
	}
	return t
}
