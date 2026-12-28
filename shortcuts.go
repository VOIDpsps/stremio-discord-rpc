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
// .lnk files. retargetShortcutsFn points the given shortcuts at target with
// args (keeping their name and icon) and returns the ones it could save.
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
func skippedPath() string  { return filepath.Join(shortcutStoreDir(), "skipped.json") }

// Shortcuts that could not be changed (e.g. all-users shortcuts without
// admin rights): not retried on every --launch, only by install.bat.
func loadSkipped() map[string]bool {
	var l []string
	m := map[string]bool{}
	if data, err := os.ReadFile(skippedPath()); err == nil {
		_ = json.Unmarshal(data, &l)
	}
	for _, p := range l {
		m[strings.ToLower(p)] = true
	}
	return m
}

func saveSkipped(m map[string]bool) {
	if len(m) == 0 {
		os.Remove(skippedPath())
		return
	}
	var l []string
	for p := range m {
		l = append(l, p)
	}
	if data, err := json.Marshal(l); err == nil {
		_ = os.WriteFile(skippedPath(), data, 0o600)
	}
}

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

// baseName works for Windows paths on any OS (tests run on Linux).
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// isOurs reports whether a shortcut runs StremioRPC --launch, from this
// folder or any other (the user may have moved StremioRPC since).
func isOurs(l lnkInfo, self string) bool {
	return strings.TrimSpace(l.Args) == "--launch" && strings.EqualFold(baseName(l.Target), baseName(self))
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// replaceStremioShortcuts makes Stremio's own shortcuts open Stremio
// together with StremioRPC. Only shortcuts to the Stremio that --launch
// starts are taken (another copy would be swapped for this one), and ones
// with arguments are left alone (they would lose them). With quiet (on
// every --launch) shortcuts that failed before are not retried. Returns how
// many shortcuts now go through StremioRPC.
func replaceStremioShortcuts(self string, quiet bool) (int, error) {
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
	skipped := loadSkipped()

	ours := 0
	var cands, stale []string
	for _, l := range found {
		switch {
		case isOurs(l, self):
			if _, ok := backed[strings.ToLower(l.Path)]; !ok {
				continue
			}
			if samePath(l.Target, self) {
				ours++ // already replaced earlier
			} else {
				stale = append(stale, l.Path) // StremioRPC was moved: point at the new place
			}
		case samePath(l.Target, stremio) && strings.TrimSpace(l.Args) == "":
			if quiet && skipped[strings.ToLower(l.Path)] {
				continue
			}
			cands = append(cands, l.Path)
		}
	}
	if len(stale) > 0 {
		done, err := retargetShortcutsFn(stale, self, "--launch")
		for _, p := range done {
			ours++
			logf("atalho do Stremio atualizado para a nova pasta do StremioRPC: %s", p)
		}
		if err != nil {
			logf("atalhos do Stremio na pasta antiga: %v", err)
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
	done, err := retargetShortcutsFn(paths, self, "--launch")
	ok := map[string]bool{}
	for _, p := range done {
		ok[strings.ToLower(p)] = true
	}
	for key, b := range pending {
		if !ok[key] {
			os.Remove(b.Backup)
			if !skipped[key] {
				logf("atalho %s: não foi possível alterar (sem permissão?) — mantido como está", b.Path)
			}
			skipped[key] = true
			continue
		}
		delete(skipped, key)
		if i, seen := backed[key]; seen {
			manifest[i] = b
		} else {
			manifest = append(manifest, b)
		}
		ours++
		logf("atalho do Stremio agora abre com o StremioRPC: %s", b.Path)
	}
	saveSkipped(skipped)
	if serr := saveManifest(manifest); serr != nil {
		err = errors.Join(err, fmt.Errorf("lista de atalhos substituídos: %w", serr))
	}
	return ours, err
}

// restoreStremioShortcuts puts Stremio's shortcuts back: replaced ones from
// their copies, and any other shortcut that still runs StremioRPC --launch
// (e.g. one pinned after install) is pointed back at Stremio. A shortcut the
// user deleted stays deleted, one Stremio already rewrote is kept, and a
// copy is only deleted once it is no longer needed.
func restoreStremioShortcuts(self string) (int, error) {
	manifest := loadManifest()
	restored := 0
	var errs []error
	var keep []shortcutBackup
	inManifest := map[string]bool{}

	if len(manifest) > 0 {
		var paths []string
		for _, b := range manifest {
			paths = append(paths, b.Path)
			inManifest[strings.ToLower(b.Path)] = true
		}
		found, err := listShortcutsFn(paths)
		if err != nil {
			return 0, err
		}
		current := map[string]lnkInfo{}
		for _, l := range found {
			current[strings.ToLower(l.Path)] = l
		}
		for _, b := range manifest {
			l, exists := current[strings.ToLower(b.Path)]
			if exists && isOurs(l, self) {
				if err := copyFile(b.Backup, b.Path); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", b.Path, err))
					keep = append(keep, b) // keep the copy for a later try
					continue
				}
				restored++
			}
			os.Remove(b.Backup)
		}
	}

	// Shortcuts to StremioRPC --launch that have no copy (pinned after
	// install, or "Stremio (Discord)" pinned to the taskbar).
	if stremio, err := stremioExeFn(); err == nil {
		if found, err := listShortcutsFn(nil); err == nil {
			var extra []string
			for _, l := range found {
				if isOurs(l, self) && !inManifest[strings.ToLower(l.Path)] {
					extra = append(extra, l.Path)
				}
			}
			if len(extra) > 0 {
				done, err := retargetShortcutsFn(extra, stremio, "")
				restored += len(done)
				if err != nil {
					errs = append(errs, err)
				}
			}
		}
	}

	os.Remove(skippedPath())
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
