package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
)

// Languages of the user interface and of the Discord card. Log messages
// stay in Portuguese on purpose: they are for troubleshooting, not for the
// user, and one language keeps them searchable.
var supportedLangs = []string{"pt-BR", "en", "es", "fr", "de", "it", "ja"}

// langNames are shown in the tray's language menu, each in its own language.
var langNames = map[string]string{
	"pt-BR": "Português (Brasil)",
	"en":    "English",
	"es":    "Español",
	"fr":    "Français",
	"de":    "Deutsch",
	"it":    "Italiano",
	"ja":    "日本語",
}

// tmdbLangs maps an interface language to the TMDB language used for titles
// when tmdb.language is left empty.
var tmdbLangs = map[string]string{
	"pt-BR": "pt-BR", "en": "en-US", "es": "es-ES", "fr": "fr-FR",
	"de": "de-DE", "it": "it-IT", "ja": "ja-JP",
}

// systemLangFn returns the Windows display language as a BCP-47-ish tag
// ("pt-BR", "en-US", "ja"...). Overridable in tests.
var systemLangFn = systemLanguage

var (
	sysLangOnce sync.Once
	sysLang     string
)

func cachedSystemLang() string {
	sysLangOnce.Do(func() { sysLang = systemLangFn() })
	return sysLang
}

// resolveLang turns a config value ("auto", "", "en", "pt-br", "ja-JP"...)
// into one of supportedLangs. Unknown languages fall back to English.
func resolveLang(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "auto") {
		v = cachedSystemLang()
	}
	v = strings.ToLower(strings.ReplaceAll(v, "_", "-"))
	for _, l := range supportedLangs {
		if v == strings.ToLower(l) {
			return l
		}
	}
	if i := strings.IndexByte(v, '-'); i > 0 {
		v = v[:i]
	}
	if v == "pt" {
		return "pt-BR"
	}
	for _, l := range supportedLangs {
		if v == l {
			return l
		}
	}
	return "en"
}

// validLangSetting reports whether a config value is "auto" or a supported
// language (case-insensitive).
func validLangSetting(v string) bool {
	if strings.EqualFold(v, "auto") {
		return true
	}
	for _, l := range supportedLangs {
		if strings.EqualFold(v, l) {
			return true
		}
	}
	return false
}

// systemLanguageFromEnv reads LC_ALL / LC_MESSAGES / LANG ("pt_BR.UTF-8").
func systemLanguageFromEnv() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" && v != "C" && v != "POSIX" {
			if i := strings.IndexAny(v, ".@"); i > 0 {
				v = v[:i]
			}
			return v
		}
	}
	return "en"
}

// The interface language currently in use (set from config.json).
var uiLang atomic.Value

func setUILang(configValue string) string {
	l := resolveLang(configValue)
	uiLang.Store(l)
	return l
}

func currentLang() string {
	if l, ok := uiLang.Load().(string); ok {
		return l
	}
	return resolveLang("auto")
}

// T returns an interface message in the current language; with arguments
// the message is a fmt format.
func T(id msgID, a ...any) string { return msgIn(currentLang(), id, a...) }

// msgIn returns a message in a given language (falling back to English).
func msgIn(lang string, id msgID, a ...any) string {
	s := messages[lang][id]
	if s == "" {
		s = messages["en"][id]
	}
	if len(a) > 0 {
		return fmt.Sprintf(s, a...)
	}
	return s
}

// textsFor returns the card templates for cfg: each text set in config.json
// wins, an empty one uses the default of the configured language.
func textsFor(cfg *Config) Texts {
	t := cardTexts[resolveLang(cfg.Language)]
	o := cfg.Text
	pick := func(dst *string, v string) {
		if strings.TrimSpace(v) != "" {
			*dst = v
		}
	}
	pick(&t.Details, o.Details)
	pick(&t.StateSeries, o.StateSeries)
	pick(&t.StateAnime, o.StateAnime)
	pick(&t.StateMovie, o.StateMovie)
	pick(&t.LargeText, o.LargeText)
	pick(&t.Playing, o.Playing)
	pick(&t.Paused, o.Paused)
	pick(&t.MenuDetails, o.MenuDetails)
	pick(&t.MenuState, o.MenuState)
	pick(&t.DetailPage, o.DetailPage)
	pick(&t.Privacy, o.Privacy)
	pick(&t.ButtonInfo, o.ButtonInfo)
	pick(&t.ButtonAnime, o.ButtonAnime)
	pick(&t.ButtonStremio, o.ButtonStremio)
	return t
}

// tmdbConfig is cfg.TMDB with an empty language replaced by the one that
// matches the interface language.
func tmdbConfig(cfg *Config) TMDB {
	t := cfg.TMDB
	if strings.TrimSpace(t.Language) == "" {
		t.Language = tmdbLangs[resolveLang(cfg.Language)]
	}
	return t
}

// Card templates. Placeholders: {name} {year} {season} {episode}
// {episode_name} {type} {title} {site} {position} {duration}.
var cardTexts = map[string]Texts{
	"pt-BR": {
		Details: "{name}", StateSeries: "T{season}:E{episode} · {episode_name}",
		StateAnime: "Ep. {episode} · {episode_name}", StateMovie: "{year}", LargeText: "{name} ({year})",
		Playing: "Assistindo", Paused: "Pausado em {position} de {duration}",
		MenuDetails: "Navegando no catálogo", MenuState: "No menu", DetailPage: "Vendo detalhes",
		Privacy: "Assistindo algo no Stremio", ButtonInfo: "Mais detalhes",
		ButtonAnime: "Ver no {site}", ButtonStremio: "Assistir no Stremio",
	},
	"en": {
		Details: "{name}", StateSeries: "S{season}:E{episode} · {episode_name}",
		StateAnime: "Ep. {episode} · {episode_name}", StateMovie: "{year}", LargeText: "{name} ({year})",
		Playing: "Watching", Paused: "Paused at {position} of {duration}",
		MenuDetails: "Browsing the catalog", MenuState: "In the menu", DetailPage: "Viewing details",
		Privacy: "Watching something on Stremio", ButtonInfo: "More details",
		ButtonAnime: "View on {site}", ButtonStremio: "Watch on Stremio",
	},
	"es": {
		Details: "{name}", StateSeries: "T{season}:E{episode} · {episode_name}",
		StateAnime: "Ep. {episode} · {episode_name}", StateMovie: "{year}", LargeText: "{name} ({year})",
		Playing: "Viendo", Paused: "En pausa en {position} de {duration}",
		MenuDetails: "Explorando el catálogo", MenuState: "En el menú", DetailPage: "Viendo detalles",
		Privacy: "Viendo algo en Stremio", ButtonInfo: "Más detalles",
		ButtonAnime: "Ver en {site}", ButtonStremio: "Ver en Stremio",
	},
	"fr": {
		Details: "{name}", StateSeries: "S{season}:É{episode} · {episode_name}",
		StateAnime: "Ép. {episode} · {episode_name}", StateMovie: "{year}", LargeText: "{name} ({year})",
		Playing: "Regarde", Paused: "En pause à {position} sur {duration}",
		MenuDetails: "Parcourt le catalogue", MenuState: "Dans le menu", DetailPage: "Consulte les détails",
		Privacy: "Regarde quelque chose sur Stremio", ButtonInfo: "Plus de détails",
		ButtonAnime: "Voir sur {site}", ButtonStremio: "Regarder sur Stremio",
	},
	"de": {
		Details: "{name}", StateSeries: "S{season}:F{episode} · {episode_name}",
		StateAnime: "Folge {episode} · {episode_name}", StateMovie: "{year}", LargeText: "{name} ({year})",
		Playing: "Schaut", Paused: "Pausiert bei {position} von {duration}",
		MenuDetails: "Durchstöbert den Katalog", MenuState: "Im Menü", DetailPage: "Sieht sich Details an",
		Privacy: "Schaut etwas auf Stremio", ButtonInfo: "Mehr Details",
		ButtonAnime: "Auf {site} ansehen", ButtonStremio: "Auf Stremio ansehen",
	},
	"it": {
		Details: "{name}", StateSeries: "S{season}:E{episode} · {episode_name}",
		StateAnime: "Ep. {episode} · {episode_name}", StateMovie: "{year}", LargeText: "{name} ({year})",
		Playing: "Sta guardando", Paused: "In pausa a {position} di {duration}",
		MenuDetails: "Sfoglia il catalogo", MenuState: "Nel menu", DetailPage: "Guarda i dettagli",
		Privacy: "Sta guardando qualcosa su Stremio", ButtonInfo: "Altri dettagli",
		ButtonAnime: "Vedi su {site}", ButtonStremio: "Guarda su Stremio",
	},
	"ja": {
		Details: "{name}", StateSeries: "シーズン{season} 第{episode}話 · {episode_name}",
		StateAnime: "第{episode}話 · {episode_name}", StateMovie: "{year}", LargeText: "{name} ({year})",
		Playing: "視聴中", Paused: "一時停止中 {position} / {duration}",
		MenuDetails: "カタログを閲覧中", MenuState: "メニュー", DetailPage: "詳細を表示中",
		Privacy: "Stremioで視聴中", ButtonInfo: "詳細を見る",
		ButtonAnime: "{site}で見る", ButtonStremio: "Stremioで見る",
	},
}

