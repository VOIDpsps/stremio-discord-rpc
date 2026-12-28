package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// hookSource returns hook.js with the trusted-origin list baked in, so the
// hook stays inert on any page that is not Stremio's UI (it is registered
// for every future document of the tab).
func hookSource(trusted []string) string {
	b, _ := json.Marshal(trusted)
	return strings.Replace(hookJS, "/*TRUSTED*/[]", string(b), 1)
}

// bindingName is the function exposed to Stremio's page; calling it
// produces a Runtime.bindingCalled event here (instant updates).
const bindingName = "__stremioRPC"

//go:embed hook.js
var hookJS string

type cdpTarget struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

type cdpResponse struct {
	Result json.RawMessage
	Err    error
}

// CDP is a small Chrome DevTools Protocol client: one websocket, a reader
// goroutine dispatching responses by id and forwarding binding events.
type CDP struct {
	port    int
	trusted []string
	http    *http.Client

	mu      sync.Mutex
	ws      *wsConn
	url     string
	nextID  int
	pending map[int]chan cdpResponse

	// Main-frame JS context and its origin, as reported by the browser
	// (Runtime.executionContextCreated). The page cannot forge these, so
	// trust decisions are based on them, never on values the page returns.
	frameID    string
	mainCtx    int
	mainOrigin string
	closing    bool // Close() in progress: not an unexpected drop

	// Events receives a value every time the page hook calls the binding.
	Events chan string
}

func NewCDP(port int, trusted []string) *CDP {
	if trusted == nil {
		trusted = defaultTrustedHosts
	}
	return &CDP{
		port:    port,
		trusted: trusted,
		http:    &http.Client{Timeout: 2 * time.Second},
		Events:  make(chan string, 16),
	}
}

var errNoStremioPage = errors.New("página do Stremio não encontrada")

func (c *CDP) listTargets() ([]cdpTarget, error) {
	resp, err := c.http.Get(fmt.Sprintf("http://127.0.0.1:%d/json/list", c.port))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var targets []cdpTarget
	// A real target list is a few KB; refuse anything absurd.
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&targets)
	if err != nil {
		return nil, fmt.Errorf("lista de páginas inválida: %w", err)
	}
	return targets, nil
}

// pickTarget returns the first page served from a trusted Stremio origin.
// Pages from anywhere else are never read, even if they are the only one.
func pickTarget(targets []cdpTarget, trusted []string) *cdpTarget {
	for i := range targets {
		t := &targets[i]
		if t.Type == "page" && t.WebSocketDebuggerURL != "" && trustedPage(t.URL, trusted) {
			return t
		}
	}
	return nil
}

// untrustedPages lists page URLs that were ignored (for diagnostics).
func untrustedPages(targets []cdpTarget, trusted []string) []string {
	var out []string
	for _, t := range targets {
		if t.Type == "page" && !trustedPage(t.URL, trusted) {
			out = append(out, cleanText(t.URL))
		}
	}
	return out
}

func (c *CDP) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ws != nil
}

