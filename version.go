package main

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// buildTime is stamped in at release time (-ldflags "-X main.buildTime=2026-12-02T09:20:00Z"). Development builds
// leave it empty and never update themselves.
var buildTime string

// bootID changes every time the server starts, so open pages can tell that the server was replaced.
var bootID = func() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}()

func builtAt() (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, buildTime)
	return t, err == nil
}