type msgID int

const (
	mPausedShort msgID = iota
	mTrayResume
	mTrayPause1h
	mTrayPrivacy
	mTrayShowInMenu
	mTrayLanguage
	mTrayLangAuto
	mTrayOpenConfig
	mTrayReload
	mTrayOpenLog
	mTrayDiagnose
	mTrayQuit
	mTooltipPrivacy
	mStatusPausedUntil
	mStatusWaiting
	mStatusNoDiscord
	mStatusHidden
	mStatusMenu
	mConfigInvalid
	mSaveFailed
	mShortcutFailed
	mShortcutCreated
	mNoAdmin
	mLaunchFailed
	mInstallFailed
	mInstallCancelled
	mInstalledLaunch
	mInstalledReplaced
	mInstallNoAdmin
	mUninstallNoAdmin
	mInstalledElevated
	mInstalledAuto
	mHowAuto
	mHowAlways
	mStartFailed
	mUninstallFailed
	mUninstallCancelled
	mUninstalled
	mLogFailed
	mOpenFailed
	mStopSent
	mStopNone
	mDiagTitle
	mDiagAllOK
	mDiagRegistry
	mDiagPort
	mDiagPage
	mDiagAPI
	mDiagHook
	mDiagPlayer
	mDiagDiscord
	mDiagInstance
	mDiagLastActivity
	mDiagEmpty
	mDiagRegMissing
	mDiagPortDown
	mDiagNoTrusted
	mDiagIgnored
	mDiagSuspicious
	mDiagNoCore
	mDiagCoreOK
	mDiagHookOK
	mDiagHookPending
	mDiagHookMissing
	mDiagPaused
	mDiagPlaying
	mDiagIPC
	mDiagNoDiscord
	mDiagNotRunning
	mDiagNoStatus
	mDiagStatus
	mDiagLastErr
	mTrayDevices
	mTraySkip
	mDevicesOn
	mStatusNoSession
	mOnOtherDevice
	mSkipIntro
	mSkipRecap
	mSkipCredits
	mTrayBackground
	mBackgroundOn
	mPausedAt
	numMsgs
)

