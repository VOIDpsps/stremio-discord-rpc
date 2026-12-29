package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Config is persisted as config.json next to the executable. Keys missing
// from the file get their defaults, and the file is rewritten so new
// options become visible to the user.
type Config struct {
	// Discord application ID. Its name is the "Stremio" in "Assistindo
	// Stremio" unless activity_name overrides it.
	ClientID string `json:"client_id"`

	// Language of the Discord card and of the tray, notices and diagnostics:
	// "auto" (the Windows display language) or one of supportedLangs.
	Language string `json:"language"`

	// Port of the WebView2 DevTools endpoint inside Stremio: written to the
	// registry by --install (auto/always) or passed by --launch (launch).
	CDPPort int `json:"cdp_port"`

	// Seconds between safety polls (1-60). With realtime on, changes arrive
	// instantly and this only catches what the page hook could not see.
	PollInterval int `json:"poll_interval"`

	// "launch" (default): no background process at all. install.bat makes
	// Stremio's own shortcuts open Stremio and StremioRPC together (or
	// creates "Stremio (Discord)" if it finds none); it exits with Stremio.
	// "auto": waits in the background (no icon, no connections) and only
	// activates while Stremio is open. "always": old behaviour.
	RunMode  string `json:"run_mode"`
	Realtime bool   `json:"realtime"`
	TrayIcon bool   `json:"tray_icon"`

	ShowInMenu          bool `json:"show_in_menu"`
	ShowWhenPaused      bool `json:"show_when_paused"`
	ShowButtons         bool `json:"show_buttons"`
	ShowEpisodeThumb    bool `json:"show_episode_thumbnail"`
	ShowEpisodeProgress bool `json:"show_episode_progress"`

	// Show what other devices signed in to the same Stremio account (phone,
	// TV) are playing, while Stremio is open on this PC. The session is read
	// from Stremio and kept in memory only.
	OtherDevices bool `json:"other_devices"`

	// Also while Stremio is closed on this PC: stores the session key,
	// encrypted by Windows, and keeps StremioRPC running, started with
	// Windows, in every run_mode. Only with other_devices.
	OtherDevicesBackground bool `json:"other_devices_background"`

	// "Skip intro" button inside Stremio's player. Looks episodes up in
	// TheIntroDB / AniSkip (they receive the title id and episode number).
	SkipButton bool `json:"skip_button"`

	// Clear the presence after this many minutes paused / idle in the menu
	// (0 = never).
	ClearPausedAfterMin int `json:"clear_paused_after_min"`
	ClearMenuAfterMin   int `json:"clear_menu_after_min"`

	// "elapsed_total" (bar), "elapsed", "remaining" or "none".
	TimeDisplay string `json:"time_display"`

	// While paused (Discord cannot stop its clock nor freeze the bar halfway):
	// "text" writes the position on the card and the clock counts the time
	// since the pause; "frozen" also writes it and shows a still, full bar
	// that ends at the position; "clock" keeps the bar near the position, pulling it
	// back every 8-10 s; "none" sends no position and no clock.
	PausedTimer string `json:"paused_timer"`

	// "poster" or "episode" (episode thumbnail when there is one).
	LargeImage string `json:"large_image"`

	// Replaces the app name in "Assistindo <...>". Empty keeps the Discord
	// app's name. Templates allowed, e.g. "{name}".
	ActivityName string `json:"activity_name"`

	// "web" (https://web.stremio.com) or "app" (stremio://).
	LinkTarget string `json:"link_target"`

	// Member-list status line: "name", "details" or "state".
	StatusDisplay string `json:"status_display"`

	// Origins whose pages may be read (see security.go). Add an entry only
	// if the diagnostics say Stremio's page is "não confiável".
	TrustedHosts []string `json:"trusted_hosts"`

	// Only talk to a Discord pipe served by a known Discord executable (see
	// knownDiscordProcs in discord.go). Off by default to support other
	// clients; the server process is always logged.
	StrictDiscordPipe bool `json:"strict_discord_pipe"`

	Privacy Privacy `json:"privacy"`
	TMDB    TMDB    `json:"tmdb"`
	Text    Texts   `json:"text"`
	Images  Images  `json:"images"`

	Debug bool `json:"debug"`
}

