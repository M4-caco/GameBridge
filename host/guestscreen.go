package main

import (
	"bytes"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gamebridge/host/gamestream"
)

// A guest sees the game and nothing else of this PC, and the owner's monitors stay as they are: the game goes to a
// virtual screen of its own, and its picture is only let through while the game covers that screen.

type rect struct{ L, T, R, B int32 }

func (a rect) area() int64 { return int64(max(a.R-a.L, 0)) * int64(max(a.B-a.T, 0)) }
func (a rect) overlap(b rect) int64 {
	return rect{max(a.L, b.L), max(a.T, b.T), min(a.R, b.R), min(a.B, b.B)}.area()
}
func (a rect) covers(b rect) bool {
	return a.L <= b.L+2 && a.T <= b.T+2 && a.R >= b.R-2 && a.B >= b.B-2
}

type window struct {
	ID      uintptr
	PID     uint32
	Exe     string // full path
	Started time.Time
	Clicked bool // opened by the person at the PC (Start menu, taskbar, desktop), not by another program
	Rect    rect
}

func (w *window) after(x window) bool {
	return w != nil && w.PID != x.PID && w.Started.After(x.Started)
}

type process struct {
	exe     string
	started time.Time
	clicked bool
}

type display struct {
	Name             string
	Rect             rect
	Virtual, Primary bool
}

// openGame is the game last opened from the page, and how to tell its windows from the owner's.
type openGame struct {
	id     int
	name   string
	by     string    // the device that opened it
	places []string  // lower case: a folder (ends in \), a program's path, or just a program's name
	own    []string  // narrower, for closing it: the folder the store installed it in (ends in \), or its program's path
	since  time.Time // when it was opened; zero: before we were looking
	home   string    // the owner's main monitor before the game

	mu   sync.Mutex
	pids map[uint32]bool
	seen time.Time // last time one of them was running
	last uintptr   // its window last seen on the game screen

	asking atomic.Bool // the phone's last tap is still being done
}

var browsers = []string{"chrome.exe", "msedge.exe", "firefox.exe", "brave.exe", "opera.exe", "vivaldi.exe"}