func (c *CDP) connect() error {
	c.mu.Lock()
	if c.ws != nil {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()

	targets, err := c.listTargets()
	if err != nil {
		return err
	}
	t := pickTarget(targets, c.trusted)
	if t == nil {
		return errNoStremioPage
	}
	// A rogue process holding the port could point us anywhere.
	if !loopbackWS(t.WebSocketDebuggerURL, c.port) {
		return fmt.Errorf("endereço de depuração suspeito recusado: %s", cleanText(t.WebSocketDebuggerURL))
	}
	ws, err := wsDial(t.WebSocketDebuggerURL, 3*time.Second)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.ws, c.url = ws, t.URL
	c.pending = map[int]chan cdpResponse{}
	c.frameID, c.mainCtx, c.mainOrigin = t.ID, 0, ""
	c.mu.Unlock()
	go c.readLoop(ws)
	debugf("CDP conectado em %s", cleanText(t.URL))

	if raw, err := c.call("Page.getFrameTree", map[string]any{}); err == nil {
		var ft struct {
			FrameTree struct {
				Frame struct {
					ID string `json:"id"`
				} `json:"frame"`
			} `json:"frameTree"`
		}
		if json.Unmarshal(raw, &ft) == nil && ft.FrameTree.Frame.ID != "" {
			c.mu.Lock()
			c.frameID = ft.FrameTree.Frame.ID
			c.mu.Unlock()
		}
	}

	// Runtime.enable is REQUIRED: its executionContext* events tell us the
	// main frame's context and origin, which every trust decision (and so
	// every read) depends on. It also makes Chrome re-create the binding in
	// each new document (reloads, Stremio updates).
	if _, err := c.call("Runtime.enable", map[string]any{}); err != nil {
		c.drop(ws, err)
		return fmt.Errorf("Runtime.enable falhou: %w", err)
	}
	// Real-time hook: a failure here only costs the instant updates (the
	// regular poll keeps working), so it is logged and the read continues.
	if _, err := c.call("Runtime.addBinding", map[string]any{"name": bindingName}); err != nil {
		logf("eventos em tempo real indisponíveis (addBinding: %v) — seguindo pela leitura periódica", err)
	}
	if _, err := c.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": hookSource(c.trusted)}); err != nil {
		logf("eventos em tempo real indisponíveis após recarregar a página (%v)", err)
	}
	return nil
}

func (c *CDP) readLoop(ws *wsConn) {
	for {
		_ = ws.c.SetReadDeadline(time.Time{})
		msg, err := ws.readMessage()
		if err != nil {
			c.drop(ws, err)
			return
		}
		var m struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(msg, &m) != nil {
			debugf("mensagem ilegível do DevTools ignorada: %.120s", cleanText(string(msg)))
			continue
		}
		if m.ID != 0 {
			c.mu.Lock()
			ch := c.pending[m.ID]
			delete(c.pending, m.ID)
			c.mu.Unlock()
			if ch != nil {
				r := cdpResponse{Result: m.Result}
				if m.Error != nil {
					r.Err = errors.New(m.Error.Message)
				}
				ch <- r
			}
			continue
		}
		switch m.Method {
		case "Runtime.bindingCalled":
			var p struct {
				Name    string `json:"name"`
				Payload string `json:"payload"`
				Ctx     int    `json:"executionContextId"`
			}
			// Only Stremio's own main frame may wake us up (not iframes,
			// not a foreign site the tab navigated to).
			if json.Unmarshal(m.Params, &p) == nil && p.Name == bindingName && c.trustedCtx(p.Ctx) {
				select {
				case c.Events <- p.Payload:
				default: // a refresh is already queued
				}
			}
		case "Runtime.executionContextCreated":
			var p struct {
				Context struct {
					ID      int    `json:"id"`
					Origin  string `json:"origin"`
					AuxData struct {
						IsDefault bool   `json:"isDefault"`
						FrameID   string `json:"frameId"`
					} `json:"auxData"`
				} `json:"context"`
			}
			if json.Unmarshal(m.Params, &p) == nil && p.Context.AuxData.IsDefault {
				c.mu.Lock()
				if p.Context.AuxData.FrameID == c.frameID {
					c.mainCtx, c.mainOrigin = p.Context.ID, p.Context.Origin
				}
				c.mu.Unlock()
			}
		case "Runtime.executionContextDestroyed":
			var p struct {
				ID int `json:"executionContextId"`
			}
			if json.Unmarshal(m.Params, &p) == nil {
				c.mu.Lock()
				if p.ID == c.mainCtx {
					c.mainCtx, c.mainOrigin = 0, ""
				}
				c.mu.Unlock()
			}
		case "Runtime.executionContextsCleared":
			c.mu.Lock()
			c.mainCtx, c.mainOrigin = 0, ""
			c.mu.Unlock()
			// The tab navigated (reload, Stremio update, or away from
			// Stremio): re-check right away instead of waiting for a poll.
			select {
			case c.Events <- "navigation":
			default:
			}
		case "Inspector.detached", "Target.targetDestroyed":
			c.drop(ws, errors.New("página do Stremio fechada"))
			return
		}
	}
}

