package main

import (
	"testing"
	"unsafe"
)

func TestDisplayStructSizes(t *testing.T) { // as in wingdi.h
	if a, b := unsafe.Sizeof(displayPath{}), unsafe.Sizeof(sourceName{}); a != 72 || b != 84 {
		t.Fatal(a, b)
	}
}
