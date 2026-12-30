package main

import (
	"slices"
	"testing"
	"time"
)

func TestOnlyTheGameIsClosed(t *testing.T) {
	opened := time.Now()
	g := &openGame{id: 7, by: "bia", since: opened, pids: map[uint32]bool{5: true, 6: true},
		places: []string{`c:\program files\steam\`, "notepad.exe"}, own: []string{`c:\program files\steam\steamapps\common\jogo\`}}
	for name, c := range map[string]struct {
		pid  uint32
		exe  string
		born time.Time
		want bool
	}{
		"in its folder":                      {1, `C:\Program Files\Steam\steamapps\common\Jogo\bin\jogo.exe`, opened, true},
		"the store":                          {2, `C:\Program Files\Steam\steam.exe`, opened, false},
		"another game":                       {3, `C:\Program Files\Steam\steamapps\common\Jogo 2\jogo.exe`, opened, false},
		"another window of the same program": {4, `C:\Windows\notepad.exe`, opened, false},
		"seen being the game":                {5, `E:\x\y.exe`, opened.Add(time.Minute), true},
		"its number given to a new program":  {6, `E:\x\y.exe`, opened.Add(time.Hour), false},
	} {
		if got := g.ours(c.pid, process{exe: c.exe, started: c.born}); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	w := &Web{game: g}
	if !w.mayClose(WebDevice{ID: "bia", Guest: true}, 7) || w.mayClose(WebDevice{ID: "ana", Guest: true}, 7) || w.mayClose(WebDevice{ID: "bia", Guest: true}, 8) || !w.mayClose(WebDevice{ID: "dono"}, 8) {
		t.Error("who may close it")
	}
}

func TestGuestSeesOnlyTheGame(t *testing.T) {
	screen, mine := rect{1920, 0, 4542, 1206}, rect{0, 0, 1920, 1080}
	opened := time.Now()
	fresh := func() *openGame {
		return &openGame{places: []string{`d:\steam\steamapps\common\jogo\`}, since: opened, pids: map[uint32]bool{}}
	}
	game := window{ID: 1, PID: 10, Exe: `D:\Steam\steamapps\common\Jogo\bin\jogo.exe`, Started: opened.Add(time.Second), Rect: screen}
	chat := window{ID: 2, PID: 20, Exe: `C:\Users\x\AppData\Local\Discord\Discord.exe`, Started: opened.Add(-time.Hour), Rect: rect{2000, 100, 2800, 900}}
	small, away := game, game
	small.Rect, away.Rect = rect{2000, 100, 3000, 900}, mine
	chatHome, chatEdge, newChrome, other, late := chat, chat, chat, chat, chat
	chatHome.Rect, chatEdge.Rect = mine, rect{0, 0, 1928, 1088}
	newChrome.Exe, newChrome.Started, newChrome.Rect = `C:\Program Files\Google\Chrome\Application\chrome.exe`, opened.Add(time.Minute), screen
	other.Exe, other.Started, other.Rect = `E:\Rockstar\Jogo2\jogo2.exe`, opened.Add(time.Minute), screen
	late = other
	late.Started = opened.Add(-time.Minute)
	launched, clicked, lateAway := other, other, other // a game with a name and a folder nobody told us
	launched.Rect, clicked.Rect, lateAway.Rect = mine, mine, mine
	clicked.Clicked, lateAway.Started = true, late.Started
	launched.PID, clicked.PID = 30, 31

	for name, c := range map[string]struct {
		all       []window
		show, fit bool
		out       int
	}{
		"nothing yet":                       {nil, false, false, 0},
		"the owner's program":               {[]window{chat}, false, false, 1},
		"the game":                          {[]window{game}, true, false, 0},
		"a program over the game":           {[]window{chat, game}, false, false, 1},
		"a program behind the game":         {[]window{game, chat}, true, false, 1},
		"a program on the owner's screen":   {[]window{chatHome, game}, true, false, 0},
		"maximized next door":               {[]window{chatEdge, game}, true, false, 0},
		"the game in a window":              {[]window{small}, false, true, 0},
		"any other program that opened":     {[]window{launched}, false, true, 0},
		"one the owner opened":              {[]window{clicked}, false, false, 0},
		"one that was already open":         {[]window{lateAway}, false, false, 0},
		"the launcher here, its game there": {[]window{launched, game}, true, true, 0},
		"the game on the owner's screen":    {[]window{away}, false, true, 0},
		"a small box of the game over it":   {[]window{small, game}, true, false, 0},
		"a browser filling the screen":      {[]window{newChrome}, false, false, 1},
		"a launcher's game from elsewhere":  {[]window{other}, true, false, 0},
		"the same, but it was open already": {[]window{late}, false, false, 1},
	} {
		l := fresh().look(screen, c.all)
		if l.Show != c.show || (l.Fit != nil) != c.fit || len(l.Out) != c.out {
			t.Errorf("%s: %+v", name, l)
		}
		if l.Covers != (l.Top != nil) || l.Top != nil && !l.Top.Rect.covers(screen) {
			t.Errorf("%s: the window to focus must be the game's one that fills the screen: %+v", name, l.Top)
		}
	}
	if r := inside(rect{2000, 100, 6000, 900}, mine); r.area() == 0 || r.overlap(mine) != r.area() {
		t.Errorf("a window sent home must fit there: %v", r)
	}
}

func TestGateStartsFromAWholePicture(t *testing.T) {
	whole, part := []byte{0, 0, 0, 1, 0x67, 1, 0, 0, 1, 0x65, 9}, []byte{0, 0, 0, 1, 0x41, 9}
	g := &gate{}
	for i, s := range []struct {
		open, want bool
		b          []byte
	}{{false, false, whole}, {true, false, part}, {true, true, whole}, {true, true, part}, {false, false, whole}, {true, false, part}} {
		if g.open != s.open {
			g.set(s.open)
		}
		if g.picture(s.b) != s.want || g.sound() != s.open {
			t.Fatalf("step %d", i)
		}
	}
}

func TestProgram(t *testing.T) {
	for cmd, want := range map[string]string{`"D:\Jogos X\a.exe" -w`: `D:\Jogos X\a.exe`, `D:\Jogos X\a.exe -w`: `D:\Jogos X\a.exe`, "notepad.exe": "notepad.exe", "": ""} {
		if got := program(cmd); got != want {
			t.Errorf("%q: %q", cmd, got)
		}
	}
}

func TestWatchFocusTellsOnlyChanges(t *testing.T) {
	steps := [][2]bool{{false, false}, {true, false}, {true, true}, {true, false}, {true, false}, {true, false}, {true, true}, {false, false}}
	stop, got, i := make(chan struct{}), []bool{}, 0
	watchFocus(stop, time.Millisecond, func() (bool, bool) {
		if i == len(steps) {
			close(stop)
			return false, false
		}
		s := steps[i]
		i++
		return s[0], s[1]
	}, func(on bool) { got = append(got, on) })
	if want := []bool{false, true}; !slices.Equal(got, want) { // one look without the focus isn't enough; then lost once, back once
		t.Fatalf("got %v, want %v", got, want)
	}
}
