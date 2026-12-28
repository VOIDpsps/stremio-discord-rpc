package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestManagedInstall(t *testing.T) {
	cases := map[string]bool{
		`C:\Users\v\scoop\apps\stremio-rpc\current\StremioRPC.exe`:                         true,
		`C:\Users\v\scoop\apps\stremio-rpc\2.6.0\StremioRPC.exe`:                           true,
		`C:\Users\v\AppData\Local\Microsoft\WinGet\Packages\VOIDpsps.StremioRPC_x\a\b.exe`: true,
		`D:\StremioRCP\StremioRPC.exe`:                                                     false,
		`C:\Users\v\Downloads\scoop-notes\StremioRPC.exe`:                                  false,
		"/home/v/stremio/StremioRPC":                                                       false,
	}
	for p, want := range cases {
		if got := managedInstall(p); got != want {
			t.Errorf("managedInstall(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestDataDirPortableKeepsExeFolder(t *testing.T) {
	exe, _ := os.Executable()
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if managedInstall(exe) {
		t.Skip("test binary runs from a managed path")
	}
	called := false
	old := userConfigDirFn
	userConfigDirFn = func() (string, error) { called = true; return t.TempDir(), nil }
	defer func() { userConfigDirFn = old }()
	if got := dataDir(); got != filepath.Dir(exe) {
		t.Fatalf("dataDir() = %q, want %q", got, filepath.Dir(exe))
	}
	if called {
		t.Fatal("portable copy must not look up the user config dir")
	}
}

func TestManagedDataDir(t *testing.T) {
	base := t.TempDir()
	old := userConfigDirFn
	defer func() { userConfigDirFn = old }()

	userConfigDirFn = func() (string, error) { return base, nil }
	dir := managedDataDir(`C:\x`)
	if want := filepath.Join(base, appName); dir != want {
		t.Fatalf("managedDataDir = %q, want %q", dir, want)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("folder not created: %v", err)
	}

	userConfigDirFn = func() (string, error) { return "", errors.New("no APPDATA") }
	if got := managedDataDir(`C:\x`); got != `C:\x` {
		t.Fatalf("fallback = %q, want the exe folder", got)
	}
}
