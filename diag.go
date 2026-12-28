package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type check struct {
	Name   string
	OK     bool
	Detail string
}

// runDiagnosis checks every link of the chain, in order:
// registry → DevTools port → Stremio page → Stremio API → real-time hook →
// player → Discord → running instance (+ last activity sent). inProcess=true when called from the tray of the
// running instance.
func runDiagnosis(cfg Config, dir string, inProcess bool) []check {
	var out []check
	add := func(name string, ok bool, format string, a ...any) {
		out = append(out, check{name, ok, fmt.Sprintf(format, a...)})
	}

	// 1. Registry (WebView2 policy) — only meaningful on Windows.
	if val, err := policyValue(); err == nil {
		want := fmt.Sprintf("--remote-debugging-port=%d", cfg.CDPPort)
		add("Registro do WebView2", strings.Contains(val, want), "%s", firstNonEmpty(val, "(vazio)"))
	} else if err != errUnsupported {
		add("Registro do WebView2", false, "não configurado — rode install.bat (%v)", err)
	}

	// 2. DevTools endpoint.
	cdp := NewCDP(cfg.CDPPort, cfg.TrustedHosts)
	defer cdp.Close()
	browser, err := cdp.Version()
	if err != nil {
		add("Porta de depuração", false, "127.0.0.1:%d não responde — o Stremio está aberto? Foi reiniciado depois do install? (%v)", cfg.CDPPort, err)
		return finishDiagnosis(out, cfg, dir, inProcess)
	}
	add("Porta de depuração", true, "127.0.0.1:%d · %s", cfg.CDPPort, browser)

	// 3. Stremio page.
	targets, err := cdp.listTargets()
	t := pickTarget(targets, cfg.TrustedHosts)
	if err != nil || t == nil {
		detail := fmt.Sprintf("nenhuma página confiável entre %d alvos", len(targets))
		if u := untrustedPages(targets, cfg.TrustedHosts); len(u) > 0 {
			detail += " · ignoradas (não confiáveis): " + strings.Join(u, ", ") +
				" — se uma delas for mesmo o Stremio, adicione o domínio em trusted_hosts"
		}
		add("Página do Stremio", false, "%s", detail)
		return finishDiagnosis(out, cfg, dir, inProcess)
	}
	if !loopbackWS(t.WebSocketDebuggerURL, cfg.CDPPort) {
		add("Página do Stremio", false, "endereço de depuração suspeito: %s", cleanText(t.WebSocketDebuggerURL))
		return finishDiagnosis(out, cfg, dir, inProcess)
	}
	add("Página do Stremio", true, "%s", cleanText(t.URL))

	// 4. Stremio API + hook.
	var probe struct {
		Core      bool   `json:"core"`
		Transport bool   `json:"transport"`
		Hook      bool   `json:"hook"`
		Route     string `json:"route"`
	}
	err = cdp.Evaluate(`(() => {
		const c = window.core || (window.services && window.services.core);
		return { core: !!c, transport: !!(c && ((c.transport && c.transport.getState) || c.getState)),
			hook: !!(window.__srpc && typeof window.__stremioRPC === 'function'),
			route: (location.hash || '').replace(/^#\/?/, '').split(/[/?]/)[0] || 'board' };
	})()`, &probe)
	switch {
	case err != nil:
		add("API do Stremio", false, "%v", err)
	case !probe.Transport:
		add("API do Stremio", false, "core não encontrado (stremio-web mudou?) — título/pôster virão do Cinemeta, sem barra de tempo")
	default:
		add("API do Stremio", true, "core disponível · tela atual: %s", probe.Route)
	}
	if err == nil {
		if probe.Hook {
			add("Eventos em tempo real", true, "hook instalado na página")
		} else if inProcess || !instanceRunning() {
			add("Eventos em tempo real", false, "hook ainda não instalado (usando leitura periódica)")
		} else {
			add("Eventos em tempo real", false, "hook não encontrado na página")
		}
	}

	// 5. Player sample.
	if err == nil && probe.Route == "player" {
		var st PlayerState
		if err := cdp.Evaluate(collectJS, &st); err != nil {
			add("Leitura do player", false, "%v", err)
		} else {
			sanitizeState(&st)
			paused := "?"
			if st.Paused != nil {
				paused = map[bool]string{true: "pausado", false: "tocando"}[*st.Paused]
			}
			add("Leitura do player", st.Core && st.ID != "", "%s %s (%s) · %s / %s · %s",
				st.Type, firstNonEmpty(st.Name, st.ID), st.VideoID,
				clock(st.Time), clock(st.Duration), paused)
		}
	}
	return finishDiagnosis(out, cfg, dir, inProcess)
}

func finishDiagnosis(out []check, cfg Config, dir string, inProcess bool) []check {
	// 6. Discord pipe.
	found := -1
	for i := 0; i < 10; i++ {
		if c, err := dialDiscord(i); err == nil {
			c.Close()
			found = i
			break
		}
	}
	if found >= 0 {
		out = append(out, check{"Discord", true, fmt.Sprintf("IPC encontrado (discord-ipc-%d)", found)})
	} else {
		out = append(out, check{"Discord", false, "Discord não está aberto (o app de desktop é obrigatório)"})
	}

	// 7. Running instance (status.json).
	running := inProcess || instanceRunning()
	var st Status
	data, err := os.ReadFile(filepath.Join(dir, "status.json"))
	if err == nil {
		_ = json.Unmarshal(data, &st)
	}
	switch {
	case !running:
		out = append(out, check{"StremioRPC em execução", false, "nenhuma instância rodando — abra o StremioRPC.exe"})
	case err != nil:
		out = append(out, check{"StremioRPC em execução", true, "rodando (sem status.json ainda)"})
	default:
		detail := fmt.Sprintf("v%s · %s (atualizado %s)", st.Version, st.Summary, st.UpdatedAt.Format("15:04:05"))
		if st.LastError != "" {
			detail += " · último erro do Discord: " + st.LastError
		}
		out = append(out, check{"StremioRPC em execução", st.LastError == "", detail})
		if st.Activity != nil {
			b, _ := json.Marshal(st.Activity)
			out = append(out, check{"Última atividade enviada", true, string(b)})
		}
	}
	return out
}

func formatDiagnosis(checks []check) string {
	var b strings.Builder
	b.WriteString("Diagnóstico do StremioRPC " + version + "\n\n")
	okAll := true
	for _, c := range checks {
		mark := "✔"
		if !c.OK {
			mark, okAll = "✖", false
		}
		fmt.Fprintf(&b, "%s %s: %s\n", mark, c.Name, c.Detail)
	}
	if okAll {
		b.WriteString("\nTudo certo.")
	}
	return b.String()
}

func clock(ms float64) string {
	s := int(ms / 1000)
	if s <= 0 {
		return "--:--"
	}
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
