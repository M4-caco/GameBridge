package main

import (
	"strings"
	"testing"
)

func TestNightPrepCmds(t *testing.T) {
	exe := `C:\Users\x\AppData\Local\Programs\PRO2SIR\PRO2SIR.exe`
	other := `[{"do":"cmd /c echo hi","undo":"","elevated":false}]`
	on, ok := nightPrepCmds(other, exe, true)
	if !ok || !strings.Contains(on, "echo hi") || !strings.Contains(on, `PRO2SIR.exe\" night on`) {
		t.Fatalf("on: %s", on)
	}
	again, _ := nightPrepCmds(on, exe, true)
	if again != on {
		t.Fatalf("adding twice must not duplicate:\n%s\n%s", on, again)
	}
	off, _ := nightPrepCmds(on, exe, false)
	if strings.Contains(off, "PRO2SIR") || !strings.Contains(off, "echo hi") {
		t.Fatalf("off: %s", off)
	}
	if empty, _ := nightPrepCmds("", exe, false); empty != "" {
		t.Fatalf("nothing to keep should give empty, got %s", empty)
	}
	if v, ok := nightPrepCmds("not json", exe, true); ok || v != "not json" {
		t.Fatal("invalid existing value must be left untouched")
	}
}
