package main

import "sync/atomic"

// shutdownOnce powers the PC off for the first request only; a failed try lets the next one try again.
func shutdownOnce(done *atomic.Bool, off func() error) error {
	if !done.CompareAndSwap(false, true) {
		return nil
	}
	if err := off(); err != nil {
		done.Store(false)
		return err
	}
	return nil
}
