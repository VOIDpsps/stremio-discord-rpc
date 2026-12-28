//go:build !windows

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeShell keeps .lnk metadata in memory; the files hold their "contents"
// so backups and restores can be checked byte for byte.
type fakeShell struct {
	t      *testing.T
	info   map[string]lnkInfo
	denied map[string]bool // shortcuts that cannot be saved (no permission)
	calls  int             // shortcuts the fake was asked to change
}

const (
	fakeStremio = `C:\Users\u\AppData\Local\Programs\Stremio\stremio-shell-ng.exe`
	fakeSelf    = `D:\StremioRPC\StremioRPC.exe`
)

func newFakeShell(t *testing.T) (*fakeShell, string) {
	t.Helper()
	logger.SetOutput(io.Discard)
	dir := t.TempDir()
	fs := &fakeShell{t: t, info: map[string]lnkInfo{}, denied: map[string]bool{}}
	oldList, oldRet, oldStore, oldExe := listShortcutsFn, retargetShortcutsFn, shortcutStoreDir, stremioExeFn
	t.Cleanup(func() {
		listShortcutsFn, retargetShortcutsFn, shortcutStoreDir, stremioExeFn = oldList, oldRet, oldStore, oldExe
	})
	store := filepath.Join(dir, "store")
	shortcutStoreDir = func() string { return store }
	stremioExeFn = func() (string, error) { return fakeStremio, nil }
	listShortcutsFn = func(paths []string) ([]lnkInfo, error) {
		var out []lnkInfo
		if paths == nil {
			for p := range fs.info {
				paths = append(paths, p)
			}
		}
		for _, p := range paths {
			if _, err := os.Stat(p); err == nil {
				out = append(out, fs.info[p])
			}
		}
		return out, nil
	}
	retargetShortcutsFn = func(paths []string, target, args string) ([]string, error) {
		var ok []string
		for _, p := range paths {
			fs.calls++
			if fs.denied[p] {
				continue
			}
			fs.info[p] = lnkInfo{Path: p, Target: target, Args: args}
			content := "ours"
			if args == "" {
				content = "reverted"
			}
			os.WriteFile(p, []byte(content), 0o644)
			ok = append(ok, p)
		}
		return ok, nil
	}
	return fs, dir
}

func (fs *fakeShell) add(path, target, args, content string) {
	fs.info[path] = lnkInfo{Path: path, Target: target, Args: args}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		fs.t.Fatal(err)
	}
}

func readStr(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReplaceAndRestoreStremioShortcuts(t *testing.T) {
	fs, dir := newFakeShell(t)
	desk := filepath.Join(dir, "Stremio.lnk")
	start := filepath.Join(dir, "Start Stremio.lnk")
	pinned := filepath.Join(dir, "pinned Stremio.lnk")
	withArgs := filepath.Join(dir, "Stremio safe mode.lnk")
	other := filepath.Join(dir, "Notepad.lnk")
	public := filepath.Join(dir, "Public Stremio.lnk")
	fs.add(desk, fakeStremio, "", "orig-desk")
	fs.add(start, fakeStremio, "", "orig-start")
	fs.add(pinned, `c:\users\u\appdata\local\programs\stremio\STREMIO-SHELL-NG.EXE`, "", "orig-pin")
	fs.add(withArgs, fakeStremio, "--safe", "orig-args")
	fs.add(other, `C:\Windows\notepad.exe`, "", "orig-other")
	fs.add(public, fakeStremio, "", "orig-public")
	fs.denied[public] = true

	n, err := replaceStremioShortcuts(fakeSelf, false)
	if err != nil || n != 3 {
		t.Fatalf("replaced %d, err %v", n, err)
	}
	for _, p := range []string{desk, start, pinned} {
		if readStr(t, p) != "ours" {
			t.Fatalf("%s not replaced", p)
		}
	}
	for p, want := range map[string]string{withArgs: "orig-args", other: "orig-other", public: "orig-public"} {
		if readStr(t, p) != want {
			t.Fatalf("%s must stay untouched", p)
		}
	}
	if got := len(loadManifest()); got != 3 || !shortcutsReplaced() {
		t.Fatalf("manifest has %d entries", got)
	}

	// Running again (e.g. every --launch) changes nothing and keeps the
	// original backups.
	if n, err := replaceStremioShortcuts(fakeSelf, false); err != nil || n != 3 {
		t.Fatalf("second run: %d %v", n, err)
	}

	// A Stremio update recreates the Start menu shortcut: it is taken again
	// and its newest original is what gets restored.
	fs.add(start, fakeStremio, "", "orig-start-v2")
	if n, _ := replaceStremioShortcuts(fakeSelf, false); n != 3 || readStr(t, start) != "ours" {
		t.Fatalf("recreated shortcut not re-taken: %d", n)
	}
	if len(loadManifest()) != 3 {
		t.Fatalf("manifest grew: %+v", loadManifest())
	}

	// The user deleted the pinned one meanwhile: uninstall must not bring it back.
	os.Remove(pinned)
	n, err = restoreStremioShortcuts(fakeSelf)
	if err != nil || n != 2 {
		t.Fatalf("restored %d, err %v", n, err)
	}
	if readStr(t, desk) != "orig-desk" || readStr(t, start) != "orig-start-v2" {
		t.Fatalf("originals not restored: %q %q", readStr(t, desk), readStr(t, start))
	}
	if _, err := os.Stat(pinned); !os.IsNotExist(err) {
		t.Fatal("deleted shortcut was recreated")
	}
	if shortcutsReplaced() {
		t.Fatal("manifest left behind")
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "store")); len(entries) != 0 {
		t.Fatalf("backups left behind: %v", entries)
	}
}

