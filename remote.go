package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Presence for other devices (phone, TV): every Stremio app syncs the
// library of the account, including the playback position. How the official
// core (stremio-core, models/player.rs) pushes an item:
//
//   - while playing, every 3 minutes, right after setting last_watched to
//     "now" — so the item's _mtime and last_watched are practically equal;
//   - when the video stops — paused, left, or waiting for data — with
//     last_watched still holding the time of the last clock update (≈1-3 s
//     older). Resuming pushes nothing: the item did not change;
//   - when a title is opened, with last_watched from the previous time.
//
// So a push with _mtime ≈ last_watched proves the video is playing, and any
// other push of that item says that it stopped, not why nor for how long.
// Right after the start it is most likely loading: the card stays until the
// next 3-minute push is due and goes away only if that one does not come.
// Later on it is taken as a pause or an exit and the card is hidden until
// the next proof.
const (
	remoteFreshLag = 100 * time.Millisecond
	remoteSyncGap  = 180 * time.Second // PUSH_TO_LIBRARY_EVERY in stremio-core
	remoteExpiry   = remoteSyncGap + 40*time.Second

	remoteStartup   = 90 * time.Second // stops this early are treated as loading
	remoteTickSlack = 25 * time.Second

	remotePollActive = 10 * time.Second // something is playing
	remotePollRecent = 15 * time.Second // the library changed recently
	remotePollIdle   = 30 * time.Second
	remotePollError  = time.Minute
	remoteRecent     = 10 * time.Minute
	remoteMaxItems   = 5 // changed items looked at per poll
)

// API root of the official apps (overridden in tests).
var remoteAPI = "https://api.strem.io/api/"

var errSessionExpired = errors.New("sessão do Stremio expirada")

type libraryItem struct {
	ID     string    `json:"_id"`
	Name   string    `json:"name"`
	Type   string    `json:"type"`
	Poster string    `json:"poster"`
	MTime  time.Time `json:"_mtime"`
	State  struct {
		LastWatched looseTime `json:"lastWatched"`
		TimeOffset  float64   `json:"timeOffset"` // ms
		Duration    float64   `json:"duration"`   // ms
		VideoID     string    `json:"video_id"`
	} `json:"state"`
}

// looseTime accepts null, "" and malformed dates (as zero).
type looseTime struct{ time.Time }

func (t *looseTime) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		t.Time, _ = time.Parse(time.RFC3339Nano, s)
	}
	return nil
}

// playingNow reports whether this push was made by a running video.
func (it *libraryItem) playingNow() bool {
	lw := it.State.LastWatched.Time
	if lw.IsZero() || it.State.VideoID == "" || it.State.TimeOffset <= 0 {
		return false
	}
	lag := it.MTime.Sub(lw)
	return lag >= -remoteFreshLag && lag <= remoteFreshLag
}

// Remote follows the account's library in the background.
type Remote struct {
	http   *http.Client
	base   string // API root (overridden in tests)
	notify chan<- struct{}

	mu       sync.Mutex
	key      string
	badKey   string            // refused by the API: not used again
	seen     map[string]string // item id → last known mtime; nil = no baseline yet
	lastPoll time.Time
	changed  time.Time // last time the library changed

	playing *libraryItem
	since   time.Time // when this item was first seen playing
	posAt   time.Time // playback position == TimeOffset at this moment
	tickAt  time.Time // last proof that it was playing
	expires time.Time
	loading bool // stopped right after the start; kept until expires

	localBusy bool   // the player of this PC is open: it has priority
	localID   string // title last played on this PC

	wake   chan struct{}
	cancel context.CancelFunc
}

