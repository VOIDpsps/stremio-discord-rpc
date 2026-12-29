//go:build windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The real Windows encryption (DPAPI), end to end through the file.
func TestSessionDPAPI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.bin")
	old := sessionPathFn
	sessionPathFn = func() (string, error) { return path, nil }
	defer func() { sessionPathFn = old }()

	const key = "SECRETSESSIONKEY123=="
	if err := saveSession(key); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(key)) {
		t.Fatal("key stored in plain text")
	}
	if got := loadSession(); got != key {
		t.Fatalf("round trip: %d bytes back", len(got))
	}
	raw[len(raw)/2] ^= 0xff
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if loadSession() != "" {
		t.Fatal("tampered file accepted")
	}
}
