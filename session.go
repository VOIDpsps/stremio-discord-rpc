package main

import (
	"errors"
	"os"
	"path/filepath"
)

// The Stremio session key is stored only when other_devices is on,
// encrypted by Windows (DPAPI) for the current user, and never logged.

// sessionJS reads the session of the signed-in user in Stremio's page.
// "out" is only reported when the profile was read and has no user.
const sessionJS = `(() => {
	try {
		const p = JSON.parse(localStorage.getItem('profile'));
		if (!p || typeof p !== 'object') return { state: 'unknown' };
		if (p.auth && typeof p.auth.key === 'string') return { state: 'in', key: p.auth.key };
		return { state: p.auth === null ? 'out' : 'unknown' };
	} catch (_) { return { state: 'unknown' }; }
})()`

// Overridable in tests.
var (
	sessionPathFn = func() (string, error) {
		base, err := os.UserCacheDir() // %LOCALAPPDATA%: does not roam
		if err != nil {
			return "", err
		}
		return filepath.Join(base, appName, "session.bin"), nil
	}
	protectFn   = protectData
	unprotectFn = unprotectData
	autostartFn = setAutostart
)

func validSessionKey(k string) bool {
	if len(k) < 8 || len(k) > 512 {
		return false
	}
	for _, c := range k {
		if c <= ' ' || c > '~' {
			return false
		}
	}
	return true
}

func saveSession(key string) error {
	path, err := sessionPathFn()
	if err != nil {
		return err
	}
	data, err := protectFn([]byte(key))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// loadSession returns "" when nothing (usable) is stored.
func loadSession() string {
	path, err := sessionPathFn()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	key, err := unprotectFn(data)
	if err != nil || !validSessionKey(string(key)) {
		logf("sessão do Stremio guardada não pôde ser lida — abra o Stremio neste PC para renovar")
		return ""
	}
	return string(key)
}

func deleteSession() error {
	path, err := sessionPathFn()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
