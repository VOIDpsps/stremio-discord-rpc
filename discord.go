package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"time"
)

// Discord IPC opcodes.
const (
	opHandshake = 0
	opFrame     = 1
	opClose     = 2
	opPing      = 3
	opPong      = 4
)

// pipeConn is the platform transport (named pipe on Windows, unix socket
// elsewhere). readExact must never block past the deadline.
type pipeConn interface {
	Write(p []byte) (int, error)
	readExact(n int, deadline time.Time) ([]byte, error)
	Close() error
	serverProcess() string // owner of the pipe ("" when unknown)
	alive() bool           // false once Discord closed its end (restart, quit)
}

// Discord documents SET_ACTIVITY as limited to 5 updates per 20 s.
const (
	rateWindow = 20 * time.Second
	rateMax    = 5
)

// errRateLimited: the update was held back; RetryIn says when to try again
// (the latest activity is sent then — nothing is lost).
var errRateLimited = errors.New("limite de atualizações do Discord — reenviando em instantes")

// Executables known to serve Discord's RPC pipe (strict_discord_pipe).
var knownDiscordProcs = map[string]bool{
	"discord.exe": true, "discordptb.exe": true, "discordcanary.exe": true,
	"discorddevelopment.exe": true, "vesktop.exe": true, "legcord.exe": true,
}

// Activity mirrors Discord's activity object (only the fields we use).
type Activity struct {
	Name              string      `json:"name,omitempty"`
	Type              int         `json:"type"`
	StatusDisplayType *int        `json:"status_display_type,omitempty"`
	Details           string      `json:"details,omitempty"`
	DetailsURL        string      `json:"details_url,omitempty"`
	State             string      `json:"state,omitempty"`
	StateURL          string      `json:"state_url,omitempty"`
	Party             *Party      `json:"party,omitempty"`
	Timestamps        *Timestamps `json:"timestamps,omitempty"`
	Assets            *Assets     `json:"assets,omitempty"`
	Buttons           []Button    `json:"buttons,omitempty"`
	Instance          bool        `json:"instance"`
}

type Timestamps struct {
	Start int64 `json:"start,omitempty"`
	End   int64 `json:"end,omitempty"`
}

type Assets struct {
	LargeImage string `json:"large_image,omitempty"`
	LargeText  string `json:"large_text,omitempty"`
	LargeURL   string `json:"large_url,omitempty"`
	SmallImage string `json:"small_image,omitempty"`
	SmallText  string `json:"small_text,omitempty"`
}

type Party struct {
	ID   string `json:"id"`
	Size [2]int `json:"size"`
}

type Button struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Discord is a minimal, dependency-free Rich Presence client.
type Discord struct {
	clientID string
	strict   bool
	Server   string // process serving the pipe
	conn     pipeConn
	nonce    atomic.Uint64
	last     string // JSON of the last activity sent ("" = cleared)
	cleared  bool
	// Set on the first rejection while a custom name was present (assumed
	// cause, the name being the least supported field).
	noName bool
	// Set when a rejection persisted after dropping the name: party and the
	// *_url fields are stripped for the rest of the session.
	compat bool
	sends  []time.Time // send times inside the current rate window
	User   string

	LastActivity *Activity // last activity Discord accepted (nil = cleared)
	LastError    string
}

func NewDiscord(clientID string, strict bool) *Discord {
	return &Discord{clientID: clientID, strict: strict}
}

func (d *Discord) Connected() bool { return d.conn != nil }

