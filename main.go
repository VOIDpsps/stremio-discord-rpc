package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"time"
)

const appName = "StremioRPC"

var (
	version = "2.3.0"
	debugOn atomic.Bool // read by several goroutines (CDP, diagnostics)
	logPath string      // the log file actually in use (tray "Abrir log")
	logger  = log.New(os.Stderr, "", log.LstdFlags)
)

func logf(format string, a ...any) { logger.Printf(format, a...) }

func debugf(format string, a ...any) {
	if debugOn.Load() {
		logger.Printf("[debug] "+format, a...)
	}
}

func main() {
	install := flag.Bool("install", false, "habilita a porta de depuração do WebView2 no Stremio e inicia com o Windows")
	uninstall := flag.Bool("uninstall", false, "desfaz o --install")
	stop := flag.Bool("stop", false, "encerra a instância em execução")
	console := flag.Bool("console", false, "mostra o log no console (útil para testar)")
	diagnose := flag.Bool("diagnose", false, "verifica cada etapa (registro, Stremio, Discord) e mostra o resultado")
	launch := flag.Bool("launch", false, "abre o Stremio com a porta de depuração (sem registro/admin) e o StremioRPC")
	elevatedStep := flag.Bool("elevated-step", false, "uso interno: etapa de registro executada pelo UAC")
	fromLaunch := flag.Bool("from-launch", false, "uso interno: iniciado pelo atalho junto com o Stremio")
	shortcut := flag.Bool("shortcut", false, "cria o atalho \"Stremio (Discord)\" (Área de Trabalho e Menu Iniciar)")
	flag.Parse()

	dir := exeDir()
	cfgPath := filepath.Join(dir, "config.json")
	elevated := isElevated()

	if *console || *stop || *diagnose {
		attachConsole()
	}

	// An elevated process must not write into this (user-writable) folder:
	// a planted link could redirect the write to a system file. So when
	// elevated: no log file, config read-only.
	var cfg Config
	var err error
	if elevated {
		cfg, err = readConfig(cfgPath)
	} else {
		setupLog(filepath.Join(dir, "stremio-rpc.log"), *console)
		cfg, err = loadConfig(cfgPath)
	}
	if err != nil {
		logf("config.json inválido (%v) — usando padrões", err)
	}
	debugOn.Store(cfg.Debug || *console)

	switch {
	case *diagnose:
		report := formatDiagnosis(runDiagnosis(cfg, dir, false))
		fmt.Println(report)
		notify(report)
		return
	case *stop:
		if signalStop() {
			fmt.Println("Sinal de parada enviado.")
		} else {
			fmt.Println("Nenhuma instância em execução.")
		}
		return
	case *install:
		installFlow(cfg, elevated, *elevatedStep)
		return
	case *shortcut && !elevated:
		if err := createShortcuts(); err != nil {
			fail("Não foi possível criar o atalho: %v", err)
		}
		notify("Atalho \"Stremio (Discord)\" criado na Área de Trabalho e no Menu Iniciar.")
		return
	case *uninstall:
		uninstallFlow(elevated, *elevatedStep)
		return
	}

	if elevated {
		notify("O StremioRPC não deve ser executado como administrador.\n\n" +
			"Abra-o normalmente (duplo clique, sem \"Executar como administrador\").")
		os.Exit(1)
	}

	if *launch {
		if err := launchStremio(cfg.CDPPort); err != nil {
			fail("Não foi possível abrir o Stremio: %v", err)
		}
		return
	}

	release, ok := singleInstance()
	// Started by the shortcut while the previous instance is still closing
	// (Stremio reopened quickly): wait for it instead of giving up, or this
	// Stremio session would have no presence.
	for wait := time.Now().Add(20 * time.Second); !ok && *fromLaunch && time.Now().Before(wait); {
		time.Sleep(500 * time.Millisecond)
		release, ok = singleInstance()
	}
	if !ok {
		logf("já existe uma instância em execução — saindo")
		return
	}
	defer release()

	// Started by the "Stremio (Discord)" shortcut: always leave with Stremio,
	// even when config.json says "auto" (no idle process left behind).
	if *fromLaunch && cfg.RunMode != "launch" {
		cfg.RunMode = "launch"
	}

	logf("%s %s iniciado (porta CDP %d, intervalo %ds)", appName, version, cfg.CDPPort, cfg.PollInterval)
	run(&cfg)
}

