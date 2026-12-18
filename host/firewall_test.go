package main

import (
	"testing"
	"time"
)

func TestStreamBlockedFromLog(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 55, 0, 0, time.Local)
	bad := "[2026-12-18 09:50:08.243]: Info: CLIENT CONNECTED\n[2026-12-18 09:50:08.650]: Info: CLIENT DISCONNECTED\n[2026-12-18 09:50:18.067]: Error: Initial Ping Timeout\n"
	if !streamBlocked(bad, now) {
		t.Fatal("recent ping timeout not detected")
	}
	if streamBlocked(bad, now.Add(2*time.Hour)) {
		t.Fatal("old ping timeout should not warn")
	}
	if streamBlocked("[2026-12-18 09:50:08.243]: Info: CLIENT CONNECTED\n", now) {
		t.Fatal("healthy log flagged")
	}
}
