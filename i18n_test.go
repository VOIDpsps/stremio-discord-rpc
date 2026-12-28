//go:build !windows

package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Tests that check Portuguese texts expect the Windows language to be
// Portuguese; the language tests below switch it explicitly.
func TestMain(m *testing.M) {
	systemLangFn = func() string { return "pt-BR" }
	setUILang("auto")
	os.Exit(m.Run())
}

var verbRe = regexp.MustCompile(`%[vsd]`)
var placeholderRe = regexp.MustCompile(`\{[a-z_]+\}`)

func TestCatalogComplete(t *testing.T) {
	for _, l := range supportedLangs {
		msgs, ok := messages[l]
		if !ok {
			t.Fatalf("%s: no messages", l)
		}
		if langNames[l] == "" || tmdbLangs[l] == "" {
			t.Errorf("%s: missing name or TMDB language", l)
		}
		for id := msgID(0); id < numMsgs; id++ {
			got, want := msgs[id], messages["pt-BR"][id]
			if strings.TrimSpace(got) == "" {
				t.Errorf("%s: message %d is empty", l, id)
				continue
			}
			if g, w := verbRe.FindAllString(got, -1), verbRe.FindAllString(want, -1); strings.Join(g, "") != strings.Join(w, "") {
				t.Errorf("%s: message %d has verbs %v, want %v (%q)", l, id, g, w, got)
			}
		}
		ct, ok := cardTexts[l]
		if !ok {
			t.Fatalf("%s: no card texts", l)
		}
		var got, ref map[string]string
		b, _ := json.Marshal(ct)
		json.Unmarshal(b, &got)
		b, _ = json.Marshal(cardTexts["pt-BR"])
		json.Unmarshal(b, &ref)
		for k, v := range ref {
			if strings.TrimSpace(got[k]) == "" {
				t.Errorf("%s: card text %s is empty", l, k)
			}
			if g, w := placeholderRe.FindAllString(got[k], -1), placeholderRe.FindAllString(v, -1); strings.Join(sortedCopy(g), ",") != strings.Join(sortedCopy(w), ",") {
				t.Errorf("%s: card text %s has placeholders %v, want %v", l, k, g, w)
			}
		}
		// Discord limits buttons to 32 characters.
		for _, btn := range []string{ct.ButtonInfo, ct.ButtonStremio, render(ct.ButtonAnime, map[string]string{"{site}": "AniList"})} {
			if len([]rune(btn)) > 32 {
				t.Errorf("%s: button %q longer than 32", l, btn)
			}
		}
	}
}

func sortedCopy(s []string) []string {
	c := append([]string(nil), s...)
	for i := range c {
		for j := i + 1; j < len(c); j++ {
			if c[j] < c[i] {
				c[i], c[j] = c[j], c[i]
			}
		}
	}
	return c
}

func TestResolveLang(t *testing.T) {
	for in, want := range map[string]string{
		"auto": "pt-BR", "": "pt-BR", "en": "en", "EN-us": "en", "pt": "pt-BR", "pt_PT": "pt-BR",
		"es-419": "es", "fr-CA": "fr", "de": "de", "it-IT": "it", "ja-JP": "ja", "ko": "en", "xx": "en",
	} {
		if got := resolveLang(in); got != want {
			t.Errorf("resolveLang(%q) = %q, want %q", in, got, want)
		}
	}
	for _, v := range []string{"auto", "AUTO", "pt-BR", "pt-br", "ja"} {
		if !validLangSetting(v) {
			t.Errorf("%q should be valid", v)
		}
	}
	for _, v := range []string{"pt", "ko", "english"} {
		if validLangSetting(v) {
			t.Errorf("%q should be invalid", v)
		}
	}
}