type Privacy struct {
	// Shows only text.privacy ("Assistindo algo no Stremio").
	Enabled bool `json:"enabled"`
	// IMDb/anime ids (tt0903747, kitsu:7442) or parts of titles.
	Blacklist []string `json:"blacklist"`
	// What blacklisted titles show: "privacy" or "hide".
	BlacklistMode string `json:"blacklist_mode"`
	// Content types never shown in detail: "movie", "series", "tv", "channel".
	HideTypes []string `json:"hide_types"`
}

// TMDB is optional: with an API key, titles and episode names come in the
// chosen language even when the Stremio addon serves English. An empty
// language follows the interface language.
type TMDB struct {
	APIKey   string `json:"api_key"`
	Language string `json:"language"`
}

// Texts are templates. Placeholders: {name} {year} {season} {episode}
// {episode_name} {type} {title} {site} {position} {duration}.
type Texts struct {
	Details       string `json:"details"`
	StateSeries   string `json:"state_series"`
	StateAnime    string `json:"state_anime"`
	StateMovie    string `json:"state_movie"`
	LargeText     string `json:"large_text"`
	Playing       string `json:"playing"`
	Paused        string `json:"paused"`
	MenuDetails   string `json:"menu_details"`
	MenuState     string `json:"menu_state"`
	DetailPage    string `json:"detail_details"` // details line on a title page
	Privacy       string `json:"privacy"`
	ButtonInfo    string `json:"button_info"`
	ButtonAnime   string `json:"button_anime"`
	ButtonStremio string `json:"button_stremio"`
}

// Images: the large logo and the small badges. Empty badges use the
// project's icons.
type Images struct {
	Logo    string `json:"logo"`
	Paused  string `json:"paused"`
	Playing string `json:"playing"`
	Menu    string `json:"menu"`
	Device  string `json:"device"`
	Private string `json:"private"`
}

// badge returns the playing/menu badge: the configured one; else the custom
// logo (what these badges showed up to 2.6.0); else the default.
func (im *Images) badge(custom, def string) string {
	if custom != "" {
		return custom
	}
	if im.Logo != "" && im.Logo != defaultLogo {
		return im.Logo
	}
	return def
}

const (
	// Ours: Stremio's logo is not to be used without asking.
	defaultLogo = "https://raw.githubusercontent.com/VOIDpsps/stremio-discord-rpc/main/assets/icon.png"

	// Badges drawn for this project (assets/card).
	cardIcons      = "https://raw.githubusercontent.com/VOIDpsps/stremio-discord-rpc/main/assets/card/"
	defaultPaused  = cardIcons + "paused.png"
	defaultPlaying = cardIcons + "playing.png"
	defaultMenu    = cardIcons + "menu.png"
	defaultDevice  = cardIcons + "device.png"
	defaultPrivate = cardIcons + "private.png"
)

// Discord application of this project ("Stremio" on the Developer Portal).
const defaultClientID = "1587195248851943476"

// Application of the original StremioDiscordRichPresence, used as the
// default up to 2.3.0: migrated so the presence does not depend on it.
const legacyClientID = "997798118185771059"

// Image URLs shipped by older versions: dead, or replaced by the badges.
var deadImages = map[string]string{
	"https://raw.githubusercontent.com/Stremio/stremio-web/development/assets/images/icon_512x512.png": defaultLogo,
	"https://raw.githubusercontent.com/Stremio/stremio-web/development/images/icon.png":                defaultLogo,
	"https://raw.githubusercontent.com/Stremio/stremio-web/refs/heads/development/images/icon.png":     defaultLogo,
	"https://i.imgur.com/eCUJpm9.png":                                          defaultPaused,
	"https://cdn.jsdelivr.net/gh/jdecked/twemoji@15.1.0/assets/72x72/23f8.png": defaultPaused,
}

