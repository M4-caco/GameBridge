package main

import (
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gamebridge/host/gamestream"
)

// A game left open with nobody streaming it: the phone closed, lost the network or went back to its games.
// The service then plays the game's sound on the PC and keeps its screen; PRO2SIR mutes the PC right away
// and closes the game after a while (Config.AwayCloseMin), so the session always ends clean.

// errStillStreamSink: the default sound device is still the stream's virtual one.
var errStillStreamSink = errors.New("o som ainda está no alto-falante virtual")

const defaultAwayMin = 10

// awayMinutes is the limit in minutes (-1 = never), for the phone.
var awayMinutes atomic.Int32 // the phone also gives up on a stream left in the background after 10 minutes

// awayLimit is how long a game may stay open with nobody playing; 0 = never closed by PRO2SIR.
func (c Config) awayLimit() time.Duration {
	switch {
	case c.AwayCloseMin < 0:
		return 0
	case c.AwayCloseMin == 0:
		return defaultAwayMin * time.Minute
	}
	return time.Duration(c.AwayCloseMin) * time.Minute
}

// awayWatch remembers since when the open game has had nobody playing.
type awayWatch struct {
	mu     sync.Mutex
	open   string    // the game the service has open, as last seen
	game   string    // open with nobody playing; "" = not away
	since  time.Time // when that started
	muted  bool      // the PC's sound is muted by us
	closed time.Time // last time we asked the service to close it
}

// step works out what to do now. open is the game the service has open, on whether anyone is streaming it.
func (w *awayWatch) step(open string, on bool, now time.Time, limit time.Duration) (mute, unmute, close bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.open = open
	if open == "" || on {
		w.game, w.since = "", time.Time{}
		unmute, w.muted = w.muted, false
		return false, unmute, false
	}
	if w.game != open {
		w.game, w.since = open, now
	}
	if !w.muted && !notGame(open) { // the desktop has no game sound to hide, and the owner may be back at the PC
		mute, w.muted = true, true
	}
	// the service's own entries (the desktop) have nothing to lose: they go after a short reconnect window
	if notGame(open) {
		limit = time.Minute
	}
	due := limit > 0 && now.Sub(w.since) >= limit
	if due && now.Sub(w.closed) >= 30*time.Second { // a game slow to close isn't asked every few seconds
		close, w.closed = true, now
	}
	return mute, false, close
}

// Away is the open game nobody is playing, for the PC's window; nil when there is none.
type Away struct {
	Game     string `json:"game"`
	ClosesIn int    `json:"closesIn"` // seconds; -1 = never
	Muted    bool   `json:"muted"`
}

func (w *awayWatch) state(now time.Time, limit time.Duration) *Away {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.game == "" {
		return nil
	}
	in := -1
	if notGame(w.game) {
		limit = time.Minute
	}
	if limit > 0 {
		in = max(int((limit - now.Sub(w.since)).Seconds()), 0)
	}
	return &Away{Game: w.game, ClosesIn: in, Muted: w.muted}
}

// watchAway checks the service every 3 s while PRO2SIR runs. Quitting PRO2SIR calls away.release itself.
func (a *App) watchAway() {
	a.away.release() // a sound we muted before an update or a crash
	for ; ; time.Sleep(3 * time.Second) {
		limit := a.Cfg().awayLimit()
		awayMinutes.Store(int32(limit / time.Minute))
		if limit == 0 {
			awayMinutes.Store(-1)
		}
		s, err := a.client()
		if err != nil {
			continue
		}
		open, err := s.openApp()
		if err != nil {
			continue
		}
		on := gamestream.Busy()
		if !on && open != "" {
			devs, err := s.devices()
			if err != nil {
				continue
			}
			for _, d := range devs {
				on = on || d.On
			}
		}
		if on {
			noteStreamSink()
		}
		mute, unmute, close := a.away.step(open, on, time.Now(), limit)
		switch {
		case mute:
			a.away.mutePC(open)
		case unmute:
			a.away.release()
		}
		if close {
			log.Printf("sessão: fechando %s, ninguém voltou a jogar", open)
			if err := a.EndPlaying(); err != nil {
				log.Printf("sessão: não fechou %s: %v", open, err)
			}
		}
	}
}

// OpenGame is the game open on the PC (seen at most 3 s ago), or "".
func (a *App) OpenGame() string { a.away.mu.Lock(); defer a.away.mu.Unlock(); return a.away.open }

// Away is what the PC's window shows about a game left open.
func (a *App) Away() *Away { return a.away.state(time.Now(), a.Cfg().awayLimit()) }

// mutePC mutes the PC's speakers, unless they already were. The service switches the sound back to them
// when the last phone leaves; until it has, the next check tries again.
func (w *awayWatch) mutePC(game string) {
	if err := muteSpeakers(); err != nil {
		w.mu.Lock()
		w.muted = false
		w.mu.Unlock()
		if err != errStillStreamSink {
			log.Printf("sessão: não deu para deixar o som do PC mudo: %v", err)
		}
		return
	}
	log.Printf("sessão: %s ficou aberto sem ninguém jogando; som do PC mudo", game)
}

// release gives the PC its sound back, if we took it.
func (w *awayWatch) release() {
	if err := unmuteSpeakers(); err != nil {
		log.Printf("sessão: não deu para devolver o som do PC: %v", err)
	}
}
