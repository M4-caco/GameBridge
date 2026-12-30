package main

import (
	"slices"
	"testing"
)

func TestDialogProfileAnswersWithAAndB(t *testing.T) {
	m := NewMapper()
	if o := m.Step(Pad{Buttons: buttonBits["A"]}, dialogProfile); !slices.Contains(o.Down, "ENTER") {
		t.Fatalf("A should press Enter: %+v", o)
	}
	if o := m.Step(Pad{Buttons: buttonBits["B"]}, dialogProfile); !slices.Contains(o.Up, "ENTER") || !slices.Contains(o.Down, "ESC") {
		t.Fatalf("B should release Enter and press Esc: %+v", o)
	}
	if o := m.Step(Pad{LX: 32767}, dialogProfile); o.DX != 0 || o.DY != 0 || len(o.Down) != 0 {
		t.Fatalf("sticks do nothing in a window: %+v", o)
	}
}