func defaultConfig() Config {
	return Config{
		ClientID:            defaultClientID,
		Language:            "auto",
		CDPPort:             9339,
		PollInterval:        5,
		RunMode:             "launch",
		Realtime:            true,
		TrayIcon:            true,
		ShowInMenu:          true,
		ShowWhenPaused:      true,
		ShowButtons:         true,
		ShowEpisodeProgress: true,
		TimeDisplay:         "elapsed_total",
		PausedTimer:         "text",
		LargeImage:          "poster",
		LinkTarget:          "web",
		StatusDisplay:       "details",
		TrustedHosts:        append([]string(nil), defaultTrustedHosts...),
		Privacy:             Privacy{Blacklist: []string{}, BlacklistMode: "privacy", HideTypes: []string{}},
		TMDB:                TMDB{},
		Images:              Images{Logo: defaultLogo, Paused: defaultPaused},
	}
}

// dataDir is where config.json, the log and status.json live: next to the
// .exe for a portable copy, or %APPDATA%\StremioRPC when a package manager
// (Scoop, winget) owns the program folder — those folders are replaced on
// every update and would lose the settings.
func dataDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if managedInstall(exe) {
		return managedDataDir(filepath.Dir(exe))
	}
	return filepath.Dir(exe)
}

// managedDataDir returns %APPDATA%\StremioRPC, creating it, or fallback if
// that is not possible. Scoop and winget replace the install folder on every
// update, so settings kept next to the .exe would be lost.
func managedDataDir(fallback string) string {
	base, err := userConfigDirFn()
	if err != nil {
		return fallback
	}
	dir := filepath.Join(base, appName)
	if os.MkdirAll(dir, 0o700) != nil {
		return fallback
	}
	return dir
}

var userConfigDirFn = os.UserConfigDir