func (g *openGame) owns(w window, screen rect) bool {
	exe := strings.ToLower(w.Exe)
	base := exe[strings.LastIndex(exe, `\`)+1:]
	for _, p := range g.places {
		if strings.HasSuffix(p, `\`) && strings.HasPrefix(exe, p) || p == exe || p == base && p != "" {
			return true
		}
	}
	// Whatever its name: any program that opened since then, unless it was the owner who opened it (he must fill the
	// guest's screen with it to count).
	return exe != "" && !g.since.IsZero() && w.Started.After(g.since) && w.Started.Before(g.since.Add(5*time.Minute)) &&
		(!w.Clicked || w.Rect.covers(screen)) && !strings.HasPrefix(exe, `c:\windows\`) && !slices.Contains(browsers, base)
}

// guestLook is what there is to do about the windows as they are now.
type guestLook struct {
	Covers, Show bool     // the game fills the guest's screen; and nothing of the owner's is over it
	Top          *window  // the game's window that fills the screen
	Fit          *window  // the game's window, when it doesn't fill the screen
	Out          []window // the owner's windows that are on the guest's screen
}

// look reads the windows, topmost first.
func (g *openGame) look(screen rect, all []window) (l guestLook) {
	g.mu.Lock()
	defer g.mu.Unlock()
	over, top := false, window{}
	for i, w := range all {
		if g.owns(w, screen) {
			g.pids[w.PID] = true
			if w.Rect.covers(screen) {
				l.Show = l.Show || !l.Covers && !over
				if !l.Covers {
					top, l.Top = w, &all[i]
				}
				l.Covers = true
			} else if w.Rect.area() >= 640*360 && (l.Fit == nil || w.Rect.area() > l.Fit.Rect.area()) {
				l.Fit = &all[i]
			}
		} else if w.Rect.overlap(screen)*50 > screen.area() { // a maximized neighbour reaches a few pixels in
			over = true
			l.Out = append(l.Out, w)
		}
	}
	if l.Covers && !l.Fit.after(top) { // a launcher fills the screen and the game it opened is still somewhere else
		l.Fit = nil
	}
	return l
}

// ours tells the game's own programs from everything else the owner has open. This one decides what gets closed.
func (g *openGame) ours(pid uint32, p process) bool {
	exe := strings.ToLower(p.exe)
	for _, x := range g.own {
		if x == exe || strings.HasSuffix(x, `\`) && strings.HasPrefix(exe, x) {
			return true
		}
	}
	return exe != "" && g.pids[pid] && !p.started.After(g.since.Add(5*time.Minute))
}

// gone: the game was running and has not been for d.
func (g *openGame) gone(d time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for pid := range g.pids {
		if running(pid) {
			g.seen = time.Now()
			return false
		}
	}
	return len(g.pids) > 0 && time.Since(g.seen) > d
}

// guard watches the guest's screen until stop closes. show says when the picture may be sent.
func (g *openGame) guard(stop <-chan struct{}, show func(bool), end func(why string)) {
	defer physicalPixels()()
	defer g.ownersScreenMain()
	began, lastScreen, shown, ever := time.Now(), time.Now(), false, false
	var misfit, steady, said time.Time
	moved, movedAt, fits, blocker := map[uintptr]int{}, map[uintptr]time.Time{}, 0, ""
	for tick := time.NewTicker(60 * time.Millisecond); ; {
		select {
		case <-stop:
			tick.Stop()
			return
		case <-tick.C:
		}
		var guest, home *display
		screens := displays()
		for i, d := range screens {
			if d.Virtual {
				guest = &screens[i]
			} else if home == nil || d.Name == g.home {
				home = &screens[i]
			}
		}
		l := guestLook{}
		if guest != nil {
			lastScreen = time.Now()
			all := windowsOpen()
			l = g.look(guest.Rect, all)
			if !shown && !l.Show && time.Since(said) > 15*time.Second { // for when someone says it only loads
				said = time.Now()
				log.Printf("tela do convidado: esperando o jogo; telas %+v", screens)
				for _, w := range all {
					log.Printf("tela do convidado:   %s %v", exeName(w.Exe), w.Rect)
				}
			}
		}
		if l.Show != shown {
			shown, ever = l.Show, ever || l.Show
			show(shown)
		}
		if guest == nil {
			if time.Since(lastScreen) > 20*time.Second {
				end("O PC não conseguiu criar a tela do jogo. Tente de novo.")
				return
			}
			continue
		}
		if !ever && time.Since(began) > 3*time.Minute {
			end("O jogo não apareceu na tela. Peça para o dono olhar o PC.")
			return
		}
		for _, w := range l.Out {
			if name := exeName(w.Exe); name != blocker {
				blocker = name
				log.Printf("tela do convidado: %s estava nela", name)
			}
			if home != nil && moved[w.ID] < 5 && time.Since(movedAt[w.ID]) > time.Second {
				moved[w.ID]++
				movedAt[w.ID] = time.Now()
				moveWindow(w.ID, inside(w.Rect, home.Rect), false)
			}
		}
		if l.Fit == nil {
			misfit, fits = time.Time{}, 0
		} else if misfit.IsZero() {
			misfit = time.Now()
		} else if time.Since(misfit) > 3*time.Second && fits < 10 { // time for it to settle by itself
			misfit = time.Now()
			fits++
			err := moveWindow(l.Fit.ID, guest.Rect, fits%3 == 0)
			log.Printf("tela do convidado: %s em %v, levando para %v (%d): %v", exeName(l.Fit.Exe), l.Fit.Rect, guest.Rect, fits, err)
			if fits == 9 && home != nil && l.Fit.Rect.covers(home.Rect) {
				end("Este jogo só abre na tela do dono. Escolha outro jogo.")
				return
			}
		}
		// The virtual screen was the main one so the game would open on it. Once it did, wherever, the main one is the
		// owner's again, with the taskbar and the windows he opens.
		if !l.Covers && l.Fit == nil || !guest.Primary || home == nil {
			steady = time.Time{}
		} else if steady.IsZero() {
			steady = time.Now()
		} else if d := time.Since(steady); d > 8*time.Second || l.Covers && d > 2*time.Second {
			steady = time.Time{}
			makePrimary(home.Name)
		}
	}
}

// focus gives the game the focus when its window shows up on the game screen: many games ignore the controller while
// another window is focused, and the game opens behind whatever was in front. A few tries per window, so whoever
// uses the PC afterwards keeps the focus they choose.
func (g *openGame) focus(stop <-chan struct{}) {
	tries := map[uintptr]int{}
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for end := time.Now().Add(10 * time.Minute); time.Now().Before(end); {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		for _, d := range displays() {
			if !d.Virtual {
				continue
			}
			w := g.look(d.Rect, windowsOpen()).Top
			if w == nil || tries[w.ID] >= 4 {
				break
			}
			g.mu.Lock()
			mine := g.pids[foregroundPID()]
			g.mu.Unlock()
			if mine {
				tries[w.ID] = 4
				break
			}
			if userIdle() < 3*time.Second { // someone is typing or clicking: the game waits for a pause
				break
			}
			tries[w.ID]++
			log.Printf("jogo: dando o foco a %s (%d): %v", exeName(w.Exe), tries[w.ID], focusWindow(w.ID))
		}
	}
}

// front is the game's window on the game screen and whether it has the focus now; nil before it shows up.
func (g *openGame) front() (w *window, focused bool) {
	fg := foregroundPID() // 0: the lock screen or a permission prompt, which nothing can take the focus from
	for _, d := range displays() {
		if !d.Virtual {
			continue
		}
		l := g.look(d.Rect, windowsOpen())
		if w = l.Top; w == nil {
			w = l.Fit
		}
		if w != nil {
			g.mu.Lock()
			g.last, focused = w.ID, fg == 0 || g.pids[fg]
			g.mu.Unlock()
			return w, focused
		}
	}
	g.mu.Lock()
	last := g.last
	g.mu.Unlock()
	if last != 0 && minimized(last) { // a full-screen game often minimizes when it loses the focus
		return &window{ID: last}, fg == 0
	}
	return nil, false
}

// giveFocus is the phone asking for the focus back, after someone at the PC clicked another window. asked is false
// for a tap while the one before is still being done; focused is how it ended.
func (g *openGame) giveFocus() (asked, focused bool) {
	if !g.asking.CompareAndSwap(false, true) {
		return false, false
	}
	defer time.AfterFunc(time.Second, func() { g.asking.Store(false) }) // at most one a second, however fast the taps
	w, focused := g.front()
	if w == nil || focused {
		return true, true
	}
	log.Printf("jogo: o celular pediu o foco para %s: %v", exeName(w.Exe), focusWindow(w.ID))
	time.Sleep(300 * time.Millisecond)
	_, focused = g.front()
	return true, focused
}

// watchFocus tells the phone when the game loses the focus and when it gets it back, so it can offer a tap to give it
// back. Lost only counts on the second look in a row (an Alt+Tab or the game's own first moments aren't worth a
// warning), and is told again every 10 looks, in case the phone missed it.
func watchFocus(stop <-chan struct{}, every time.Duration, look func() (seen, focused bool), tell func(focused bool)) {
	t := time.NewTicker(every)
	defer t.Stop()
	last, off := true, 0
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		seen, focused := look()
		if !seen || focused { // before the game shows up there is nothing to give the focus to
			off = 0
			if !last {
				last = true
				tell(true)
			}
		} else if off++; off%10 == 2 {
			last = false
			tell(false)
		}
	}
}

func exeName(path string) string { return path[strings.LastIndex(path, `\`)+1:] }

// ownersScreenMain makes the owner's monitor the main one again, whatever happened to the game.
func (g *openGame) ownersScreenMain() {
	virtual, home := false, ""
	for _, d := range displays() {
		if d.Virtual {
			virtual = virtual || d.Primary
		} else if home == "" || d.Name == g.home {
			home = d.Name
		}
	}
	if virtual && home != "" {
		makePrimary(home)
	}
}

// inside puts a window on another screen, no bigger than it.
func inside(w, screen rect) rect {
	wd, ht := min(w.R-w.L, screen.R-screen.L), min(w.B-w.T, screen.B-screen.T)
	l, t := screen.L+(screen.R-screen.L-wd)/2, screen.T+(screen.B-screen.T-ht)/2
	return rect{l, t, l + wd, t + ht}
}

// gate lets pictures through only while open, always starting from a whole one: it was drawn after the check.
type gate struct {
	mu   sync.Mutex
	open bool
	key  bool // the whole picture arrived
	late int  // pictures since it was asked for
}

func (g *gate) set(open bool) { g.mu.Lock(); g.open, g.key, g.late = open, false, 0; g.mu.Unlock() }

func (g *gate) picture(b []byte) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.key = g.key || g.open && wholePicture(b)
	if g.open && !g.key {
		if g.late++; g.late%30 == 0 { // the request got lost
			gamestream.NeedKeyframe()
		}
	}
	return g.open && g.key
}

func (g *gate) sound() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.open }

// wholePicture finds an IDR slice in an H.264 picture.
func wholePicture(b []byte) bool {
	for {
		i := bytes.Index(b, []byte{0, 0, 1})
		if i < 0 || i+3 >= len(b) {
			return false
		}
		switch b[i+3] & 31 {
		case 5:
			return true
		case 1:
			return false
		}
		b = b[i+3:]
	}
}

// placesOf is where the game called name lives, and what of it may be closed.
func (a *App) placesOf(name string) (places, own []string) {
	add := func(exe string) {
		exe = strings.ToLower(strings.ReplaceAll(exe, "/", `\`))
		if slices.Contains(browsers, exe[strings.LastIndex(exe, `\`)+1:]) { // its other windows are the owner's
			return
		}
		if i := strings.LastIndex(exe, `\`); i > 2 && !strings.HasPrefix(exe, `c:\windows\`) {
			exe = exe[:i+1]
		}
		if exe != "" {
			places = append(places, exe)
		}
	}
	games, _ := scanAll(a.Cfg())
	for _, g := range games {
		if g.Name == name {
			if g.Dir != "" {
				add(g.Dir + `\`)
				own = append(own, places[len(places)-1])
			}
			add(program(g.Cmd))
			if p := strings.ToLower(strings.ReplaceAll(program(g.Cmd), "/", `\`)); strings.Contains(p, `:\`) {
				own = append(own, p)
			}
		}
	}
	if s, err := a.client(); err == nil {
		apps, _ := s.apps()
		for _, x := range apps {
			if x["name"] == name {
				cmd, _ := x["cmd"].(string)
				add(program(cmd))
			}
		}
	}
	return places, own
}

// program is the first word of a command line.
func program(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if strings.HasPrefix(cmd, `"`) {
		p, _, _ := strings.Cut(cmd[1:], `"`)
		return p
	}
	if i := strings.Index(strings.ToLower(cmd), ".exe"); i > 0 { // a path with spaces and no quotes
		return cmd[:i+4]
	}
	p, _, _ := strings.Cut(cmd, " ")
	return p
}

// mayClose: the owner closes any game; a guest, only the one that this same guest opened.
func (w *Web) mayClose(d WebDevice, id int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !d.Guest || w.game != nil && w.game.id == id && w.game.by == d.ID
}

// closeGame closes the game that is open on this PC. The service only knows how to close what it started itself, and a
// store's launcher starts the game in its place: what is left of the game is closed here.
func (w *Web) closeGame(d WebDevice) error {
	info, err := d.ask(true, "serverinfo", nil)
	if err != nil || info.Current == 0 {
		return err
	}
	if !w.mayClose(d, info.Current) {
		return errOtherGame
	}
	g, _ := w.opened(d, info.Current, false)
	if _, err := d.ask(true, "cancel", nil); err != nil {
		return err
	}
	if g != nil {
		log.Printf("site: %s encerrou o jogo", d.Name)
		return g.finish()
	}
	return nil
}

// opened remembers the game that is about to open, or goes back to the one that is.
func (w *Web) opened(d WebDevice, id int, now bool) (*openGame, error) {
	w.mu.Lock()
	g := w.game
	w.mu.Unlock()
	if now || g == nil || g.id != id {
		list, err := d.ask(true, "applist", nil)
		if err != nil {
			return nil, err
		}
		g = &openGame{id: id, pids: map[uint32]bool{}}
		for _, a := range list.Apps {
			if a.ID == id {
				g.name = a.Title
				g.places, g.own = w.app.placesOf(a.Title)
				log.Printf("site: %s abriu %s, que fica em %q", d.Name, a.Title, g.places)
			}
		}
		if now {
			g.since, g.by = time.Now(), d.ID
		}
		for _, d := range displays() {
			if d.Primary && !d.Virtual {
				g.home = d.Name
			}
		}
		w.mu.Lock()
		w.game = g
		w.mu.Unlock()
	}
	return g, nil
}

// ownerKeepsScreens makes the service leave the owner's monitors on for the next game. It only reads that when it
// starts, so it may have to restart: only call this with no game open.
func (w *Web) ownerKeepsScreens(d WebDevice) error {
	if !w.app.guestIn.Swap(true) {
		go w.tidyAfterGuest()
	}
	start := time.Now()
	restarted, err := w.app.tune()
	if err != nil {
		log.Printf("tela do convidado: %v", err)
		return errors.New("o PC não conseguiu preparar a tela do jogo; tente de novo")
	}
	if !restarted {
		return nil
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) { // still the old one
		if _, err := d.ask(true, "serverinfo", nil); err != nil {
			log.Printf("tela do convidado: o serviço parou depois de %v", time.Since(start).Round(time.Millisecond))
			break
		}
	}
	for end := time.Now().Add(45 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if _, err := d.ask(true, "serverinfo", nil); err == nil {
			log.Printf("tela do convidado: monitores prontos em %v", time.Since(start).Round(time.Millisecond))
			return nil
		}
	}
	return errors.New("o PC está demorando para se preparar; tente de novo")
}

// tidyAfterGuest closes, for the service, a game that was closed on its own (it would count as open forever), and
// once nothing is open puts the owner's choice about the monitors back.
func (w *Web) tidyAfterGuest() {
	for {
		time.Sleep(5 * time.Second)
		s, err := w.app.client()
		if err != nil {
			continue
		}
		open, err := s.openApp()
		if err != nil {
			continue
		}
		w.mu.Lock()
		g, opening := w.game, w.opening
		w.mu.Unlock()
		switch {
		case opening:
		case open != "":
			if g != nil && g.gone(20*time.Second) {
				s.do("POST", "/api/apps/close", nil, nil)
			}
		case !gamestream.Busy():
			w.app.guestIn.Store(false)
			if _, err := w.app.tune(); err != nil {
				log.Printf("tela do convidado: %v", err)
			}
			return
		}
	}
}