func installFlow(cfg Config, elevated, step bool) {
	err := doInstall(cfg.CDPPort, cfg.RunMode)
	if step { // we are the UAC copy: report through the exit code only
		if err != nil {
			notify("Falha na instalação: " + err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
	if err != nil && isAccessDenied(err) && !elevated {
		code, uerr := runElevated("--install --elevated-step")
		if uerr != nil {
			fail("Instalação cancelada: %v", uerr)
		}
		if code != 0 {
			os.Exit(1) // the elevated copy already showed the error
		}
		err = nil
	}
	if err != nil {
		fail("Falha na instalação: %v", err)
	}
	if cfg.RunMode == "launch" {
		if !elevated {
			if err := createShortcuts(); err != nil {
				fail("Não foi possível criar o atalho: %v", err)
			}
		}
		notify("Instalado no modo atalho!\n\nAbra o Stremio pelo atalho \"Stremio (Discord)\" " +
			"(Área de Trabalho / Menu Iniciar). O StremioRPC abre e fecha junto com ele " +
			"e não fica nada rodando em segundo plano.\n\nDica: fixe esse atalho na barra de tarefas " +
			"no lugar do Stremio.")
		return
	}
	if elevated {
		// Started "as administrator": don't launch the app elevated.
		notify("Instalado!\n\nFeche o Stremio por completo e abra de novo.\n" +
			"Depois abra o StremioRPC.exe normalmente (sem administrador) — " +
			"ele também iniciará sozinho no próximo login.")
		return
	}
	how := "O StremioRPC fica em espera, sem ícone e sem conexões, e só ativa enquanto o Stremio estiver aberto."
	if cfg.RunMode == "always" {
		how = "O StremioRPC fica sempre ativo (run_mode \"always\") e inicia junto com o Windows."
	}
	msg := "Instalado!\n\nFeche o Stremio completamente (inclusive na bandeja) e abra de novo.\n\n" + how
	if err := startDetached(); err != nil {
		msg += "\n\nNão consegui iniciar o StremioRPC agora (" + err.Error() + "): abra o StremioRPC.exe manualmente."
	}
	notify(msg)
}

func uninstallFlow(elevated, step bool) {
	signalStop()
	if !step && !elevated {
		removeShortcuts()
	}
	err := doUninstall()
	if step {
		if err != nil {
			notify("Falha ao desinstalar: " + err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
	if err != nil && isAccessDenied(err) && !elevated {
		code, uerr := runElevated("--uninstall --elevated-step")
		if uerr != nil {
			fail("Desinstalação cancelada: %v", uerr)
		}
		if code != 0 {
			os.Exit(1)
		}
		err = nil
	}
	if err != nil {
		fail("Falha ao desinstalar: %v", err)
	}
	notify("Desinstalado. Reinicie o Stremio para fechar a porta de depuração.")
}

func run(cfg *Config) { runIn(cfg, filepath.Join(exeDir(), "config.json")) }

func runIn(cfg *Config, cfgPath string) {
	stop := stopSignalFn()

	// The mode is fixed for this process: config edits apply to the next
	// session's settings but never switch the lifecycle mid-run.
	mode := cfg.RunMode
	if mode == "always" {
		runSession(cfg, cfgPath, stop, nil)
		return
	}

	// "auto": idle until Stremio opens, active while it is open, idle
	// again when it closes. "launch": started by the shortcut together with
	// Stremio; exits when Stremio closes.
	var deadline time.Time
	if mode == "launch" {
		deadline = time.Now().Add(90 * time.Second)
	}
	for {
		pid := waitForStremio(stop, deadline)
		if pid == 0 {
			if !deadline.IsZero() {
				logf("Stremio não abriu — encerrando")
			}
			return
		}
		// Re-read the config each session so edits apply on the next open.
		if c, err := loadConfig(cfgPath); err == nil {
			cfg = &c
		} else {
			logf("config.json inválido (%v) — mantendo a configuração anterior", err)
		}
		debugOn.Store(cfg.Debug || debugOn.Load())
		logf("Stremio aberto (pid %d) — ativando", pid)
		quit := runSession(cfg, cfgPath, stop, processExited(pid))
		if quit || mode == "launch" {
			if mode == "launch" && !quit {
				logf("Stremio fechado — encerrando (modo atalho)")
			}
			return
		}
		releaseMemory()
		logf("Stremio fechado — em espera (sem conexões, sem ícone)")
		deadline = time.Time{}
	}
}

// runSession runs the full app (tray, DevTools, Discord) until Stremio
// closes or the user quits.
func runSession(cfg *Config, cfgPath string, stop, ended <-chan struct{}) (quit bool) {
	app := NewApp(*cfg, cfgPath)
	var tray *Tray
	if cfg.TrayIcon {
		tray = StartTray(app)
	}
	quit = app.Run(stop, ended)
	tray.Close()
	return quit
}

// waitForStremio checks the process list every 3 s (a cheap snapshot, no
// network, no window) until Stremio runs. 0 = stopped or deadline passed.
func waitForStremio(stop <-chan struct{}, deadline time.Time) uint32 {
	tick := time.NewTicker(stremioPollEvery)
	defer tick.Stop()
	for {
		if pid := findStremio(); pid != 0 {
			return pid
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return 0
		}
		select {
		case <-stop:
			return 0
		case <-tick.C:
		}
	}
}

func releaseMemory() {
	runtime.GC()
	debug.FreeOSMemory()
}

// setupLog opens the log next to the exe, falling back to
// %LOCALAPPDATA%\StremioRPC when that folder is not writable (the app has
// no window: without a log, problems would be invisible).
func setupLog(path string, toConsole bool) {
	open := func(p string) (*os.File, error) {
		// Keep the log small: start over when it passes 1 MB.
		if fi, err := os.Stat(p); err == nil && fi.Size() > 1<<20 {
			if err := os.Remove(p); err != nil {
				_ = os.Truncate(p, 0)
			}
		}
		return os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	}
	f, err := open(path)
	if err != nil {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			alt := filepath.Join(base, "StremioRPC", "stremio-rpc.log")
			if os.MkdirAll(filepath.Dir(alt), 0o755) == nil {
				if f2, err2 := open(alt); err2 == nil {
					f, path, err = f2, alt, nil
				}
			}
		}
	}
	if err != nil {
		notify("Não foi possível criar o arquivo de log (" + err.Error() + ").\nO StremioRPC continua funcionando, mas sem registro de erros.")
		return
	}
	logPath = path
	var w io.Writer = f
	if toConsole {
		w = io.MultiWriter(f, os.Stdout)
	}
	logger.SetOutput(w)
}

func fail(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	logf("%s", msg)
	notify(msg)
	os.Exit(1)
}

var errUnsupported = errors.New("disponível apenas no Windows")
