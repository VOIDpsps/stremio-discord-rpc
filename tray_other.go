//go:build !windows

package main

type Tray struct{}

func StartTray(*App) *Tray { return nil }
func (t *Tray) Close()     {}