func (d *Discord) connect() error {
	if d.conn != nil {
		return nil
	}
	var lastErr error
	keep := func(err error) { // the first real error beats "pipe not found" from later slots
		if lastErr == nil || isNotFound(lastErr) {
			lastErr = err
		}
	}
	for i := 0; i < 10; i++ {
		c, err := dialDiscord(i)
		if err != nil {
			keep(err)
			continue
		}
		server := c.serverProcess()
		if d.strict && !knownDiscordProcs[server] {
			c.Close()
			keep(fmt.Errorf("pipe discord-ipc-%d pertence a %q, que não é o Discord — ignorado (strict_discord_pipe)", i, server))
			continue
		}
		hs, _ := json.Marshal(map[string]any{"v": 1, "client_id": d.clientID})
		if err := writeFrame(c, opHandshake, hs); err != nil {
			c.Close()
			keep(err)
			continue
		}
		op, body, err := readFrame(c, 5*time.Second)
		if err != nil {
			c.Close()
			keep(fmt.Errorf("handshake sem resposta: %w", err))
			continue
		}
		if op == opClose {
			c.Close()
			return fmt.Errorf("discord recusou o handshake: %s", cleanText(string(body)))
		}
		var ready struct {
			Evt  string `json:"evt"`
			Data struct {
				User struct {
					Username string `json:"username"`
				} `json:"user"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &ready) != nil || ready.Evt != "READY" {
			c.Close()
			keep(fmt.Errorf("resposta inesperada ao handshake: %.120s", cleanText(string(body))))
			continue
		}
		d.User = cleanText(ready.Data.User.Username)
		d.Server = server
		logf("Discord conectado (ipc-%d, usuário %q, processo %s)", i, d.User, firstNonEmpty(server, "?"))
		d.conn = c
		d.last = ""
		d.cleared = false
		return nil
	}
	if lastErr == nil {
		lastErr = errors.New("discord não encontrado")
	}
	return lastErr
}

// Set sends the activity if it differs from the last one sent. It also
// notices a dead pipe even when nothing changed (Discord restarted while
// the same video plays) and then reconnects and re-sends.
func (d *Discord) Set(a *Activity) error {
	a = d.strip(a)
	key := ""
	if a != nil {
		b, _ := json.Marshal(a)
		key = string(b)
	}
	if d.conn != nil && !d.conn.alive() {
		d.drop("o Discord fechou a conexão (reiniciado ou fechado?)")
	}
	if d.conn != nil && key == d.last && (a != nil || d.cleared) {
		return nil
	}
	if a == nil && d.conn == nil {
		return nil // nothing to clear
	}
	if d.RetryIn() > 0 {
		return errRateLimited
	}
	if err := d.connect(); err != nil {
		return err
	}
	nonce := strconv.FormatUint(d.nonce.Add(1), 10)
	args := map[string]any{"pid": os.Getpid()}
	if a != nil {
		args["activity"] = a
	}
	payload, _ := json.Marshal(map[string]any{"cmd": "SET_ACTIVITY", "args": args, "nonce": nonce})
	d.sends = append(d.sends, time.Now())
	rejected, err := d.roundTrip(payload, nonce)
	if err != nil {
		d.drop(err.Error())
		return err
	}
	if rejected != "" {
		// A custom activity name is the newest (least supported) field:
		// drop it for this session and try again once.
		if a != nil && a.Name != "" && !d.noName {
			logf("Discord recusou o nome personalizado (%s); usando o nome do app", rejected)
			d.noName = true
			return d.Set(a)
		}
		if a != nil && !d.compat && (a.Party != nil || a.StateURL != "" || a.DetailsURL != "" || a.Assets != nil && a.Assets.LargeURL != "") {
			logf("Discord recusou campos novos (%s); usando modo compatível", rejected)
			d.compat = true
			return d.Set(a)
		}
		if d.LastError != rejected {
			logf("Discord rejeitou a atividade: %s", rejected)
		}
		d.LastError = rejected
		d.last = key // don't resend the same rejected payload every poll
		return fmt.Errorf("Discord rejeitou a atividade: %s", rejected)
	}
	d.last = key
	d.cleared = a == nil
	d.LastActivity = a
	d.LastError = ""
	return nil
}

// RetryIn is how long until another update fits in Discord's rate limit
// (0 = now). The caller retries then instead of blocking.
func (d *Discord) RetryIn() time.Duration {
	now := time.Now()
	kept := d.sends[:0]
	for _, t := range d.sends {
		if now.Sub(t) < rateWindow {
			kept = append(kept, t)
		}
	}
	d.sends = kept
	if len(d.sends) < rateMax {
		return 0
	}
	return rateWindow - now.Sub(d.sends[0]) + 50*time.Millisecond
}

// drop closes a broken connection and logs why (once per disconnect).
func (d *Discord) drop(reason string) {
	if d.conn == nil {
		return
	}
	logf("Discord desconectado: %s — reconectando na próxima atualização", reason)
	d.LastError = reason
	d.conn.Close()
	d.conn = nil
	d.last = ""
	d.LastActivity = nil
}

// strip removes fields this Discord build refused earlier in the session.
func (d *Discord) strip(a *Activity) *Activity {
	if a == nil || !d.noName && !d.compat {
		return a
	}
	cp := *a
	if d.noName {
		cp.Name = ""
	}
	if d.compat {
		cp.Party, cp.StateURL, cp.DetailsURL = nil, "", ""
		if cp.Assets != nil {
			as := *cp.Assets
			as.LargeURL = ""
			cp.Assets = &as
		}
	}
	return &cp
}

// roundTrip writes a command and reads frames until the reply carrying
// its nonce arrives (other frames, e.g. DISPATCH events, are skipped).
// rejected holds Discord's message when the command was refused (the
// connection is still fine).
func (d *Discord) roundTrip(payload []byte, nonce string) (rejected string, err error) {
	if err := writeFrame(d.conn, opFrame, payload); err != nil {
		return "", fmt.Errorf("falha ao escrever no pipe: %w", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return "", errors.New("o Discord não respondeu em 5 s")
		}
		op, body, err := readFrame(d.conn, left)
		if err != nil {
			return "", fmt.Errorf("falha ao ler a resposta: %w", err)
		}
		switch op {
		case opPing:
			if err := writeFrame(d.conn, opPong, body); err != nil {
				return "", err
			}
			continue
		case opClose:
			return "", fmt.Errorf("discord fechou a conexão: %s", cleanText(string(body)))
		}
		var resp struct {
			Evt   string `json:"evt"`
			Nonce string `json:"nonce"`
			Data  struct {
				Message string `json:"message"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &resp) != nil {
			debugf("frame ilegível do Discord ignorado: %.120s", cleanText(string(body)))
			continue
		}
		if resp.Nonce != nonce {
			continue // an event or a late reply to something else
		}
		if resp.Evt == "ERROR" {
			debugf("payload recusado: %s", payload)
			return firstNonEmpty(cleanText(resp.Data.Message), "erro desconhecido"), nil
		}
		return "", nil
	}
}

// Clear removes the presence but keeps the connection.
func (d *Discord) Clear() error {
	if d.conn == nil {
		return nil
	}
	return d.Set(nil)
}

// Close ends the connection on purpose (Stremio closed, app exiting).
func (d *Discord) Close() {
	if d.conn != nil {
		_ = writeFrame(d.conn, opClose, []byte("{}"))
		d.conn.Close()
		d.conn = nil
		d.last = ""
		d.LastActivity = nil
	}
}

// isNotFound: no Discord on that pipe slot (the normal case for most slots).
func isNotFound(err error) bool { return errors.Is(err, os.ErrNotExist) }

func writeFrame(c pipeConn, op uint32, body []byte) error {
	buf := make([]byte, 8+len(body))
	binary.LittleEndian.PutUint32(buf[0:], op)
	binary.LittleEndian.PutUint32(buf[4:], uint32(len(body)))
	copy(buf[8:], body)
	_, err := c.Write(buf)
	return err
}

func readFrame(c pipeConn, timeout time.Duration) (uint32, []byte, error) {
	deadline := time.Now().Add(timeout)
	hdr, err := c.readExact(8, deadline)
	if err != nil {
		return 0, nil, err
	}
	op := binary.LittleEndian.Uint32(hdr[0:])
	n := binary.LittleEndian.Uint32(hdr[4:])
	if n > 1<<20 {
		return 0, nil, fmt.Errorf("frame inválido (%d bytes)", n)
	}
	body, err := c.readExact(int(n), deadline)
	return op, body, err
}