func NewRemote(key string, notify chan<- struct{}) *Remote {
	return &Remote{
		http: &http.Client{
			Timeout: 10 * time.Second,
			// The session key travels in the body: never follow a redirect.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		base:   remoteAPI,
		key:    key,
		notify: notify,
		wake:   make(chan struct{}, 1),
	}
}

func (r *Remote) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go func() {
		lastErr := ""
		for {
			wait := remotePollIdle
			if r.ready() {
				err := r.poll(ctx, time.Now())
				if ctx.Err() != nil {
					return
				}
				wait = r.interval(time.Now(), err)
				msg := ""
				if err != nil {
					msg = err.Error()
				}
				if msg != lastErr && msg != "" {
					logf("outros aparelhos: %s", redact(msg)) // deduplicated
				}
				lastErr = msg
			}
			select {
			case <-ctx.Done():
				return
			case <-r.wake:
			case <-time.After(wait):
			}
		}
	}()
}

func (r *Remote) Stop() {
	if r != nil && r.cancel != nil {
		r.cancel()
	}
}

func (r *Remote) ready() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.key != "" && !r.localBusy
}

func (r *Remote) interval(now time.Time, err error) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case err != nil:
		return remotePollError
	case r.playing != nil && now.Before(r.expires):
		return remotePollActive
	case now.Sub(r.changed) < remoteRecent:
		return remotePollRecent
	}
	return remotePollIdle
}

// HasSession reports whether there is a usable session key.
func (r *Remote) HasSession() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.key != ""
}

// SetKey switches to another session ("" = signed out). It reports whether
// the key changed and should be stored.
func (r *Remote) SetKey(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if key == r.key || key != "" && key == r.badKey {
		return false
	}
	r.key, r.seen, r.playing = key, nil, nil
	r.wakeUp()
	return true
}

// SetLocal tells whether the player of this PC is open (and with what).
// Polling stops meanwhile and starts over from a new baseline afterwards,
// so what this PC played is never reported as another device.
func (r *Remote) SetLocal(busy bool, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if busy {
		r.localID = id
	}
	if busy == r.localBusy {
		return
	}
	r.localBusy, r.seen, r.playing = busy, nil, nil
	if !busy {
		r.wakeUp()
	}
}

func (r *Remote) wakeUp() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Current returns what another device is playing, or nil.
func (r *Remote) Current(now time.Time) (*PlayerState, time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it := r.playing
	if it == nil || r.localBusy || now.After(r.expires) {
		return nil, time.Time{}
	}
	pos := it.State.TimeOffset + float64(now.Sub(r.posAt).Milliseconds())
	if d := it.State.Duration; d > 0 && pos >= d {
		return nil, time.Time{} // finished
	}
	playing := false
	return &PlayerState{
		Route: "player", Core: true, Paused: &playing,
		Type: it.Type, ID: it.ID, VideoID: it.State.VideoID,
		Name: it.Name, Poster: it.Poster,
		Time: pos, Duration: it.State.Duration,
	}, r.since
}

func (r *Remote) poll(ctx context.Context, now time.Time) error {
	r.mu.Lock()
	key := r.key
	r.mu.Unlock()

	var meta [][]json.RawMessage // [id, mtime]
	if err := r.call(ctx, "datastoreMeta", key, nil, &meta); err != nil {
		return r.failed(key, err)
	}
	mtimes := make(map[string]string, len(meta))
	order := make([]string, 0, len(meta))
	for _, m := range meta {
		var id string
		if len(m) == 2 && json.Unmarshal(m[0], &id) == nil && id != "" {
			mtimes[id] = string(m[1])
			order = append(order, id)
		}
	}
	// Newest first (numbers of the same length or ISO dates: both sort).
	sort.Slice(order, func(i, j int) bool {
		a, b := mtimes[order[i]], mtimes[order[j]]
		if len(a) != len(b) {
			return len(a) > len(b)
		}
		return a > b
	})

	r.mu.Lock()
	first := r.seen == nil
	var ids []string
	for _, id := range order {
		if first && len(ids) == 1 || len(ids) == remoteMaxItems {
			break // baseline: only the newest may be playing right now
		}
		if first || r.seen[id] != mtimes[id] {
			ids = append(ids, id)
		}
	}
	r.mu.Unlock()

	var items []libraryItem
	if len(ids) > 0 {
		if err := r.call(ctx, "datastoreGet", key, map[string]any{"ids": ids, "all": false}, &items); err != nil {
			return r.failed(key, err)
		}
	}
	if r.apply(key, mtimes, items, first, now) && r.notify != nil {
		select {
		case r.notify <- struct{}{}:
		default:
		}
	}
	return nil
}

