//go:build e2e

package main

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var oldListed = syscall.NewCallback(func(h, list uintptr) uintptr {
	*(*[]uintptr)(unsafe.Pointer(list)) = append(*(*[]uintptr)(unsafe.Pointer(list)), h)
	return 1
})

func oldWay() int {
	var all []uintptr
	windows.EnumWindows(oldListed, unsafe.Pointer(&all))
	return len(all)
}

func TestAOldWayForReal(t *testing.T) {
	empty := 0
	for i := 0; i < 300; i++ {
		n := make(chan int)
		go func() { runtime.GC(); n <- oldWay() }()
		if <-n == 0 {
			empty++
		}
	}
	t.Logf("old way: %d of 300 lists came empty; new way has %d windows", empty, len(allWindows()))
}
