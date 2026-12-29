package main

import (
	"errors"
	"sync/atomic"
	"testing"
)

func TestShutdownOnce(t *testing.T) {
	var done atomic.Bool
	calls := 0
	fail := errors.New("x")
	off := func() error {
		calls++
		if calls == 1 {
			return fail
		}
		return nil
	}
	if err := shutdownOnce(&done, off); err != fail {
		t.Fatal("first try should report its error")
	}
	if shutdownOnce(&done, off) != nil || shutdownOnce(&done, off) != nil || calls != 2 {
		t.Fatalf("after a failure one more try, then nothing: %d calls", calls)
	}
}
