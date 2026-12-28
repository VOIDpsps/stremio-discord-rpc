package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Shortcut mode ("launch") takes over Stremio's own shortcuts — Desktop,
// Start menu and the taskbar pin — so that opening Stremio "as always" also
// starts StremioRPC. Every original .lnk is copied to a backup first and is
// put back by uninstall.

// lnkInfo is what the shell reports about a .lnk file.
type lnkInfo struct {
	Path   string `json:"path"`
	Target string `json:"target"`
	Args   string `json:"args"`
}

// shortcutBackup records one replaced shortcut and the copy of its original.
type shortcutBackup struct {
	Path   string `json:"path"`
	Backup string `json:"backup"`
}

// Overridable in tests. listShortcutsFn with nil paths scans the usual
// places (Desktop, Start menu, taskbar pins); otherwise it reads the given
// .lnk files. retargetShortcutsFn points the given shortcuts at
// "StremioRPC.exe --launch" (keeping their name and icon) and returns the
// ones it could save.
var (
	listShortcutsFn     = listShortcuts
	retargetShortcutsFn = retargetShortcuts
	shortcutStoreDir    = defaultShortcutStore
	stremioExeFn        = stremioExePath
)

func defaultShortcutStore() string {
	base, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, appName, "shortcuts")
}

func manifestPath() string { return filepath.Join(shortcutStoreDir(), "replaced.json") }

func loadManifest() []shortcutBackup {
	var m []shortcutBackup
	if data, err := os.ReadFile(manifestPath()); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

func saveManifest(m []shortcutBackup) error {
	if len(m) == 0 {
		err := os.Remove(manifestPath())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(manifestPath(), data, 0o600)
}

// shortcutsReplaced reports whether this user opted into replaced shortcuts.
func shortcutsReplaced() bool { return len(loadManifest()) > 0 }

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// replaceStremioShortcuts makes Stremio's own shortcuts open Stremio
// together with StremioRPC. Only shortcuts to the Stremio that --launch
// starts are taken (another copy would be swapped for this one), and ones
// with arguments are left alone (they would lose them). Returns how many
// shortcuts now go through StremioRPC.
func replaceStremioShortcuts(self string) (int, error) {
	stremio, err := stremioExeFn()
	if err != nil {
		return 0, err
	}
	found, err := listShortcutsFn(nil)
	if err != nil {
		return 0, err
	}
	manifest := loadManifest()
	backed := map[string]int{}
	for i, b := range manifest {
		backed[strings.ToLower(b.Path)] = i
	}

	ours := 0
	var cands []string
	for _, l := range found {
		switch {
		case samePath(l.Target, self) && strings.TrimSpace(l.Args) == "--launch":
			if _, ok := backed[strings.ToLower(l.Path)]; ok {
				ours++ // already replaced earlier
			}
		case samePath(l.Target, stremio) && strings.TrimSpace(l.Args) == "":
			cands = append(cands, l.Path)
		}
	}
	if len(cands) == 0 {
		return ours, nil
	}

	if err := os.MkdirAll(shortcutStoreDir(), 0o700); err != nil {
		return ours, err
	}
	pending := map[string]shortcutBackup{}
	for _, p := range cands {
		sum := sha256.Sum256([]byte(strings.ToLower(p)))
		b := shortcutBackup{Path: p, Backup: filepath.Join(shortcutStoreDir(), hex.EncodeToString(sum[:8])+".lnk")}
		// A shortcut Stremio recreated (e.g. after an update) is the newest
		// original: its copy replaces the older one.
		if err := copyFile(p, b.Backup); err != nil {
			logf("atalho %s: não foi possível guardar uma cópia (%v) — mantido como está", p, err)
			continue
		}
		pending[strings.ToLower(p)] = b
	}
	var paths []string
	for _, b := range pending {
		paths = append(paths, b.Path)
	}
	done, err := retargetShortcutsFn(paths, self)
	ok := map[string]bool{}
	for _, p := range done {
		ok[strings.ToLower(p)] = true
	}
	for key, b := range pending {
		if !ok[key] {
			os.Remove(b.Backup)
			logf("atalho %s: não foi possível alterar (sem permissão?) — mantido como está", b.Path)
			continue
		}
		if i, seen := backed[key]; seen {
			manifest[i] = b
		} else {
			manifest = append(manifest, b)
		}
		ours++
		logf("atalho do Stremio agora abre com o StremioRPC: %s", b.Path)
	}
	if serr := saveManifest(manifest); serr != nil {
		err = errors.Join(err, fmt.Errorf("lista de atalhos substituídos: %w", serr))
	}
	return ours, err
}

// restoreStremioShortcuts puts the original shortcuts back. A shortcut the
// user deleted stays deleted, and one Stremio already rewrote is kept.
func restoreStremioShortcuts(self string) (int, error) {
	manifest := loadManifest()
	if len(manifest) == 0 {
		return 0, nil
	}
	var paths []string
	for _, b := range manifest {
		paths = append(paths, b.Path)
	}
	current := map[string]lnkInfo{}
	if found, err := listShortcutsFn(paths); err == nil {
		for _, l := range found {
			current[strings.ToLower(l.Path)] = l
		}
	} else {
		return 0, err
	}
	restored := 0
	var errs []error
	var keep []shortcutBackup
	for _, b := range manifest {
		l, exists := current[strings.ToLower(b.Path)]
		if exists && samePath(l.Target, self) {
			if err := copyFile(b.Backup, b.Path); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", b.Path, err))
				keep = append(keep, b)
				continue
			}
			restored++
		}
		os.Remove(b.Backup)
	}
	errs = append(errs, saveManifest(keep))
	return restored, errors.Join(errs...)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(in, 1<<20)); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
