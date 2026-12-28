package main

import (
	"runtime"
	"testing"
)

// The window list must be whole on a goroutine whose stack is small and moves in the middle of it, which is what
// sending a picture makes happen all the time.
func TestWindowListIsAlwaysWhole(t *testing.T) {
	if len(allWindows()) == 0 {
		t.Skip("no windows here")
	}
	for i := 0; i < 300; i++ {
		n := make(chan int)
		go func() { runtime.GC(); n <- len(allWindows()) }()
		if got := <-n; got == 0 {
			t.Fatalf("round %d: no windows", i)
		}
	}
}