var messages = map[string][numMsgs]string{
	"pt-BR": {
		mTrayDevices:        "Mostrar outros aparelhos (celular, TV)",
		mTraySkip:           "Botão de pular abertura no Stremio",
		mDevicesOn:          "O StremioRPC agora mostra também o que você assiste em outros aparelhos com a mesma conta do Stremio (celular, TV), enquanto o Stremio estiver aberto neste PC, com a sua conta conectada.\n\nPara mostrar também com o Stremio fechado, ligue a opção logo abaixo desta no menu.",
		mTrayBackground:     "… mesmo com o Stremio fechado no PC",
		mBackgroundOn:       "O StremioRPC agora mostra os outros aparelhos mesmo com o Stremio fechado neste PC.\n\n• Ele passa a iniciar com o Windows e fica em segundo plano.\n• A sessão do Stremio fica guardada neste PC, criptografada pelo Windows para o seu usuário. Desligar esta opção apaga a sessão.",
		mPausedAt:           "Pausado em %s",
		mStatusNoSession:    "Outros aparelhos: abra o Stremio neste PC com a sua conta",
		mOnOtherDevice:      "Assistindo em outro aparelho",
		mSkipIntro:          "Pular abertura",
		mSkipRecap:          "Pular recapitulação",
		mSkipCredits:        "Pular créditos",
		mPausedShort:        "Pausado",
		mTrayResume:         "Retomar Rich Presence",
		mTrayPause1h:        "Pausar por 1 hora",
		mTrayPrivacy:        "Modo privacidade",
		mTrayShowInMenu:     "Mostrar quando estiver no menu",
		mTrayLanguage:       "Idioma",
		mTrayLangAuto:       "Automático (Windows)",
		mTrayOpenConfig:     "Abrir configurações",
		mTrayReload:         "Recarregar configurações",
		mTrayOpenLog:        "Abrir log",
		mTrayDiagnose:       "Diagnóstico…",
		mTrayQuit:           "Sair",
		mTooltipPrivacy:     "(modo privacidade)",
		mStatusPausedUntil:  "Pausado por você até %s",
		mStatusWaiting:      "Aguardando o Stremio",
		mStatusNoDiscord:    "Stremio aberto · Discord não encontrado",
		mStatusHidden:       "Stremio aberto · presença oculta",
		mStatusMenu:         "No menu do Stremio",
		mConfigInvalid:      "config.json inválido: %v",
		mSaveFailed:         "Não foi possível salvar config.json (%v).\nA alteração foi desfeita.",
		mShortcutFailed:     "Não foi possível criar o atalho: %v",
		mShortcutCreated:    "Atalho \"Stremio (Discord)\" criado na Área de Trabalho e no Menu Iniciar.",
		mNoAdmin:            "O StremioRPC não deve ser executado como administrador.\n\nAbra-o normalmente (duplo clique, sem \"Executar como administrador\").",
		mLaunchFailed:       "Não foi possível abrir o Stremio: %v",
		mInstallFailed:      "Falha na instalação: %v",
		mInstallCancelled:   "Instalação cancelada: %v",
		mInstalledLaunch:    "Instalado no modo atalho!\n\nAbra o Stremio pelo atalho \"Stremio (Discord)\" (Área de Trabalho / Menu Iniciar). O StremioRPC abre e fecha junto com ele e não fica nada rodando em segundo plano.\n\nDica: fixe esse atalho na barra de tarefas no lugar do Stremio.",
		mInstalledReplaced:  "Instalado!\n\nOs atalhos do Stremio (%d) agora abrem o Stremio com o StremioRPC junto: é só abrir o Stremio como sempre. O StremioRPC fecha junto com ele e não fica nada rodando em segundo plano.\n\nPara voltar os atalhos ao original, rode uninstall.bat.",
		mInstallNoAdmin:     "No modo atalho, a instalação mexe nos atalhos do Stremio da sua conta e por isso não roda como administrador.\n\nRode o install.bat normalmente (duplo clique, sem \"Executar como administrador\").",
		mUninstallNoAdmin:   "Desinstalado do registro, mas os atalhos do Stremio ainda abrem o StremioRPC: eles só podem ser restaurados sem administrador.\n\nRode o uninstall.bat normalmente (duplo clique, sem \"Executar como administrador\") antes de apagar a pasta.",
		mInstalledElevated:  "Instalado!\n\nFeche o Stremio por completo e abra de novo.\nDepois abra o StremioRPC.exe normalmente (sem administrador) — ele também iniciará sozinho no próximo login.",
		mInstalledAuto:      "Instalado!\n\nFeche o Stremio completamente (inclusive na bandeja) e abra de novo.\n\n%s",
		mHowAuto:            "O StremioRPC fica em espera, sem ícone e sem conexões, e só ativa enquanto o Stremio estiver aberto.",
		mHowAlways:          "O StremioRPC fica sempre ativo (run_mode \"always\") e inicia junto com o Windows.",
		mStartFailed:        "\n\nNão consegui iniciar o StremioRPC agora (%v): abra o StremioRPC.exe manualmente.",
		mUninstallFailed:    "Falha ao desinstalar: %v",
		mUninstallCancelled: "Desinstalação cancelada: %v",
		mUninstalled:        "Desinstalado. Reinicie o Stremio para fechar a porta de depuração.",
		mLogFailed:          "Não foi possível criar o arquivo de log (%v).\nO StremioRPC continua funcionando, mas sem registro de erros.",
		mOpenFailed:         "Não foi possível abrir %s: %v",
		mStopSent:           "Sinal de parada enviado.",
		mStopNone:           "Nenhuma instância em execução.",
		mDiagTitle:          "Diagnóstico do StremioRPC %s",
		mDiagAllOK:          "Tudo certo.",
		mDiagRegistry:       "Registro do WebView2",
		mDiagPort:           "Porta de depuração",
		mDiagPage:           "Página do Stremio",
		mDiagAPI:            "API do Stremio",
		mDiagHook:           "Eventos em tempo real",
		mDiagPlayer:         "Leitura do player",
		mDiagDiscord:        "Discord",
		mDiagInstance:       "StremioRPC em execução",
		mDiagLastActivity:   "Última atividade enviada",
		mDiagEmpty:          "(vazio)",
		mDiagRegMissing:     "não configurado — rode install.bat (%v)",
		mDiagPortDown:       "127.0.0.1:%d não responde — o Stremio está aberto? Foi reiniciado depois do install? (%v)",
		mDiagNoTrusted:      "nenhuma página confiável entre %d alvos",
		mDiagIgnored:        " · ignoradas (não confiáveis): %s — se uma delas for mesmo o Stremio, adicione o domínio em trusted_hosts",
		mDiagSuspicious:     "endereço de depuração suspeito: %s",
		mDiagNoCore:         "core não encontrado (stremio-web mudou?) — título/pôster virão do Cinemeta, sem barra de tempo",
		mDiagCoreOK:         "core disponível · tela atual: %s",
		mDiagHookOK:         "hook instalado na página",
		mDiagHookPending:    "hook ainda não instalado (usando leitura periódica)",
		mDiagHookMissing:    "hook não encontrado na página",
		mDiagPaused:         "pausado",
		mDiagPlaying:        "tocando",
		mDiagIPC:            "IPC encontrado (discord-ipc-%d)",
		mDiagNoDiscord:      "Discord não está aberto (o app de desktop é obrigatório)",
		mDiagNotRunning:     "nenhuma instância rodando — abra o StremioRPC.exe",
		mDiagNoStatus:       "rodando (sem status.json ainda)",
		mDiagStatus:         "v%s · %s (atualizado %s)",
		mDiagLastErr:        " · último erro do Discord: %s",
	},
	"en": {
		mTrayDevices:        "Show other devices (phone, TV)",
		mTraySkip:           "Skip intro button in Stremio",
		mDevicesOn:          "StremioRPC now also shows what you watch on other devices signed in to the same Stremio account (phone, TV), while Stremio is open on this PC with your account.\n\nTo show them with Stremio closed too, turn on the option right below this one in the menu.",
		mTrayBackground:     "… even while Stremio is closed on the PC",
		mBackgroundOn:       "StremioRPC now shows other devices even while Stremio is closed on this PC.\n\n• It starts with Windows and stays in the background.\n• Your Stremio session is stored on this PC, encrypted by Windows for your user. Turning this option off deletes it.",
		mPausedAt:           "Paused at %s",
		mStatusNoSession:    "Other devices: open Stremio on this PC with your account",
		mOnOtherDevice:      "Watching on another device",
		mSkipIntro:          "Skip intro",
		mSkipRecap:          "Skip recap",
		mSkipCredits:        "Skip credits",
		mPausedShort:        "Paused",
		mTrayResume:         "Resume Rich Presence",
		mTrayPause1h:        "Pause for 1 hour",
		mTrayPrivacy:        "Privacy mode",
		mTrayShowInMenu:     "Show while in the menu",
		mTrayLanguage:       "Language",
		mTrayLangAuto:       "Automatic (Windows)",
		mTrayOpenConfig:     "Open settings",
		mTrayReload:         "Reload settings",
		mTrayOpenLog:        "Open log",
		mTrayDiagnose:       "Diagnostics…",
		mTrayQuit:           "Quit",
		mTooltipPrivacy:     "(privacy mode)",
		mStatusPausedUntil:  "Paused by you until %s",
		mStatusWaiting:      "Waiting for Stremio",
		mStatusNoDiscord:    "Stremio open · Discord not found",
		mStatusHidden:       "Stremio open · presence hidden",
		mStatusMenu:         "In the Stremio menu",
		mConfigInvalid:      "Invalid config.json: %v",
		mSaveFailed:         "Could not save config.json (%v).\nThe change was undone.",
		mShortcutFailed:     "Could not create the shortcut: %v",
		mShortcutCreated:    "Shortcut \"Stremio (Discord)\" created on the Desktop and in the Start menu.",
		mNoAdmin:            "StremioRPC must not run as administrator.\n\nOpen it normally (double-click, without \"Run as administrator\").",
		mLaunchFailed:       "Could not open Stremio: %v",
		mInstallFailed:      "Installation failed: %v",
		mInstallCancelled:   "Installation cancelled: %v",
		mInstalledLaunch:    "Installed in shortcut mode!\n\nOpen Stremio with the \"Stremio (Discord)\" shortcut (Desktop / Start menu). StremioRPC opens and closes with it, and nothing keeps running in the background.\n\nTip: pin this shortcut to the taskbar in place of Stremio.",
		mInstalledReplaced:  "Installed!\n\nStremio's shortcuts (%d) now open Stremio together with StremioRPC: just open Stremio as always. StremioRPC closes with it, and nothing keeps running in the background.\n\nTo restore the original shortcuts, run uninstall.bat.",
		mInstallNoAdmin:     "In shortcut mode, installing changes Stremio's shortcuts in your account, so it does not run as administrator.\n\nRun install.bat normally (double-click, without \"Run as administrator\").",
		mUninstallNoAdmin:   "Removed from the registry, but Stremio's shortcuts still open StremioRPC: they can only be restored without administrator rights.\n\nRun uninstall.bat normally (double-click, without \"Run as administrator\") before deleting the folder.",
		mInstalledElevated:  "Installed!\n\nClose Stremio completely and open it again.\nThen open StremioRPC.exe normally (not as administrator). It will also start by itself at your next sign-in.",
		mInstalledAuto:      "Installed!\n\nClose Stremio completely (including the tray) and open it again.\n\n%s",
		mHowAuto:            "StremioRPC waits in the background, with no icon and no connections, and only turns on while Stremio is open.",
		mHowAlways:          "StremioRPC stays active all the time (run_mode \"always\") and starts with Windows.",
		mStartFailed:        "\n\nCould not start StremioRPC now (%v): open StremioRPC.exe manually.",
		mUninstallFailed:    "Uninstall failed: %v",
		mUninstallCancelled: "Uninstall cancelled: %v",
		mUninstalled:        "Uninstalled. Restart Stremio to close the debugging port.",
		mLogFailed:          "Could not create the log file (%v).\nStremioRPC keeps working, but errors will not be recorded.",
		mOpenFailed:         "Could not open %s: %v",
		mStopSent:           "Stop signal sent.",
		mStopNone:           "No instance is running.",
		mDiagTitle:          "StremioRPC %s diagnostics",
		mDiagAllOK:          "All good.",
		mDiagRegistry:       "WebView2 registry",
		mDiagPort:           "Debugging port",
		mDiagPage:           "Stremio page",
		mDiagAPI:            "Stremio API",
		mDiagHook:           "Real-time events",
		mDiagPlayer:         "Player reading",
		mDiagDiscord:        "Discord",
		mDiagInstance:       "StremioRPC running",
		mDiagLastActivity:   "Last activity sent",
		mDiagEmpty:          "(empty)",
		mDiagRegMissing:     "not set up — run install.bat (%v)",
		mDiagPortDown:       "127.0.0.1:%d does not answer — is Stremio open? Was it restarted after installing? (%v)",
		mDiagNoTrusted:      "no trusted page among %d targets",
		mDiagIgnored:        " · ignored (untrusted): %s — if one of them really is Stremio, add its domain to trusted_hosts",
		mDiagSuspicious:     "suspicious debugging address: %s",
		mDiagNoCore:         "core not found (did stremio-web change?) — title and poster will come from Cinemeta, without a progress bar",
		mDiagCoreOK:         "core available · current screen: %s",
		mDiagHookOK:         "hook installed on the page",
		mDiagHookPending:    "hook not installed yet (using periodic reads)",
		mDiagHookMissing:    "hook not found on the page",
		mDiagPaused:         "paused",
		mDiagPlaying:        "playing",
		mDiagIPC:            "IPC found (discord-ipc-%d)",
		mDiagNoDiscord:      "Discord is not open (the desktop app is required)",
		mDiagNotRunning:     "no instance running — open StremioRPC.exe",
		mDiagNoStatus:       "running (no status.json yet)",
		mDiagStatus:         "v%s · %s (updated %s)",
		mDiagLastErr:        " · last Discord error: %s",
	},
	"es": {
		mTrayDevices:        "Mostrar otros dispositivos (móvil, TV)",
		mTraySkip:           "Botón para saltar la intro en Stremio",
		mDevicesOn:          "StremioRPC ahora también muestra lo que ves en otros dispositivos con la misma cuenta de Stremio (móvil, TV), mientras Stremio esté abierto en este PC con tu cuenta.\n\nPara mostrarlos también con Stremio cerrado, activa la opción justo debajo de esta en el menú.",
		mTrayBackground:     "… incluso con Stremio cerrado en el PC",
		mBackgroundOn:       "StremioRPC ahora muestra los otros dispositivos incluso con Stremio cerrado en este PC.\n\n• Se inicia con Windows y queda en segundo plano.\n• Tu sesión de Stremio se guarda en este PC, cifrada por Windows para tu usuario. Al desactivar esta opción se borra.",
		mPausedAt:           "En pausa en %s",
		mStatusNoSession:    "Otros dispositivos: abre Stremio en este PC con tu cuenta",
		mOnOtherDevice:      "Viendo en otro dispositivo",
		mSkipIntro:          "Saltar intro",
		mSkipRecap:          "Saltar resumen",
		mSkipCredits:        "Saltar créditos",
		mPausedShort:        "En pausa",
		mTrayResume:         "Reanudar Rich Presence",
		mTrayPause1h:        "Pausar durante 1 hora",
		mTrayPrivacy:        "Modo privacidad",
		mTrayShowInMenu:     "Mostrar mientras estoy en el menú",
		mTrayLanguage:       "Idioma",
		mTrayLangAuto:       "Automático (Windows)",
		mTrayOpenConfig:     "Abrir configuración",
		mTrayReload:         "Recargar configuración",
		mTrayOpenLog:        "Abrir registro",
		mTrayDiagnose:       "Diagnóstico…",
		mTrayQuit:           "Salir",
		mTooltipPrivacy:     "(modo privacidad)",
		mStatusPausedUntil:  "Pausado por ti hasta las %s",
		mStatusWaiting:      "Esperando a Stremio",
		mStatusNoDiscord:    "Stremio abierto · Discord no encontrado",
		mStatusHidden:       "Stremio abierto · presencia oculta",
		mStatusMenu:         "En el menú de Stremio",
		mConfigInvalid:      "config.json no válido: %v",
		mSaveFailed:         "No se pudo guardar config.json (%v).\nSe deshizo el cambio.",
		mShortcutFailed:     "No se pudo crear el acceso directo: %v",
		mShortcutCreated:    "Acceso directo \"Stremio (Discord)\" creado en el Escritorio y en el menú Inicio.",
		mNoAdmin:            "StremioRPC no debe ejecutarse como administrador.\n\nÁbrelo normalmente (doble clic, sin \"Ejecutar como administrador\").",
		mLaunchFailed:       "No se pudo abrir Stremio: %v",
		mInstallFailed:      "Error en la instalación: %v",
		mInstallCancelled:   "Instalación cancelada: %v",
		mInstalledLaunch:    "¡Instalado en modo acceso directo!\n\nAbre Stremio con el acceso directo \"Stremio (Discord)\" (Escritorio / menú Inicio). StremioRPC se abre y se cierra con él, y nada queda ejecutándose en segundo plano.\n\nConsejo: ancla este acceso directo a la barra de tareas en lugar de Stremio.",
		mInstalledReplaced:  "¡Instalado!\n\nLos accesos directos de Stremio (%d) ahora abren Stremio junto con StremioRPC: solo abre Stremio como siempre. StremioRPC se cierra con él y nada queda ejecutándose en segundo plano.\n\nPara restaurar los accesos directos originales, ejecuta uninstall.bat.",
		mInstallNoAdmin:     "En el modo acceso directo, la instalación cambia los accesos directos de Stremio de tu cuenta, por eso no se ejecuta como administrador.\n\nEjecuta install.bat normalmente (doble clic, sin \"Ejecutar como administrador\").",
		mUninstallNoAdmin:   "Eliminado del registro, pero los accesos directos de Stremio todavía abren StremioRPC: solo se pueden restaurar sin administrador.\n\nEjecuta uninstall.bat normalmente (doble clic, sin \"Ejecutar como administrador\") antes de borrar la carpeta.",
		mInstalledElevated:  "¡Instalado!\n\nCierra Stremio por completo y vuelve a abrirlo.\nLuego abre StremioRPC.exe normalmente (sin administrador). También se iniciará solo en el próximo inicio de sesión.",
		mInstalledAuto:      "¡Instalado!\n\nCierra Stremio por completo (también en la bandeja) y vuelve a abrirlo.\n\n%s",
		mHowAuto:            "StremioRPC queda en espera, sin icono ni conexiones, y solo se activa mientras Stremio está abierto.",
		mHowAlways:          "StremioRPC queda siempre activo (run_mode \"always\") y se inicia con Windows.",
		mStartFailed:        "\n\nNo se pudo iniciar StremioRPC ahora (%v): abre StremioRPC.exe manualmente.",
		mUninstallFailed:    "Error al desinstalar: %v",
		mUninstallCancelled: "Desinstalación cancelada: %v",
		mUninstalled:        "Desinstalado. Reinicia Stremio para cerrar el puerto de depuración.",
		mLogFailed:          "No se pudo crear el archivo de registro (%v).\nStremioRPC sigue funcionando, pero sin registrar errores.",
		mOpenFailed:         "No se pudo abrir %s: %v",
		mStopSent:           "Señal de detención enviada.",
		mStopNone:           "No hay ninguna instancia en ejecución.",
		mDiagTitle:          "Diagnóstico de StremioRPC %s",
		mDiagAllOK:          "Todo en orden.",
		mDiagRegistry:       "Registro de WebView2",
		mDiagPort:           "Puerto de depuración",
		mDiagPage:           "Página de Stremio",
		mDiagAPI:            "API de Stremio",
		mDiagHook:           "Eventos en tiempo real",
		mDiagPlayer:         "Lectura del reproductor",
		mDiagDiscord:        "Discord",
		mDiagInstance:       "StremioRPC en ejecución",
		mDiagLastActivity:   "Última actividad enviada",
		mDiagEmpty:          "(vacío)",
		mDiagRegMissing:     "no configurado — ejecuta install.bat (%v)",
		mDiagPortDown:       "127.0.0.1:%d no responde — ¿Stremio está abierto? ¿Se reinició después de instalar? (%v)",
		mDiagNoTrusted:      "ninguna página de confianza entre %d destinos",
		mDiagIgnored:        " · ignoradas (no confiables): %s — si una de ellas es realmente Stremio, añade el dominio en trusted_hosts",
		mDiagSuspicious:     "dirección de depuración sospechosa: %s",
		mDiagNoCore:         "core no encontrado (¿cambió stremio-web?) — el título y el póster vendrán de Cinemeta, sin barra de progreso",
		mDiagCoreOK:         "core disponible · pantalla actual: %s",
		mDiagHookOK:         "hook instalado en la página",
		mDiagHookPending:    "hook aún no instalado (usando lectura periódica)",
		mDiagHookMissing:    "hook no encontrado en la página",
		mDiagPaused:         "en pausa",
		mDiagPlaying:        "reproduciendo",
		mDiagIPC:            "IPC encontrado (discord-ipc-%d)",
		mDiagNoDiscord:      "Discord no está abierto (se necesita la aplicación de escritorio)",
		mDiagNotRunning:     "ninguna instancia en ejecución — abre StremioRPC.exe",
		mDiagNoStatus:       "en ejecución (todavía sin status.json)",
		mDiagStatus:         "v%s · %s (actualizado %s)",
		mDiagLastErr:        " · último error de Discord: %s",
	},
	"fr": {
		mTrayDevices:        "Afficher les autres appareils (mobile, TV)",
		mTraySkip:           "Bouton « Passer l'intro » dans Stremio",
		mDevicesOn:          "StremioRPC affiche désormais aussi ce que vous regardez sur d'autres appareils connectés au même compte Stremio (mobile, TV), tant que Stremio est ouvert sur ce PC avec votre compte.\n\nPour les afficher aussi quand Stremio est fermé, activez l'option juste en dessous dans le menu.",
		mTrayBackground:     "… même quand Stremio est fermé sur le PC",
		mBackgroundOn:       "StremioRPC affiche désormais les autres appareils même quand Stremio est fermé sur ce PC.\n\n• Il démarre avec Windows et reste en arrière-plan.\n• Votre session Stremio est conservée sur ce PC, chiffrée par Windows pour votre utilisateur. Désactiver cette option la supprime.",
		mPausedAt:           "En pause à %s",
		mStatusNoSession:    "Autres appareils : ouvrez Stremio sur ce PC avec votre compte",
		mOnOtherDevice:      "Regarde sur un autre appareil",
		mSkipIntro:          "Passer l'intro",
		mSkipRecap:          "Passer le récapitulatif",
		mSkipCredits:        "Passer le générique",
		mPausedShort:        "En pause",
		mTrayResume:         "Reprendre la Rich Presence",
		mTrayPause1h:        "Mettre en pause 1 heure",
		mTrayPrivacy:        "Mode confidentialité",
		mTrayShowInMenu:     "Afficher dans le menu",
		mTrayLanguage:       "Langue",
		mTrayLangAuto:       "Automatique (Windows)",
		mTrayOpenConfig:     "Ouvrir les paramètres",
		mTrayReload:         "Recharger les paramètres",
		mTrayOpenLog:        "Ouvrir le journal",
		mTrayDiagnose:       "Diagnostic…",
		mTrayQuit:           "Quitter",
		mTooltipPrivacy:     "(mode confidentialité)",
		mStatusPausedUntil:  "Mis en pause par vous jusqu'à %s",
		mStatusWaiting:      "En attente de Stremio",
		mStatusNoDiscord:    "Stremio ouvert · Discord introuvable",
		mStatusHidden:       "Stremio ouvert · présence masquée",
		mStatusMenu:         "Dans le menu de Stremio",
		mConfigInvalid:      "config.json invalide : %v",
		mSaveFailed:         "Impossible d'enregistrer config.json (%v).\nLa modification a été annulée.",
		mShortcutFailed:     "Impossible de créer le raccourci : %v",
		mShortcutCreated:    "Raccourci « Stremio (Discord) » créé sur le Bureau et dans le menu Démarrer.",
		mNoAdmin:            "StremioRPC ne doit pas être exécuté en tant qu'administrateur.\n\nOuvrez-le normalement (double-clic, sans « Exécuter en tant qu'administrateur »).",
		mLaunchFailed:       "Impossible d'ouvrir Stremio : %v",
		mInstallFailed:      "Échec de l'installation : %v",
		mInstallCancelled:   "Installation annulée : %v",
		mInstalledLaunch:    "Installé en mode raccourci !\n\nOuvrez Stremio avec le raccourci « Stremio (Discord) » (Bureau / menu Démarrer). StremioRPC s'ouvre et se ferme avec lui, et rien ne reste en arrière-plan.\n\nAstuce : épinglez ce raccourci à la barre des tâches à la place de Stremio.",
		mInstalledReplaced:  "Installé !\n\nLes raccourcis de Stremio (%d) ouvrent désormais Stremio avec StremioRPC : ouvrez simplement Stremio comme d'habitude. StremioRPC se ferme avec lui, et rien ne reste en arrière-plan.\n\nPour restaurer les raccourcis d'origine, lancez uninstall.bat.",
		mInstallNoAdmin:     "En mode raccourci, l'installation modifie les raccourcis de Stremio de votre compte : elle ne s'exécute donc pas en tant qu'administrateur.\n\nLancez install.bat normalement (double-clic, sans « Exécuter en tant qu'administrateur »).",
		mUninstallNoAdmin:   "Supprimé du registre, mais les raccourcis de Stremio ouvrent encore StremioRPC : ils ne peuvent être restaurés que sans droits d'administrateur.\n\nLancez uninstall.bat normalement (double-clic, sans « Exécuter en tant qu'administrateur ») avant de supprimer le dossier.",
		mInstalledElevated:  "Installé !\n\nFermez complètement Stremio et rouvrez-le.\nOuvrez ensuite StremioRPC.exe normalement (sans administrateur). Il démarrera aussi tout seul à la prochaine connexion.",
		mInstalledAuto:      "Installé !\n\nFermez complètement Stremio (y compris dans la zone de notification) et rouvrez-le.\n\n%s",
		mHowAuto:            "StremioRPC reste en attente, sans icône ni connexion, et ne s'active que lorsque Stremio est ouvert.",
		mHowAlways:          "StremioRPC reste toujours actif (run_mode « always ») et démarre avec Windows.",
		mStartFailed:        "\n\nImpossible de démarrer StremioRPC maintenant (%v) : ouvrez StremioRPC.exe manuellement.",
		mUninstallFailed:    "Échec de la désinstallation : %v",
		mUninstallCancelled: "Désinstallation annulée : %v",
		mUninstalled:        "Désinstallé. Redémarrez Stremio pour fermer le port de débogage.",
		mLogFailed:          "Impossible de créer le fichier journal (%v).\nStremioRPC continue de fonctionner, mais sans enregistrer les erreurs.",
		mOpenFailed:         "Impossible d'ouvrir %s : %v",
		mStopSent:           "Signal d'arrêt envoyé.",
		mStopNone:           "Aucune instance en cours d'exécution.",
		mDiagTitle:          "Diagnostic de StremioRPC %s",
		mDiagAllOK:          "Tout va bien.",
		mDiagRegistry:       "Registre WebView2",
		mDiagPort:           "Port de débogage",
		mDiagPage:           "Page de Stremio",
		mDiagAPI:            "API de Stremio",
		mDiagHook:           "Événements en temps réel",
		mDiagPlayer:         "Lecture du lecteur",
		mDiagDiscord:        "Discord",
		mDiagInstance:       "StremioRPC en cours d'exécution",
		mDiagLastActivity:   "Dernière activité envoyée",
		mDiagEmpty:          "(vide)",
		mDiagRegMissing:     "non configuré — lancez install.bat (%v)",
		mDiagPortDown:       "127.0.0.1:%d ne répond pas — Stremio est-il ouvert ? A-t-il été redémarré après l'installation ? (%v)",
		mDiagNoTrusted:      "aucune page de confiance parmi %d cibles",
		mDiagIgnored:        " · ignorées (non fiables) : %s — si l'une d'elles est vraiment Stremio, ajoutez son domaine à trusted_hosts",
		mDiagSuspicious:     "adresse de débogage suspecte : %s",
		mDiagNoCore:         "core introuvable (stremio-web a-t-il changé ?) — le titre et l'affiche viendront de Cinemeta, sans barre de progression",
		mDiagCoreOK:         "core disponible · écran actuel : %s",
		mDiagHookOK:         "hook installé sur la page",
		mDiagHookPending:    "hook pas encore installé (lecture périodique)",
		mDiagHookMissing:    "hook introuvable sur la page",
		mDiagPaused:         "en pause",
		mDiagPlaying:        "en lecture",
		mDiagIPC:            "IPC trouvé (discord-ipc-%d)",
		mDiagNoDiscord:      "Discord n'est pas ouvert (l'application de bureau est requise)",
		mDiagNotRunning:     "aucune instance en cours — ouvrez StremioRPC.exe",
		mDiagNoStatus:       "en cours d'exécution (pas encore de status.json)",
		mDiagStatus:         "v%s · %s (mis à jour %s)",
		mDiagLastErr:        " · dernière erreur Discord : %s",
	},
	"de": {
		mTrayDevices:        "Andere Geräte anzeigen (Handy, TV)",
		mTraySkip:           "Intro-überspringen-Knopf in Stremio",
		mDevicesOn:          "StremioRPC zeigt jetzt auch, was du auf anderen Geräten mit demselben Stremio-Konto ansiehst (Handy, TV), solange Stremio auf diesem PC mit deinem Konto geöffnet ist.\n\nUm sie auch bei geschlossenem Stremio zu zeigen, schalte die Option direkt darunter im Menü ein.",
		mTrayBackground:     "… auch wenn Stremio auf dem PC geschlossen ist",
		mBackgroundOn:       "StremioRPC zeigt andere Geräte jetzt auch, wenn Stremio auf diesem PC geschlossen ist.\n\n• Es startet mit Windows und bleibt im Hintergrund aktiv.\n• Deine Stremio-Sitzung wird auf diesem PC gespeichert, von Windows für deinen Benutzer verschlüsselt. Beim Ausschalten dieser Option wird sie gelöscht.",
		mPausedAt:           "Pausiert bei %s",
		mStatusNoSession:    "Andere Geräte: Öffne Stremio auf diesem PC mit deinem Konto",
		mOnOtherDevice:      "Schaut auf einem anderen Gerät",
		mSkipIntro:          "Intro überspringen",
		mSkipRecap:          "Rückblick überspringen",
		mSkipCredits:        "Abspann überspringen",
		mPausedShort:        "Pausiert",
		mTrayResume:         "Rich Presence fortsetzen",
		mTrayPause1h:        "1 Stunde pausieren",
		mTrayPrivacy:        "Privatsphäre-Modus",
		mTrayShowInMenu:     "Im Menü anzeigen",
		mTrayLanguage:       "Sprache",
		mTrayLangAuto:       "Automatisch (Windows)",
		mTrayOpenConfig:     "Einstellungen öffnen",
		mTrayReload:         "Einstellungen neu laden",
		mTrayOpenLog:        "Protokoll öffnen",
		mTrayDiagnose:       "Diagnose…",
		mTrayQuit:           "Beenden",
		mTooltipPrivacy:     "(Privatsphäre-Modus)",
		mStatusPausedUntil:  "Von dir pausiert bis %s",
		mStatusWaiting:      "Warte auf Stremio",
		mStatusNoDiscord:    "Stremio offen · Discord nicht gefunden",
		mStatusHidden:       "Stremio offen · Präsenz ausgeblendet",
		mStatusMenu:         "Im Stremio-Menü",
		mConfigInvalid:      "Ungültige config.json: %v",
		mSaveFailed:         "config.json konnte nicht gespeichert werden (%v).\nDie Änderung wurde rückgängig gemacht.",
		mShortcutFailed:     "Die Verknüpfung konnte nicht erstellt werden: %v",
		mShortcutCreated:    "Verknüpfung „Stremio (Discord)“ auf dem Desktop und im Startmenü erstellt.",
		mNoAdmin:            "StremioRPC darf nicht als Administrator ausgeführt werden.\n\nÖffne es normal (Doppelklick, ohne „Als Administrator ausführen“).",
		mLaunchFailed:       "Stremio konnte nicht geöffnet werden: %v",
		mInstallFailed:      "Installation fehlgeschlagen: %v",
		mInstallCancelled:   "Installation abgebrochen: %v",
		mInstalledLaunch:    "Im Verknüpfungsmodus installiert!\n\nÖffne Stremio über die Verknüpfung „Stremio (Discord)“ (Desktop / Startmenü). StremioRPC öffnet und schließt sich mit Stremio, und im Hintergrund läuft nichts weiter.\n\nTipp: Hefte diese Verknüpfung anstelle von Stremio an die Taskleiste.",
		mInstalledReplaced:  "Installiert!\n\nDie Stremio-Verknüpfungen (%d) öffnen Stremio jetzt zusammen mit StremioRPC: Öffne Stremio einfach wie immer. StremioRPC schließt sich mit Stremio, und im Hintergrund läuft nichts weiter.\n\nUm die ursprünglichen Verknüpfungen wiederherzustellen, führe uninstall.bat aus.",
		mInstallNoAdmin:     "Im Verknüpfungsmodus ändert die Installation die Stremio-Verknüpfungen deines Kontos und läuft deshalb nicht als Administrator.\n\nFühre install.bat normal aus (Doppelklick, ohne „Als Administrator ausführen“).",
		mUninstallNoAdmin:   "Aus der Registrierung entfernt, aber die Stremio-Verknüpfungen öffnen noch StremioRPC: Sie lassen sich nur ohne Administratorrechte wiederherstellen.\n\nFühre uninstall.bat normal aus (Doppelklick, ohne „Als Administrator ausführen“), bevor du den Ordner löschst.",
		mInstalledElevated:  "Installiert!\n\nSchließe Stremio vollständig und öffne es erneut.\nÖffne danach StremioRPC.exe normal (ohne Administrator). Es startet außerdem bei der nächsten Anmeldung von selbst.",
		mInstalledAuto:      "Installiert!\n\nSchließe Stremio vollständig (auch im Infobereich) und öffne es erneut.\n\n%s",
		mHowAuto:            "StremioRPC wartet im Hintergrund, ohne Symbol und ohne Verbindungen, und ist nur aktiv, solange Stremio geöffnet ist.",
		mHowAlways:          "StremioRPC ist immer aktiv (run_mode „always“) und startet mit Windows.",
		mStartFailed:        "\n\nStremioRPC konnte jetzt nicht gestartet werden (%v): Öffne StremioRPC.exe manuell.",
		mUninstallFailed:    "Deinstallation fehlgeschlagen: %v",
		mUninstallCancelled: "Deinstallation abgebrochen: %v",
		mUninstalled:        "Deinstalliert. Starte Stremio neu, um den Debugging-Port zu schließen.",
		mLogFailed:          "Die Protokolldatei konnte nicht erstellt werden (%v).\nStremioRPC funktioniert weiter, aber Fehler werden nicht protokolliert.",
		mOpenFailed:         "%s konnte nicht geöffnet werden: %v",
		mStopSent:           "Stoppsignal gesendet.",
		mStopNone:           "Keine Instanz läuft.",
		mDiagTitle:          "StremioRPC %s – Diagnose",
		mDiagAllOK:          "Alles in Ordnung.",
		mDiagRegistry:       "WebView2-Registrierung",
		mDiagPort:           "Debugging-Port",
		mDiagPage:           "Stremio-Seite",
		mDiagAPI:            "Stremio-API",
		mDiagHook:           "Echtzeit-Ereignisse",
		mDiagPlayer:         "Player-Abfrage",
		mDiagDiscord:        "Discord",
		mDiagInstance:       "StremioRPC läuft",
		mDiagLastActivity:   "Zuletzt gesendete Aktivität",
		mDiagEmpty:          "(leer)",
		mDiagRegMissing:     "nicht eingerichtet — führe install.bat aus (%v)",
		mDiagPortDown:       "127.0.0.1:%d antwortet nicht — ist Stremio geöffnet? Wurde es nach der Installation neu gestartet? (%v)",
		mDiagNoTrusted:      "keine vertrauenswürdige Seite unter %d Zielen",
		mDiagIgnored:        " · ignoriert (nicht vertrauenswürdig): %s — falls eine davon wirklich Stremio ist, füge die Domain zu trusted_hosts hinzu",
		mDiagSuspicious:     "verdächtige Debugging-Adresse: %s",
		mDiagNoCore:         "core nicht gefunden (hat sich stremio-web geändert?) — Titel und Poster kommen von Cinemeta, ohne Fortschrittsbalken",
		mDiagCoreOK:         "core verfügbar · aktueller Bildschirm: %s",
		mDiagHookOK:         "Hook auf der Seite installiert",
		mDiagHookPending:    "Hook noch nicht installiert (regelmäßige Abfrage)",
		mDiagHookMissing:    "Hook auf der Seite nicht gefunden",
		mDiagPaused:         "pausiert",
		mDiagPlaying:        "läuft",
		mDiagIPC:            "IPC gefunden (discord-ipc-%d)",
		mDiagNoDiscord:      "Discord ist nicht geöffnet (die Desktop-App wird benötigt)",
		mDiagNotRunning:     "keine Instanz läuft — öffne StremioRPC.exe",
		mDiagNoStatus:       "läuft (noch keine status.json)",
		mDiagStatus:         "v%s · %s (aktualisiert %s)",
		mDiagLastErr:        " · letzter Discord-Fehler: %s",
	},
	"it": {
		mTrayDevices:        "Mostra altri dispositivi (telefono, TV)",
		mTraySkip:           "Pulsante Salta sigla in Stremio",
		mDevicesOn:          "StremioRPC ora mostra anche ciò che guardi su altri dispositivi con lo stesso account Stremio (telefono, TV), finché Stremio è aperto su questo PC con il tuo account.\n\nPer mostrarli anche con Stremio chiuso, attiva l'opzione subito sotto questa nel menu.",
		mTrayBackground:     "… anche con Stremio chiuso sul PC",
		mBackgroundOn:       "StremioRPC ora mostra gli altri dispositivi anche con Stremio chiuso su questo PC.\n\n• Si avvia con Windows e resta in background.\n• La sessione di Stremio viene salvata su questo PC, cifrata da Windows per il tuo utente. Disattivando questa opzione viene eliminata.",
		mPausedAt:           "In pausa a %s",
		mStatusNoSession:    "Altri dispositivi: apri Stremio su questo PC con il tuo account",
		mOnOtherDevice:      "In visione su un altro dispositivo",
		mSkipIntro:          "Salta sigla",
		mSkipRecap:          "Salta riepilogo",
		mSkipCredits:        "Salta titoli di coda",
		mPausedShort:        "In pausa",
		mTrayResume:         "Riprendi la Rich Presence",
		mTrayPause1h:        "Metti in pausa per 1 ora",
		mTrayPrivacy:        "Modalità privacy",
		mTrayShowInMenu:     "Mostra quando sono nel menu",
		mTrayLanguage:       "Lingua",
		mTrayLangAuto:       "Automatica (Windows)",
		mTrayOpenConfig:     "Apri impostazioni",
		mTrayReload:         "Ricarica impostazioni",
		mTrayOpenLog:        "Apri registro",
		mTrayDiagnose:       "Diagnostica…",
		mTrayQuit:           "Esci",
		mTooltipPrivacy:     "(modalità privacy)",
		mStatusPausedUntil:  "Messo in pausa da te fino alle %s",
		mStatusWaiting:      "In attesa di Stremio",
		mStatusNoDiscord:    "Stremio aperto · Discord non trovato",
		mStatusHidden:       "Stremio aperto · presenza nascosta",
		mStatusMenu:         "Nel menu di Stremio",
		mConfigInvalid:      "config.json non valido: %v",
		mSaveFailed:         "Impossibile salvare config.json (%v).\nLa modifica è stata annullata.",
		mShortcutFailed:     "Impossibile creare il collegamento: %v",
		mShortcutCreated:    "Collegamento \"Stremio (Discord)\" creato sul Desktop e nel menu Start.",
		mNoAdmin:            "StremioRPC non deve essere eseguito come amministratore.\n\nAprilo normalmente (doppio clic, senza \"Esegui come amministratore\").",
		mLaunchFailed:       "Impossibile aprire Stremio: %v",
		mInstallFailed:      "Installazione non riuscita: %v",
		mInstallCancelled:   "Installazione annullata: %v",
		mInstalledLaunch:    "Installato in modalità collegamento!\n\nApri Stremio con il collegamento \"Stremio (Discord)\" (Desktop / menu Start). StremioRPC si apre e si chiude insieme a Stremio e niente resta in esecuzione in background.\n\nSuggerimento: aggiungi questo collegamento alla barra delle applicazioni al posto di Stremio.",
		mInstalledReplaced:  "Installato!\n\nI collegamenti di Stremio (%d) ora aprono Stremio insieme a StremioRPC: apri Stremio come sempre. StremioRPC si chiude insieme a Stremio e niente resta in esecuzione in background.\n\nPer ripristinare i collegamenti originali, esegui uninstall.bat.",
		mInstallNoAdmin:     "In modalità collegamento, l'installazione modifica i collegamenti di Stremio del tuo account, quindi non viene eseguita come amministratore.\n\nEsegui install.bat normalmente (doppio clic, senza \"Esegui come amministratore\").",
		mUninstallNoAdmin:   "Rimosso dal registro, ma i collegamenti di Stremio aprono ancora StremioRPC: si possono ripristinare solo senza diritti di amministratore.\n\nEsegui uninstall.bat normalmente (doppio clic, senza \"Esegui come amministratore\") prima di eliminare la cartella.",
		mInstalledElevated:  "Installato!\n\nChiudi completamente Stremio e riaprilo.\nPoi apri StremioRPC.exe normalmente (senza amministratore). Si avvierà anche da solo al prossimo accesso.",
		mInstalledAuto:      "Installato!\n\nChiudi completamente Stremio (anche dall'area di notifica) e riaprilo.\n\n%s",
		mHowAuto:            "StremioRPC resta in attesa, senza icona e senza connessioni, e si attiva solo mentre Stremio è aperto.",
		mHowAlways:          "StremioRPC resta sempre attivo (run_mode \"always\") e si avvia con Windows.",
		mStartFailed:        "\n\nImpossibile avviare StremioRPC ora (%v): apri StremioRPC.exe manualmente.",
		mUninstallFailed:    "Disinstallazione non riuscita: %v",
		mUninstallCancelled: "Disinstallazione annullata: %v",
		mUninstalled:        "Disinstallato. Riavvia Stremio per chiudere la porta di debug.",
		mLogFailed:          "Impossibile creare il file di registro (%v).\nStremioRPC continua a funzionare, ma senza registrare gli errori.",
		mOpenFailed:         "Impossibile aprire %s: %v",
		mStopSent:           "Segnale di arresto inviato.",
		mStopNone:           "Nessuna istanza in esecuzione.",
		mDiagTitle:          "Diagnostica di StremioRPC %s",
		mDiagAllOK:          "Tutto a posto.",
		mDiagRegistry:       "Registro di WebView2",
		mDiagPort:           "Porta di debug",
		mDiagPage:           "Pagina di Stremio",
		mDiagAPI:            "API di Stremio",
		mDiagHook:           "Eventi in tempo reale",
		mDiagPlayer:         "Lettura del player",
		mDiagDiscord:        "Discord",
		mDiagInstance:       "StremioRPC in esecuzione",
		mDiagLastActivity:   "Ultima attività inviata",
		mDiagEmpty:          "(vuoto)",
		mDiagRegMissing:     "non configurato — esegui install.bat (%v)",
		mDiagPortDown:       "127.0.0.1:%d non risponde — Stremio è aperto? È stato riavviato dopo l'installazione? (%v)",
		mDiagNoTrusted:      "nessuna pagina attendibile tra %d destinazioni",
		mDiagIgnored:        " · ignorate (non attendibili): %s — se una di queste è davvero Stremio, aggiungi il dominio in trusted_hosts",
		mDiagSuspicious:     "indirizzo di debug sospetto: %s",
		mDiagNoCore:         "core non trovato (stremio-web è cambiato?) — titolo e locandina arriveranno da Cinemeta, senza barra di avanzamento",
		mDiagCoreOK:         "core disponibile · schermata attuale: %s",
		mDiagHookOK:         "hook installato nella pagina",
		mDiagHookPending:    "hook non ancora installato (lettura periodica)",
		mDiagHookMissing:    "hook non trovato nella pagina",
		mDiagPaused:         "in pausa",
		mDiagPlaying:        "in riproduzione",
		mDiagIPC:            "IPC trovato (discord-ipc-%d)",
		mDiagNoDiscord:      "Discord non è aperto (serve l'app desktop)",
		mDiagNotRunning:     "nessuna istanza in esecuzione — apri StremioRPC.exe",
		mDiagNoStatus:       "in esecuzione (ancora senza status.json)",
		mDiagStatus:         "v%s · %s (aggiornato %s)",
		mDiagLastErr:        " · ultimo errore di Discord: %s",
	},
	"ja": {
		mTrayDevices:        "他のデバイスを表示（スマホ、TV）",
		mTraySkip:           "Stremioに「オープニングをスキップ」ボタンを表示",
		mDevicesOn:          "このPCで自分のアカウントのStremioを開いている間、同じアカウントの他のデバイス（スマホ、TV）で視聴中の作品も表示します。\n\nStremioを閉じている間も表示するには、メニューのすぐ下のオプションをオンにしてください。",
		mTrayBackground:     "… PCでStremioを閉じている間も表示",
		mBackgroundOn:       "このPCでStremioを閉じている間も、他のデバイスを表示するようになりました。\n\n• Windowsと同時に起動し、バックグラウンドで動作します。\n• Stremioのセッションは、Windowsがあなたのユーザー用に暗号化してこのPCに保存します。このオプションをオフにすると削除されます。",
		mPausedAt:           "一時停止中 %s",
		mStatusNoSession:    "他のデバイス：このPCで自分のアカウントのStremioを開いてください",
		mOnOtherDevice:      "他のデバイスで視聴中",
		mSkipIntro:          "オープニングをスキップ",
		mSkipRecap:          "あらすじをスキップ",
		mSkipCredits:        "エンディングをスキップ",
		mPausedShort:        "一時停止中",
		mTrayResume:         "Rich Presence を再開",
		mTrayPause1h:        "1時間停止",
		mTrayPrivacy:        "プライバシーモード",
		mTrayShowInMenu:     "メニュー表示中も表示",
		mTrayLanguage:       "言語",
		mTrayLangAuto:       "自動 (Windows)",
		mTrayOpenConfig:     "設定を開く",
		mTrayReload:         "設定を再読み込み",
		mTrayOpenLog:        "ログを開く",
		mTrayDiagnose:       "診断…",
		mTrayQuit:           "終了",
		mTooltipPrivacy:     "(プライバシーモード)",
		mStatusPausedUntil:  "%s まで停止中",
		mStatusWaiting:      "Stremio を待っています",
		mStatusNoDiscord:    "Stremio 起動中 · Discord が見つかりません",
		mStatusHidden:       "Stremio 起動中 · 表示を非表示",
		mStatusMenu:         "Stremio のメニュー",
		mConfigInvalid:      "config.json が正しくありません: %v",
		mSaveFailed:         "config.json を保存できませんでした (%v)。\n変更は取り消されました。",
		mShortcutFailed:     "ショートカットを作成できませんでした: %v",
		mShortcutCreated:    "デスクトップとスタートメニューにショートカット「Stremio (Discord)」を作成しました。",
		mNoAdmin:            "StremioRPC は管理者として実行しないでください。\n\n通常どおり開いてください (ダブルクリック、「管理者として実行」は使わない)。",
		mLaunchFailed:       "Stremio を開けませんでした: %v",
		mInstallFailed:      "インストールに失敗しました: %v",
		mInstallCancelled:   "インストールがキャンセルされました: %v",
		mInstalledLaunch:    "ショートカットモードでインストールしました！\n\nショートカット「Stremio (Discord)」(デスクトップ / スタートメニュー) から Stremio を開いてください。StremioRPC は Stremio と一緒に起動・終了し、バックグラウンドには何も残りません。\n\nヒント: このショートカットを Stremio の代わりにタスクバーにピン留めしてください。",
		mInstalledReplaced:  "インストールしました！\n\nStremio のショートカット (%d 個) から Stremio と StremioRPC が一緒に起動するようになりました。いつもどおり Stremio を開くだけです。StremioRPC は Stremio と一緒に終了し、バックグラウンドには何も残りません。\n\n元のショートカットに戻すには uninstall.bat を実行してください。",
		mInstallNoAdmin:     "ショートカットモードのインストールはあなたのアカウントの Stremio ショートカットを変更するため、管理者としては実行しません。\n\ninstall.bat を通常どおり実行してください (ダブルクリック、「管理者として実行」は使わない)。",
		mUninstallNoAdmin:   "レジストリからは削除しましたが、Stremio のショートカットはまだ StremioRPC を開きます。ショートカットは管理者権限なしでのみ元に戻せます。\n\nフォルダーを削除する前に、uninstall.bat を通常どおり実行してください (ダブルクリック、「管理者として実行」は使わない)。",
		mInstalledElevated:  "インストールしました！\n\nStremio を完全に終了してから、もう一度開いてください。\nその後、StremioRPC.exe を通常どおり (管理者ではなく) 開いてください。次回のサインインからは自動で起動します。",
		mInstalledAuto:      "インストールしました！\n\nStremio を完全に終了して (タスクトレイも含む)、もう一度開いてください。\n\n%s",
		mHowAuto:            "StremioRPC はアイコンも接続もない状態で待機し、Stremio が開いている間だけ動作します。",
		mHowAlways:          "StremioRPC は常に動作し (run_mode \"always\")、Windows と一緒に起動します。",
		mStartFailed:        "\n\nStremioRPC を今起動できませんでした (%v)。StremioRPC.exe を手動で開いてください。",
		mUninstallFailed:    "アンインストールに失敗しました: %v",
		mUninstallCancelled: "アンインストールがキャンセルされました: %v",
		mUninstalled:        "アンインストールしました。デバッグポートを閉じるには Stremio を再起動してください。",
		mLogFailed:          "ログファイルを作成できませんでした (%v)。\nStremioRPC は動作を続けますが、エラーは記録されません。",
		mOpenFailed:         "%s を開けませんでした: %v",
		mStopSent:           "停止信号を送信しました。",
		mStopNone:           "実行中のインスタンスはありません。",
		mDiagTitle:          "StremioRPC %s の診断",
		mDiagAllOK:          "問題ありません。",
		mDiagRegistry:       "WebView2 のレジストリ",
		mDiagPort:           "デバッグポート",
		mDiagPage:           "Stremio のページ",
		mDiagAPI:            "Stremio の API",
		mDiagHook:           "リアルタイムイベント",
		mDiagPlayer:         "プレーヤーの読み取り",
		mDiagDiscord:        "Discord",
		mDiagInstance:       "StremioRPC の実行状態",
		mDiagLastActivity:   "最後に送信したアクティビティ",
		mDiagEmpty:          "(空)",
		mDiagRegMissing:     "未設定 — install.bat を実行してください (%v)",
		mDiagPortDown:       "127.0.0.1:%d が応答しません — Stremio は開いていますか？インストール後に再起動しましたか？ (%v)",
		mDiagNoTrusted:      "%d 個のターゲットに信頼できるページがありません",
		mDiagIgnored:        " · 無視 (信頼できない): %s — このどれかが本当に Stremio なら、そのドメインを trusted_hosts に追加してください",
		mDiagSuspicious:     "不審なデバッグアドレス: %s",
		mDiagNoCore:         "core が見つかりません (stremio-web が変わった？) — タイトルとポスターは Cinemeta から取得し、進行バーは表示されません",
		mDiagCoreOK:         "core 利用可能 · 現在の画面: %s",
		mDiagHookOK:         "ページにフックを設定済み",
		mDiagHookPending:    "フックはまだ設定されていません (定期読み取りを使用)",
		mDiagHookMissing:    "ページにフックが見つかりません",
		mDiagPaused:         "一時停止中",
		mDiagPlaying:        "再生中",
		mDiagIPC:            "IPC を検出 (discord-ipc-%d)",
		mDiagNoDiscord:      "Discord が開いていません (デスクトップアプリが必要です)",
		mDiagNotRunning:     "実行中のインスタンスがありません — StremioRPC.exe を開いてください",
		mDiagNoStatus:       "実行中 (status.json はまだありません)",
		mDiagStatus:         "v%s · %s (更新 %s)",
		mDiagLastErr:        " · Discord の最後のエラー: %s",
	},
}
