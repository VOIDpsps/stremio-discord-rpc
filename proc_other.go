//go:build !windows

package main

func findStremioProcess() uint32 { return 0 }

func stremioNotRunning() bool { return false } // unknown here

func stremioProcessStart() int64 { return 0 }

func processExitChan(uint32) <-chan struct{} { return make(chan struct{}) }

func createShortcuts() error { return errUnsupported }
func removeShortcuts()       {}

func listShortcuts([]string) ([]lnkInfo, error)                    { return nil, errUnsupported }
func retargetShortcuts([]string, string, string) ([]string, error) { return nil, errUnsupported }