// drop closes ws (if it is still the current one) and fails pending calls.
func (c *CDP) drop(ws *wsConn, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ws != ws {
		return
	}
	if !c.closing {
		debugf("conexão com o Stremio encerrada: %v", err) // the next refresh reports it if it persists
	}
	c.closing = false
	ws.Close()
	c.ws = nil
	for id, ch := range c.pending {
		ch <- cdpResponse{Err: err}
		delete(c.pending, id)
	}
}

func (c *CDP) Close() {
	c.mu.Lock()
	c.closing = true
	ws := c.ws
	c.mu.Unlock()
	if ws != nil {
		c.drop(ws, errors.New("fechado"))
	}
}

func (c *CDP) call(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	ws := c.ws
	if ws == nil {
		c.mu.Unlock()
		return nil, errors.New("CDP desconectado")
	}
	c.nextID++
	id := c.nextID
	ch := make(chan cdpResponse, 1)
	c.pending[id] = ch
	req, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	_ = ws.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err := ws.writeFrame(0x1, req)
	c.mu.Unlock()
	if err != nil {
		c.drop(ws, err)
		return nil, err
	}
	select {
	case r := <-ch:
		return r.Result, r.Err
	case <-time.After(8 * time.Second):
		c.drop(ws, errors.New("timeout do CDP"))
		return nil, errors.New("timeout do CDP")
	}
}

func (c *CDP) trustedCtx(id int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return id != 0 && id == c.mainCtx && trustedPage(c.mainOrigin+"/", c.trusted)
}

// ErrUntrustedPage: the tab currently shows something that is not
// Stremio's UI. Nothing is evaluated there.
type ErrUntrustedPage struct{ Origin string }

func (e ErrUntrustedPage) Error() string {
	return "a aba do Stremio está numa página não confiável (" + cleanText(e.Origin) + ")"
}

// mainContext waits briefly for the browser to report the main frame's
// context (right after connecting or a navigation) and checks its origin.
func (c *CDP) mainContext() (int, error) {
	deadline := time.Now().Add(3 * time.Second)
	for {
		c.mu.Lock()
		ctx, origin, alive := c.mainCtx, c.mainOrigin, c.ws != nil
		c.mu.Unlock()
		if !alive {
			return 0, errors.New("CDP desconectado")
		}
		if ctx != 0 {
			if !trustedPage(origin+"/", c.trusted) {
				return 0, ErrUntrustedPage{origin}
			}
			return ctx, nil
		}
		if time.Now().After(deadline) {
			return 0, errors.New("contexto da página indisponível (carregando?)")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Evaluate runs a JS expression (awaiting promises) in the main frame of
// Stremio's page — only after the browser confirmed that frame's origin is
// trusted — and decodes its JSON-serializable result into out.
func (c *CDP) Evaluate(expr string, out any) error {
	if err := c.connect(); err != nil {
		return err
	}
	ctx, err := c.mainContext()
	if err != nil {
		return err
	}
	raw, err := c.call("Runtime.evaluate", map[string]any{
		"expression":    expr,
		"contextId":     ctx,
		"awaitPromise":  true,
		"returnByValue": true,
		"silent":        true,
	})
	if err != nil {
		return err
	}
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return err
	}
	if ex := res.ExceptionDetails; ex != nil {
		msg := ex.Text
		if ex.Exception != nil && ex.Exception.Description != "" {
			msg = ex.Exception.Description
		}
		return errors.New("exceção JS: " + cleanText(msg))
	}
	if len(res.Result.Value) == 0 || string(res.Result.Value) == "null" {
		return errors.New("resultado vazio")
	}
	return json.Unmarshal(res.Result.Value, out)
}

// Version returns the browser string of the DevTools endpoint (diagnostics).
func (c *CDP) Version() (string, error) {
	resp, err := c.http.Get(fmt.Sprintf("http://127.0.0.1:%d/json/version", c.port))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var v struct {
		Browser string `json:"Browser"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&v)
	return cleanText(v.Browser), err
}