// apply updates the state with the items that changed; true if what
// Current returns may have changed.
func (r *Remote) apply(key string, mtimes map[string]string, items []libraryItem, first bool, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if key != r.key || r.localBusy || first != (r.seen == nil) {
		return false // signed out or playback began here meanwhile
	}
	gap := now.Sub(r.lastPoll)
	r.seen, r.lastPoll = mtimes, now
	if len(items) == 0 {
		return false
	}
	if !first {
		r.changed = now
	}
	sort.Slice(items, func(i, j int) bool { return items[i].MTime.Before(items[j].MTime) })
	changed := false
	for i := range items {
		it := &items[i]
		if !it.playingNow() {
			switch {
			case r.playing == nil:
			case r.playing.ID != it.ID:
				if r.loading { // moved on to something else: it was not loading
					r.playing, changed = nil, true
				}
			case r.playing.State.VideoID == it.State.VideoID && it.State.TimeOffset > 1 && now.Sub(r.since) < remoteStartup:
				r.playing, r.posAt, changed = it, now, true
				r.loading, r.expires = true, r.tickAt.Add(remoteSyncGap+remoteTickSlack)
				logf("outro aparelho: reprodução parou logo no início (carregando?) — aguardando a próxima sincronização")
			default:
				r.playing, changed = nil, true
				logf("outro aparelho: reprodução pausada ou encerrada")
			}
			continue
		}
		// How long ago the push was made. The other device's clock may be
		// off, so it is only believed when it fits what was observed here.
		age := now.Sub(it.MTime)
		if first {
			if age < -5*time.Second || age > remoteSyncGap+10*time.Second || it.ID == r.localID {
				continue // old, or left over from this PC
			}
			age = max(age, 0)
		} else if age < 0 || age > gap+2*time.Second {
			age = min(gap, remotePollIdle) / 2
		}
		if r.playing == nil || r.playing.ID != it.ID || r.playing.State.VideoID != it.State.VideoID {
			r.since = now
			logf("outro aparelho: reprodução detectada")
		}
		r.tickAt, r.loading = now.Add(-age), false
		r.playing, r.posAt, r.expires, changed = it, r.tickAt, r.tickAt.Add(remoteExpiry), true
	}
	return changed
}

// failed drops a key the API refused, so it is not sent again.
func (r *Remote) failed(key string, err error) error {
	if !errors.Is(err, errSessionExpired) {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.key == key {
		r.badKey, r.key, r.seen, r.playing = key, "", nil, nil
		if err := deleteSession(); err != nil {
			logf("não foi possível apagar a sessão guardada: %v", err)
		}
	}
	return err
}

func (r *Remote) call(ctx context.Context, method, key string, extra map[string]any, out any) error {
	body := map[string]any{"authKey": key, "collection": "libraryItem"}
	for k, v := range extra {
		body[k] = v
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.base+method, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API do Stremio: HTTP %d", resp.StatusCode)
	}
	var res struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&res); err != nil {
		return fmt.Errorf("API do Stremio: resposta inválida: %w", err)
	}
	if res.Error != nil {
		if res.Error.Code == 1 { // "Session does not exist"
			return errSessionExpired
		}
		return fmt.Errorf("API do Stremio: %s", cleanText(res.Error.Message))
	}
	if err := json.Unmarshal(res.Result, out); err != nil {
		return fmt.Errorf("API do Stremio: resposta inesperada: %w", err)
	}
	return nil
}