func TestCardInEachLanguage(t *testing.T) {
	now := time.Now()
	yes := true
	for lang, want := range map[string][2]string{
		"en": {"Watching", "Paused at 2:00 of 47:00"},
		"es": {"Viendo", "En pausa en 2:00 de 47:00"},
		"ja": {"視聴中", "一時停止中 2:00 / 47:00"},
	} {
		cfg := defaultConfig()
		cfg.Language = lang
		a := BuildPlayer(&cfg, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now)
		if a.Assets.SmallText != want[0] {
			t.Errorf("%s playing: %q", lang, a.Assets.SmallText)
		}
		ps := playing("tt0903747", "tt0903747:2:3")
		ps.Paused = &yes
		a = BuildPlayer(&cfg, ps, NewTracker(), now)
		if a.Assets.SmallText != want[1] {
			t.Errorf("%s paused: %q", lang, a.Assets.SmallText)
		}
	}
	// English series line and menu.
	cfg := defaultConfig()
	cfg.Language = "en"
	if a := BuildPlayer(&cfg, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now); !strings.HasPrefix(a.State, "S2:E3") {
		t.Errorf("en state: %q", a.State)
	}
	if a := BuildMenu(&cfg, &PlayerState{Route: "board"}, NewTracker(), now); a.Details != "Browsing the catalog" {
		t.Errorf("en menu: %q", a.Details)
	}
	// A text set in config.json wins over the language default.
	cfg.Text.Playing = "Vendo"
	if a := BuildPlayer(&cfg, playing("tt0903747", "tt0903747:2:3"), NewTracker(), now); a.Assets.SmallText != "Vendo" {
		t.Errorf("override: %q", a.Assets.SmallText)
	}
}

func TestLanguageMigrationAndTMDB(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	old := `{"tmdb":{"api_key":"k","language":"pt-BR"},"text":{"playing":"Assistindo","paused":"Pausado em {position} de {duration}","menu_details":"Meu texto"}}`
	os.WriteFile(p, []byte(old), 0o644)
	c, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Language != "auto" || c.Text.Playing != "" || c.Text.Paused != "" || c.Text.MenuDetails != "Meu texto" || c.TMDB.Language != "" {
		t.Fatalf("migration: lang=%q text=%+v tmdb=%+v", c.Language, c.Text, c.TMDB)
	}
	c.Language = "ja"
	if got := tmdbConfig(&c).Language; got != "ja-JP" {
		t.Fatalf("tmdb language %q", got)
	}
	c.TMDB.Language = "en-GB"
	if got := tmdbConfig(&c).Language; got != "en-GB" {
		t.Fatalf("explicit tmdb language replaced: %q", got)
	}
	// Unsupported language -> auto.
	os.WriteFile(p, []byte(`{"language":"klingon"}`), 0o644)
	if c, _ := loadConfig(p); c.Language != "auto" {
		t.Fatalf("invalid language kept: %q", c.Language)
	}
}

func TestTrayLanguagePersists(t *testing.T) {
	logger.SetOutput(io.Discard)
	oldNotify := notifyFn
	notifyFn = func(string) {}
	defer func() { notifyFn = oldNotify; setUILang("auto") }()

	p := filepath.Join(t.TempDir(), "config.json")
	cfg := defaultConfig()
	cfg.CDPPort = freePort(t)
	saveConfig(p, cfg)
	app := NewApp(cfg, p)
	app.handle(langCommand("de"))
	if app.Config().Language != "de" || currentLang() != "de" || T(mTrayQuit) != "Beenden" {
		t.Fatalf("language not applied: %q %q", app.Config().Language, currentLang())
	}
	if saved, _ := readConfig(p); saved.Language != "de" {
		t.Fatalf("language not persisted: %q", saved.Language)
	}
	app.handle(langCommand("auto"))
	if app.Config().Language != "auto" || currentLang() != "pt-BR" {
		t.Fatalf("auto not applied: %q %q", app.Config().Language, currentLang())
	}
	if got := formatDiagnosis([]check{{T(mDiagDiscord), true, "x"}}); !strings.Contains(got, "Diagnóstico do StremioRPC") {
		t.Fatalf("diagnosis title: %q", got)
	}
}
