package main

import (
	"strings"
	"sync"
	"time"

	"github.com/gamebridge/host/gamestream"
)

// Seeing who is playing on this PC, and watching them.

// Playing is a guest in a game right now.
type Playing struct {
	Who  string `json:"who"`
	Game string `json:"game"`
}

type playingCache struct {
	mu  sync.Mutex
	at  time.Time
	now *Playing
}

// Playing is nil when no guest is playing. The window and the phones ask often, so the service is asked every 2 s at most.
func (a *App) Playing() *Playing {
	p := &a.playing
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.at) > 2*time.Second {
		p.now = nil
		if s, err := a.client(); err == nil {
			p.now, _ = s.playing()
		}
		p.at = time.Now()
	}
	return p.now
}

func (s *Sunshine) playing() (*Playing, error) {
	guests, err := s.Guests()
	if err != nil {
		return nil, err
	}
	who := []string{}
	for _, g := range guests {
		if g.On {
			who = append(who, g.Name)
		}
	}
	if len(who) == 0 {
		return nil, nil
	}
	var r struct {
		Apps []struct{ Name, UUID string } `json:"apps"`
		Open string                        `json:"current_app"`
	}
	if err := s.do("GET", "/api/apps", nil, &r); err != nil {
		return nil, err
	}
	p := &Playing{Who: strings.Join(who, " e ")}
	for _, a := range r.Apps {
		if a.UUID == r.Open && r.Open != "" {
			p.Game = a.Name
		}
	}
	return p, nil
}

// viewers get the same picture and sound as whoever is playing from the page: the service encodes only once.
type viewers struct {
	mu  sync.Mutex
	all map[*webSession]func(picture []byte, timestamp uint32)
}

func (v *viewers) add(s *webSession, video func([]byte, uint32)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.all == nil {
		v.all = map[*webSession]func([]byte, uint32){}
	}
	v.all[s] = video
}

func (v *viewers) remove(s *webSession) { v.mu.Lock(); defer v.mu.Unlock(); delete(v.all, s) }

func (v *viewers) video(picture []byte, ts uint32) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, f := range v.all {
		f(picture, ts)
	}
}

func (v *viewers) audio(opus []byte, length time.Duration) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for s := range v.all {
		s.writeAudio(opus, length)
	}
}

// end tells everyone watching that the game stopped.
func (v *viewers) end() {
	v.mu.Lock()
	defer v.mu.Unlock()
	for s := range v.all {
		go s.ended("A pessoa parou de jogar.")
	}
	clear(v.all)
}

// viewing is a phone that only watches: its controller does nothing.
type viewing struct {
	web  *Web
	s    *webSession
	full webStream // set: a stream of its own, when the player isn't on the page
}

func (viewing) Pad(padState) {}
func (viewing) Release()     {}

func (v viewing) NeedKeyframe() {
	if v.full != nil {
		v.full.NeedKeyframe()
	} else {
		gamestream.NeedKeyframe()
	}
}

func (v viewing) Stop() {
	if v.full != nil {
		v.full.Stop()
	} else {
		v.web.viewers.remove(v.s)
	}
}

// thisPC is the name of this PC's own browser window among the owner's devices.
const thisPC = "Este PC"

// WatchURL is the page, ready to watch whoever is playing. The first time it carries a link that lets this PC's browser in.
func (w *Web) WatchURL() (string, error) {
	for _, d := range w.app.Cfg().WebDevices {
		if d.Name == thisPC && !d.Guest {
			// shortcut: if Edge's data is erased the page asks for a link; removing "Este PC" from the list makes a new one
			return siteURL + "?assistir", w.listen()
		}
	}
	_, url, err := w.openLink(WebLink{Name: thisPC}, ownerLinkFor)
	return strings.Replace(url, "#", "?assistir#", 1), err
}
