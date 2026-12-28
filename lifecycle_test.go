//go:build !windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func waitLog(t *testing.T, buf *syncBuf, want string, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for strings.Count(buf.String(), want) < n {
		if time.Now().After(deadline) {
			t.Fatalf("esperava %dx %q no log:\n%s", n, want, buf.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func lifecycleHarness(t *testing.T, mode string) (buf *syncBuf, open func(), closeS func(), stop func(), done chan struct{}) {
	buf = &syncBuf{}
	logger.SetOutput(buf)
	var running atomic.Uint32
	var exitCh chan struct{}
	var mu sync.Mutex
	stopCh := make(chan struct{})

	oldFind, oldExit, oldStop, oldEvery := findStremio, processExited, stopSignalFn, stremioPollEvery
	t.Cleanup(func() {
		findStremio, processExited, stopSignalFn, stremioPollEvery = oldFind, oldExit, oldStop, oldEvery
	})
	findStremio = func() uint32 { return running.Load() }
	processExited = func(pid uint32) <-chan struct{} {
		mu.Lock()
		defer mu.Unlock()
		exitCh = make(chan struct{})
		return exitCh
	}
	stopSignalFn = func() <-chan struct{} { return stopCh }
	stremioPollEvery = 30 * time.Millisecond

	dir := t.TempDir()
	cfg := defaultConfig()
	cfg.RunMode = mode
	cfg.TrayIcon = false
	cfg.CDPPort = freePort(t) // nothing listens: the session just waits
	path := filepath.Join(dir, "config.json")
	saveConfig(path, cfg)
	harnessCfgPath = path

	done = make(chan struct{})
	go func() { runIn(&cfg, path); closeChan(done) }()
	open = func() { running.Store(4242) }
	closeS = func() {
		running.Store(0)
		mu.Lock()
		ch := exitCh
		mu.Unlock()
		if ch != nil {
			select {
			case <-ch:
			default:
				closeChan(ch)
			}
		}
	}
	stop = func() { closeChan(stopCh) }
	_ = os.Getpid
	return
}

var harnessCfgPath string // config.json of the latest harness

func closeChan(c chan struct{}) { close(c) }

// A config edit during the run (e.g. run_mode switched to "auto") must not
// turn a shortcut-started process into a background one.
func TestLifecycleModeFixedForProcess(t *testing.T) {
	buf, open, closeS, _, done := lifecycleHarness(t, "launch")
	c := defaultConfig()
	c.RunMode = "auto"
	c.TrayIcon = false
	if err := saveConfig(harnessCfgPath, c); err != nil {
		t.Fatal(err)
	}
	open()
	waitLog(t, buf, "ativando", 1)
	closeS()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("trocou de modo no meio da execução e ficou em segundo plano")
	}
}

func TestLifecycleAuto(t *testing.T) {
	buf, open, closeS, stop, done := lifecycleHarness(t, "auto")

	time.Sleep(200 * time.Millisecond)
	if strings.Contains(buf.String(), "ativando") {
		t.Fatal("ativou sem o Stremio aberto")
	}
	open()
	waitLog(t, buf, "Stremio aberto (pid 4242) — ativando", 1)
	closeS()
	waitLog(t, buf, "em espera", 1)
	// Opens again: a second session in the same process.
	open()
	waitLog(t, buf, "ativando", 2)
	closeS()
	waitLog(t, buf, "em espera", 2)
	stop()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("não encerrou com --stop")
	}
}

func TestLifecycleLaunchExitsWithStremio(t *testing.T) {
	buf, open, closeS, _, done := lifecycleHarness(t, "launch")
	open()
	waitLog(t, buf, "ativando", 1)
	closeS()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("modo atalho não encerrou quando o Stremio fechou")
	}
	if !strings.Contains(buf.String(), "encerrando (modo atalho)") {
		t.Fatalf("log: %s", buf.String())
	}
}
