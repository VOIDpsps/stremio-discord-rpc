package main

import "time"

// Overridable in tests.
var (
	findStremio      = findStremioProcess
	stremioStartedAt = stremioProcessStart
	processExited    = processExitChan
	stopSignalFn     = stopSignal
	stremioPollEvery = 3 * time.Second
	notifyFn         = notify
	stremioGone      = stremioNotRunning
)