// The user moved the StremioRPC folder after installing: uninstall from the
// new place must still restore the originals.
func TestRestoreAfterMovingStremioRPC(t *testing.T) {
	fs, dir := newFakeShell(t)
	desk := filepath.Join(dir, "Stremio.lnk")
	fs.add(desk, fakeStremio, "", "orig-desk")
	if n, err := replaceStremioShortcuts(fakeSelf, false); n != 1 || err != nil {
		t.Fatalf("replace: %d %v", n, err)
	}
	moved := `E:\Tools\StremioRPC\StremioRPC.exe`
	// Re-install from the new place: the old-path shortcut is pointed at
	// the new one, keeping the original copy.
	if n, _ := replaceStremioShortcuts(moved, false); n != 1 || fs.info[desk].Target != moved {
		t.Fatalf("old-path shortcut not moved: %d %+v", n, fs.info[desk])
	}
	if n, err := restoreStremioShortcuts(moved); n != 1 || err != nil || readStr(t, desk) != "orig-desk" {
		t.Fatalf("restore after move: %d %v %q", n, err, readStr(t, desk))
	}
}

// A shortcut pinned after install (a new .lnk to StremioRPC --launch, with
// no copy) is pointed back at Stremio by uninstall.
func TestRestorePinnedAfterInstall(t *testing.T) {
	fs, dir := newFakeShell(t)
	desk := filepath.Join(dir, "Stremio.lnk")
	pin := filepath.Join(dir, "pinned later.lnk")
	fs.add(desk, fakeStremio, "", "orig-desk")
	replaceStremioShortcuts(fakeSelf, false)
	fs.add(pin, fakeSelf, "--launch", "pinned")
	n, err := restoreStremioShortcuts(fakeSelf)
	if n != 2 || err != nil {
		t.Fatalf("restored %d %v", n, err)
	}
	if readStr(t, pin) != "reverted" || fs.info[pin].Target != fakeStremio || fs.info[pin].Args != "" {
		t.Fatalf("pin not pointed back at Stremio: %+v", fs.info[pin])
	}
}

// A shortcut that cannot be changed is retried by install.bat but not on
// every --launch.
func TestUnchangeableShortcutNotRetriedOnLaunch(t *testing.T) {
	fs, dir := newFakeShell(t)
	desk := filepath.Join(dir, "Stremio.lnk")
	public := filepath.Join(dir, "Public Stremio.lnk")
	fs.add(desk, fakeStremio, "", "orig-desk")
	fs.add(public, fakeStremio, "", "orig-public")
	fs.denied[public] = true
	replaceStremioShortcuts(fakeSelf, false)
	before := fs.calls
	if n, _ := replaceStremioShortcuts(fakeSelf, true); n != 1 || fs.calls != before {
		t.Fatalf("quiet run retried: n=%d calls %d -> %d", n, before, fs.calls)
	}
	if replaceStremioShortcuts(fakeSelf, false); fs.calls != before+1 {
		t.Fatalf("install must retry: calls %d -> %d", before, fs.calls)
	}
	// Once permission exists, the next install takes it and clears the skip.
	delete(fs.denied, public)
	if n, _ := replaceStremioShortcuts(fakeSelf, false); n != 2 || loadSkipped()[strings.ToLower(public)] {
		t.Fatalf("retry after permission: %d", n)
	}
}

func TestReplaceWithoutStremio(t *testing.T) {
	fs, dir := newFakeShell(t)
	fs.add(filepath.Join(dir, "Stremio.lnk"), `E:\Apps\Stremio\stremio-shell-ng.exe`, "", "x")
	// A shortcut to another Stremio copy is not taken: --launch would start
	// the copy it finds instead.
	if n, err := replaceStremioShortcuts(fakeSelf, false); n != 0 || err != nil {
		t.Fatalf("got %d %v", n, err)
	}
	stremioExeFn = func() (string, error) { return "", errUnsupported }
	if n, err := replaceStremioShortcuts(fakeSelf, false); n != 0 || err == nil {
		t.Fatalf("missing Stremio must report an error: %d %v", n, err)
	}
	// Restoring with nothing replaced is a no-op.
	if n, err := restoreStremioShortcuts(fakeSelf); n != 0 || err != nil {
		t.Fatalf("restore: %d %v", n, err)
	}
}

func TestDefaultRunModeIsLaunch(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if c, _ := loadConfig(p); c.RunMode != "launch" {
		t.Fatalf("new config: %q", c.RunMode)
	}
	os.WriteFile(p, []byte(`{"run_mode":"auto"}`), 0o644)
	if c, _ := loadConfig(p); c.RunMode != "auto" {
		t.Fatalf("existing choice replaced: %q", c.RunMode)
	}
}