// managedInstall reports whether exe lives in a folder that Scoop or winget
// manages (paths compared case-insensitively, either slash).
func managedInstall(exe string) bool {
	p := strings.ToLower(strings.ReplaceAll(exe, `\`, "/"))
	return strings.Contains(p, "/scoop/apps/") || strings.Contains(p, "/microsoft/winget/packages/")
}

// loadConfig reads config.json, filling missing keys with defaults and
// rewriting the file so new options show up for the user.
func loadConfig(path string) (Config, error) {
	cfg := defaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if err := saveConfig(path, cfg); err != nil {
				logf("não foi possível criar config.json (%v) — usando padrões", err)
			}
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return defaultConfig(), err // the user's file is left untouched
	}
	for _, fix := range cfg.normalize() {
		logf("config.json: %s", fix)
	}
	if err := saveConfig(path, cfg); err != nil {
		logf("não foi possível regravar config.json com as opções novas: %v", err)
	}
	return cfg, nil
}

// readConfig loads config.json without ever writing it (elevated runs).
func readConfig(path string) (Config, error) {
	cfg := defaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return defaultConfig(), err
	}
	cfg.normalize()
	return cfg, nil
}

// normalize fills defaults and fixes invalid values, returning a
// description of each invalid value it replaced (logged by loadConfig).
func (c *Config) normalize() (fixes []string) {
	d := defaultConfig()
	oneOf := func(v *string, def string, allowed ...string) {
		for _, a := range allowed {
			if *v == a {
				return
			}
		}
		if *v != "" {
			fixes = append(fixes, fmt.Sprintf("valor inválido %q trocado por %q (aceitos: %s)", *v, def, strings.Join(allowed, ", ")))
		}
		*v = def
	}
	if c.ClientID == "" || c.ClientID == legacyClientID {
		c.ClientID = d.ClientID
	}
	if c.CDPPort < 1024 || c.CDPPort > 65535 {
		c.CDPPort = d.CDPPort
	}
	if c.PollInterval < 1 || c.PollInterval > 60 {
		c.PollInterval = d.PollInterval
	}
	if c.ClearPausedAfterMin < 0 {
		c.ClearPausedAfterMin = 0
	}
	if c.ClearMenuAfterMin < 0 {
		c.ClearMenuAfterMin = 0
	}
	oneOf(&c.LinkTarget, "web", "web", "app")
	oneOf(&c.RunMode, "launch", "auto", "launch", "always")
	oneOf(&c.StatusDisplay, d.StatusDisplay, "name", "details", "state")
	oneOf(&c.TimeDisplay, d.TimeDisplay, "elapsed_total", "elapsed", "remaining", "none")
	oneOf(&c.LargeImage, d.LargeImage, "poster", "episode")
	if c.PausedTimer == "position" { // default up to 2.6.1, written to every config.json
		c.PausedTimer = d.PausedTimer
	}
	oneOf(&c.PausedTimer, d.PausedTimer, "text", "frozen", "clock", "none")
	if c.Text.Paused == "Pausado" { // default of 2.0/2.1
		c.Text.Paused = d.Text.Paused
	}
	oneOf(&c.Privacy.BlacklistMode, "privacy", "privacy", "hide")
	if len(c.TrustedHosts) == 0 {
		c.TrustedHosts = append([]string(nil), defaultTrustedHosts...)
	}
	if c.Privacy.Blacklist == nil {
		c.Privacy.Blacklist = []string{}
	}
	if c.Privacy.HideTypes == nil {
		c.Privacy.HideTypes = []string{}
	}
	if strings.TrimSpace(c.Language) == "" {
		c.Language = d.Language
	} else if !validLangSetting(c.Language) {
		fixes = append(fixes, fmt.Sprintf("idioma %q não suportado trocado por \"auto\" (aceitos: auto, %s)", c.Language, strings.Join(supportedLangs, ", ")))
		c.Language = d.Language
	}
	// Up to 2.3.0 the file stored the Portuguese defaults: those (and the
	// old default TMDB language) now follow the chosen language instead.
	if c.TMDB.Language == "pt-BR" {
		c.TMDB.Language = ""
	}
	clearLegacyTexts(&c.Text)

	fill := func(dst *string, def string) {
		if *dst == "" {
			*dst = def
		}
	}

	if v, ok := deadImages[c.Images.Logo]; ok {
		c.Images.Logo = v
	}
	if v, ok := deadImages[c.Images.Paused]; ok {
		c.Images.Paused = v
	}
	fill(&c.Images.Logo, d.Images.Logo)
	fill(&c.Images.Paused, d.Images.Paused)
	return fixes
}

// clearLegacyTexts empties every text that still holds the Portuguese
// default written by versions up to 2.3.0, so it follows the language.
func clearLegacyTexts(t *Texts) {
	d := cardTexts["pt-BR"]
	clear := func(v *string, def string) {
		if *v == def {
			*v = ""
		}
	}
	clear(&t.Details, d.Details)
	clear(&t.StateSeries, d.StateSeries)
	clear(&t.StateAnime, d.StateAnime)
	clear(&t.StateMovie, d.StateMovie)
	clear(&t.LargeText, d.LargeText)
	clear(&t.Playing, d.Playing)
	clear(&t.Paused, d.Paused)
	clear(&t.MenuDetails, d.MenuDetails)
	clear(&t.MenuState, d.MenuState)
	clear(&t.DetailPage, d.DetailPage)
	clear(&t.Privacy, d.Privacy)
	clear(&t.ButtonInfo, d.ButtonInfo)
	clear(&t.ButtonAnime, d.ButtonAnime)
	clear(&t.ButtonStremio, d.ButtonStremio)
}

var configMu sync.Mutex

func saveConfig(path string, cfg Config) error {
	configMu.Lock()
	defer configMu.Unlock()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// background reports whether StremioRPC must outlive Stremio.
func (c Config) background() bool { return c.OtherDevices && c.OtherDevicesBackground }

// hiddenType reports whether privacy.hide_types covers typ.
func (p *Privacy) hiddenType(typ string) bool {
	for _, t := range p.HideTypes {
		if strings.EqualFold(strings.TrimSpace(t), typ) {
			return true
		}
	}
	return false
}

// blacklisted reports whether an id or title matches privacy.blacklist.
func (p *Privacy) blacklisted(id, name string) bool {
	lname := strings.ToLower(name)
	for _, b := range p.Blacklist {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		if strings.EqualFold(b, id) || (strings.Contains(b, ":") && strings.HasPrefix(id, b+":")) {
			return true
		}
		if !looksLikeID(b) && lname != "" && strings.Contains(lname, strings.ToLower(b)) {
			return true
		}
	}
	return false
}

func looksLikeID(s string) bool {
	if strings.HasPrefix(s, "tt") && len(s) > 2 && strings.Trim(s[2:], "0123456789") == "" {
		return true
	}
	if i := strings.Index(s, ":"); i > 0 {
		_, ok := animeSites[s[:i]]
		return ok
	}
	return false
}
