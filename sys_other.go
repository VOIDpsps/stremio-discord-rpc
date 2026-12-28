//go:build !windows

package main

import (
	"fmt"
	"os"
)

// Non-Windows stubs: the app targets Stremio 5 on Windows (WebView2), but
// the logic builds and runs elsewhere for development and testing.

func singleInstance() (func(), bool)     { return func() {}, true }
func stopSignal() <-chan struct{}        { return make(chan struct{}) }
func signalStop() bool                   { return false }
func doInstall(int, string) error        { return errUnsupported }
func doUninstall() error                 { return errUnsupported }
func startDetached(...string) error      { return errUnsupported }
func attachConsole()                     {}
func isAccessDenied(error) bool          { return false }
func runElevated(string) (uint32, error) { return 1, errUnsupported }
func isElevated() bool                   { return false }
func notify(msg string)                  { fmt.Fprintln(os.Stderr, msg) }

func instanceRunning() bool        { return false }
func policyValue() (string, error) { return "", errUnsupported }
func openPath(string)              {}
func launchStremio(int) error      { return errUnsupported }

func systemLanguage() string          { return systemLanguageFromEnv() }
func stremioExePath() (string, error) { return "", errUnsupported }
