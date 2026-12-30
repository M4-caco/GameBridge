package main

import (
	"testing"
	"time"
)

func TestAwayStep(t *testing.T) {
	var w awayWatch
	t0 := time.Unix(1000, 0)
	lim := 10 * time.Minute
	if m, u, c := w.step("FC 26", true, t0, lim); m || u || c {
		t.Fatal("someone playing: nothing to do")
	}
	if m, _, c := w.step("FC 26", false, t0, lim); !m || c {
		t.Fatal("phone left: mute at once, don't close yet")
	}
	if m, _, c := w.step("FC 26", false, t0.Add(9*time.Minute), lim); m || c {
		t.Fatal("still waiting: mute once only")
	}
	if a := w.state(t0.Add(9*time.Minute), lim); a == nil || a.ClosesIn != 60 || !a.Muted {
		t.Fatalf("state %+v", a)
	}
	if _, _, c := w.step("FC 26", false, t0.Add(10*time.Minute), lim); !c {
		t.Fatal("time's up: close")
	}
	if _, _, c := w.step("FC 26", false, t0.Add(10*time.Minute+3*time.Second), lim); c {
		t.Fatal("closing already asked: wait before asking again")
	}
	if _, _, c := w.step("FC 26", false, t0.Add(10*time.Minute+30*time.Second), lim); !c {
		t.Fatal("game still open 30 s later: ask again")
	}
	if _, u, _ := w.step("", false, t0.Add(11*time.Minute), lim); !u || w.state(t0, lim) != nil {
		t.Fatal("game closed: sound back")
	}

	// back before the limit: sound back, the clock starts over next time
	w.step("FC 26", false, t0, lim)
	if _, u, _ := w.step("FC 26", true, t0.Add(time.Minute), lim); !u {
		t.Fatal("phone back: sound back")
	}
	if _, _, c := w.step("FC 26", false, t0.Add(10*time.Minute), lim); c {
		t.Fatal("new absence: clock restarted")
	}

	// never close; the desktop isn't muted and goes at once
	var n awayWatch
	if _, _, c := n.step("FC 26", false, t0.Add(time.Hour), 0); c || n.state(t0, 0).ClosesIn != -1 {
		t.Fatal("limit 0: never closes")
	}
	var d awayWatch
	if m, _, c := d.step("Desktop", false, t0, lim); m || c {
		t.Fatal("desktop: not muted, time to reconnect")
	}
	if _, _, c := d.step("Desktop", false, t0.Add(2*time.Minute), lim); !c {
		t.Fatal("desktop: closed after 2 minutes")
	}
	var dn awayWatch
	if _, _, c := dn.step("Desktop", false, t0.Add(time.Hour), 0); c {
		t.Fatal("desktop with never: stays")
	}

	// "Manter aberto": sound back, no closing, until the next absence
	var k awayWatch
	k.step("FC 26", false, t0, lim)
	if !k.keep() {
		t.Fatal("keep gives the sound back")
	}
	if m, _, c := k.step("FC 26", false, t0.Add(time.Hour), lim); m || c || k.state(t0, lim).ClosesIn != -1 {
		t.Fatal("kept: no mute, no close")
	}
	k.step("FC 26", true, t0.Add(time.Hour), lim)
	if m, _, _ := k.step("FC 26", false, t0.Add(time.Hour), lim); !m {
		t.Fatal("next absence: muted again")
	}
}

func TestAwayLimit(t *testing.T) {
	for min, want := range map[int]time.Duration{0: 10 * time.Minute, -1: 0, 5: 5 * time.Minute} {
		if got := (Config{AwayCloseMin: min}).awayLimit(); got != want {
			t.Errorf("%d: %v, want %v", min, got, want)
		}
	}
}
