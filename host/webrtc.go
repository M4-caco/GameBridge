package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"log"
	"math/big"
	"net"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/nack"
	"github.com/pion/logging"
	"github.com/pion/rtp"
	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

// webPort is the one UDP port phones reach. It opens only while there is a link to use or a phone paired.
const webPort = 47997

// Web is this PC's side of the page: it answers phones that a link or a pairing announces, and nobody else.
type Web struct {
	app *App

	mu       sync.Mutex
	mux      *ice.UDPMuxDefault
	relays   *rendezvous // open together with mux
	cert     *webrtc.Certificate
	sessions map[string]*webSession // by the ICE name the phone chose for this connection
	open     func(d WebDevice, p playRequest, s *webSession) (webStream, error)
	register func(*WebDevice) error
	library  func(WebDevice) ([]webGame, error)
	addrs    func() []string
	viewers  viewers
	game     *openGame // the last one opened from the page
	opening  bool      // a game is on its way
}

// webStream is a running game.
type webStream interface {
	Pad(p padState)
	Release() // no button pressed any more
	NeedKeyframe()
	Stop()
}

func NewWeb(app *App) *Web {
	w := &Web{app: app, sessions: map[string]*webSession{}}
	w.open, w.register, w.library, w.addrs = w.openStream, w.pairDevice, w.listGames, webAddrs
	return w
}

// seal and unseal keep secrets on disk readable by this Windows user only (tests replace them).
var seal, unseal = protect, unprotect

// identity is the certificate this PC shows to phones, always the same: links and paired phones pin it.
func (w *Web) identity() (*webrtc.Certificate, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cert != nil {
		return w.cert, nil
	}
	if enc := w.app.Cfg().WebCert; enc != "" {
		if text, err := unseal(enc); err == nil {
			if c, err := webrtc.CertificateFromPEM(text); err == nil {
				w.cert = c
				return c, nil
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "PRO2SIR"},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(30, 0, 0)}
	c, err := webrtc.NewCertificate(key, *tpl)
	if err != nil {
		return nil, err
	}
	text, err := c.PEM()
	if err != nil {
		return nil, err
	}
	enc, err := seal(text)
	if err != nil {
		return nil, err
	}
	w.cert = c
	return c, w.app.update(func(c *Config) { c.WebCert = enc })
}

func (w *Web) fingerprint() (fp [32]byte, err error) {
	c, err := w.identity()
	if err != nil {
		return fp, err
	}
	text, err := c.PEM()
	if err != nil {
		return fp, err
	}
	for rest := []byte(text); ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			return fp, errors.New("certificado inválido")
		} else if b.Type == "CERTIFICATE" {
			return sha256.Sum256(b.Bytes), nil
		}
	}
}

// Start opens the port when something needs it.
func (w *Web) Start() {
	if c := w.app.Cfg(); len(c.WebDevices) > 0 || slices.ContainsFunc(c.WebLinks, func(l WebLink) bool { return time.Now().Before(l.Until) }) {
		if err := w.listen(); err != nil {
			log.Printf("site: %v", err)
		}
	}
}

func (w *Web) listen() error {
	if _, err := w.identity(); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.mux != nil {
		return nil
	}
	quiet := logging.NewDefaultLoggerFactory()
	quiet.DefaultLogLevel = logging.LogLevelDisabled
	c, err := net.ListenUDP("udp", &net.UDPAddr{Port: webPort}) // IPv4 and IPv6 at once
	if err != nil {
		return fmt.Errorf("a porta %d está ocupada: %w", webPort, err)
	}
	c.SetReadBuffer(1 << 20)
	c.SetWriteBuffer(4 << 20) // a whole keyframe at once
	w.mux = ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: c, Logger: quiet.NewLogger("ice"), OnUnhandledPacket: w.stranger})
	w.relays = w.meet()
	return nil
}

// Close stops everything (PRO2SIR is closing).
func (w *Web) Close() {
	w.drop("", nil)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.mux != nil {
		w.mux.Close()
		w.relays.close()
		w.mux, w.relays = nil, nil
	}
}

// drop ends the sessions of a device ("" = all), except keep.
func (w *Web) drop(device string, keep *webSession) {
	w.mu.Lock()
	var out []*webSession
	for _, s := range w.sessions {
		if s != keep && (device == "" || s.device().ID == device) {
			out = append(out, s)
		}
	}
	w.mu.Unlock()
	for _, s := range out {
		s.close()
	}
}

func (w *Web) connected(device string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.sessions {
		if s.device().ID == device {
			return true
		}
	}
	return false
}

// playing: one of the device's sessions has a game's picture open (connected alone may be only the list of games).
func (w *Web) playing(device string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.sessions {
		s.mu.Lock()
		on := s.dev.ID == device && s.stream != nil
		s.mu.Unlock()
		if on {
			return true
		}
	}
	return false
}

const maxSessions = 16

// stranger gets every packet that belongs to no connection. A phone's first one is a STUN request named
// "<id>.<random>:<phone's name>" and keyed with the link's or the device's knock; anything else gets no answer at all.
func (w *Web) stranger(data []byte, from netip.AddrPort) {
	if len(data) < 20 || len(data) > 600 || !stun.IsMessage(data) {
		return
	}
	m := &stun.Message{Raw: slices.Clone(data)}
	var user stun.Username
	if m.Decode() != nil || m.Type != stun.BindingRequest || user.GetFrom(m) != nil {
		return
	}
	mine, theirs, ok := strings.Cut(string(user), ":")
	id, _, ok2 := strings.Cut(mine, "/")
	if !ok || !ok2 || !iceName.MatchString(mine) || !iceName.MatchString(theirs) {
		return
	}
	knock := w.knock(id)
	if knock == "" || stun.NewShortTermIntegrity(knock).Check(m) != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sessions[mine] != nil || len(w.sessions) >= maxSessions || w.mux == nil {
		return
	}
	s := &webSession{web: w, name: mine, started: time.Now(), id: id, packets: newPacketizer()}
	w.sessions[mine] = s
	go func() { // the phone repeats its request, and by then the connection knows it
		if err := s.answer(theirs, knock, w.mux); err != nil {
			log.Printf("site: %v", err)
			s.close()
		}
	}()
}

// iceName is what RFC 8839 allows in a name, so nothing else gets into the SDP below.
var iceName = regexp.MustCompile(`^[A-Za-z0-9+/]{4,256}$`)

const firstOffer = "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\na=group:BUNDLE 0\r\n" +
	"m=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\nc=IN IP4 0.0.0.0\r\na=mid:0\r\na=ice-options:trickle\r\na=ice-ufrag:%s\r\na=ice-pwd:%s\r\n" +
	"a=fingerprint:sha-256 %s\r\na=setup:actpass\r\na=sctp-port:5000\r\na=max-message-size:65536\r\n"

// What we can't know about the phone before it talks. ICE lite never uses the password; its certificate is checked by
// enter, which has it signed.
var (
	fakePwd = strings.Repeat("x", 24)
	fakeFP  = strings.TrimSuffix(strings.Repeat("00:", 32), ":")
)

// webSession is one connection of a phone.
type webSession struct {
	web     *Web
	name    string // ICE name of our side
	id      string
	away    bool // through the rendezvous (rendezvous.go)
	started time.Time
	pc      *webrtc.PeerConnection
	ctl     *webrtc.DataChannel
	video   *webrtc.TrackLocalStaticRTP
	audio   *webrtc.TrackLocalStaticSample
	vsender *webrtc.RTPSender
	packets rtp.Packetizer // one for the whole connection: its numbering must go on from game to game

	mu     sync.Mutex
	dev    WebDevice // empty until enter accepts it
	stream webStream
	closed bool
}

func (s *webSession) device() WebDevice { s.mu.Lock(); defer s.mu.Unlock(); return s.dev }

func (s *webSession) close() {
	s.web.mu.Lock()
	delete(s.web.sessions, s.name)
	s.web.mu.Unlock()
	s.mu.Lock()
	st, was := s.stream, s.closed
	s.stream, s.closed = nil, true
	s.mu.Unlock()
	if was {
		return
	}
	if st != nil {
		st.Stop()
	}
	if s.pc != nil {
		s.pc.Close()
	}
}

// answer makes the connection. The page wrote our half itself from the link (that is how it pins our certificate), and
// we write the phone's half from its first packet: no server in between.
func (s *webSession) answer(phone, knock string, mux ice.UDPMux) error {
	var e webrtc.SettingEngine
	e.SetLite(true)
	e.SetICEUDPMux(mux)
	e.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	e.SetIncludeLoopbackCandidate(true)
	e.SetICECredentials(s.name, knock)
	e.DisableCertificateFingerprintVerification(true) // enter checks it, see transcript
	// The phone names the path it chose only with its next check, up to a second later, and until then the library drops its
	// handshake. Any check that gets here is signed with the knock, so the first one is path enough; a named one still replaces it.
	first := true
	e.SetICEBindingRequestHandler(func(*stun.Message, ice.Candidate, ice.Candidate, *ice.CandidatePair) bool {
		defer func() { first = false }()
		return first
	})
	_, err := s.open(e, webrtc.Configuration{}, fmt.Sprintf(firstOffer, phone, fakePwd, fakeFP))
	return err
}

// open answers an offer with a connection that serves the page.
func (s *webSession) open(e webrtc.SettingEngine, conf webrtc.Configuration, offer string) (string, error) {
	cert, err := s.web.identity()
	if err != nil {
		return "", err
	}
	conf.Certificates = []webrtc.Certificate{*cert}
	quiet := logging.NewDefaultLoggerFactory()
	quiet.DefaultLogLevel = logging.LogLevelDisabled
	e.LoggerFactory = quiet
	e.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6})
	e.SetAnsweringDTLSRole(webrtc.DTLSRoleServer)
	e.SetDTLSInsecureSkipHelloVerify(true) // that round trip only proves the phone's address is real, and its signed check already did
	e.SetICETimeouts(4*time.Second, 10*time.Second, 2*time.Second)
	m, err := mediaEngine()
	if err != nil {
		return "", err
	}
	// A packet lost on the way is sent again when the phone asks (NACK). Without it one lost packet ruins the whole
	// picture, and a whole picture over Wi-Fi or the internet is hundreds of packets: the screen stayed loading.
	resend, err := nack.NewResponderInterceptor(nack.ResponderSize(8192)) // about 3 s of picture at 25 Mb/s
	if err != nil {
		return "", err
	}
	ir := &interceptor.Registry{}
	ir.Add(resend)
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(e), webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(ir)).NewPeerConnection(conf)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.pc = pc
	dead := s.closed
	s.mu.Unlock()
	if dead {
		pc.Close()
		return "", errors.New("fechada")
	}
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		switch st {
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			go s.close()
		case webrtc.PeerConnectionStateDisconnected: // often a Wi-Fi hiccup: keep the game, let go of the buttons
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.stream != nil {
				s.stream.Release()
			}
		}
	})
	yes, no, zero, one := true, false, uint16(0), uint16(1)
	if s.ctl, err = pc.CreateDataChannel("control", &webrtc.DataChannelInit{Negotiated: &yes, ID: &zero}); err != nil {
		return "", err
	}
	pad, err := pc.CreateDataChannel("pad", &webrtc.DataChannelInit{Negotiated: &yes, ID: &one, Ordered: &no, MaxRetransmits: &zero})
	if err != nil {
		return "", err
	}
	challenge := randomBytes(32)
	s.ctl.OnOpen(func() {
		s.send(map[string]any{"t": "challenge", "challenge": challenge, "own": s.fromHere() && s.web.guestLink(s.id)})
	})
	msgs := make(chan []byte, 64)
	s.ctl.OnMessage(func(m webrtc.DataChannelMessage) {
		select {
		case msgs <- m.Data:
		default:
			go s.close() // nobody plays that fast
		}
	})
	go s.serve(msgs, challenge)
	pad.OnMessage(func(m webrtc.DataChannelMessage) {
		s.mu.Lock()
		st := s.stream
		s.mu.Unlock()
		if p, ok := parsePad(m.Data); ok && st != nil {
			st.Pad(p)
		}
	})
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		return "", err
	}
	a, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	gathered, seen := webrtc.GatheringCompletePromise(pc), make(chan bool)
	var once sync.Once
	pc.OnICECandidate(func(c *webrtc.ICECandidate) { // the address the internet sees: a STUN server that doesn't answer isn't waited for
		if c != nil && c.Typ == webrtc.ICECandidateTypeSrflx {
			once.Do(func() { time.AfterFunc(300*time.Millisecond, func() { close(seen) }) })
		}
	})
	if err := pc.SetLocalDescription(a); err != nil {
		return "", err
	}
	select {
	case <-gathered:
	case <-seen:
	case <-time.After(3 * time.Second): // a STUN server is down: go with what there is
	}
	return pc.LocalDescription().SDP, nil
}

func (s *webSession) send(v any) {
	b, _ := json.Marshal(v)
	s.ctl.SendText(string(b))
}

func (s *webSession) phoneFP() (fp [32]byte) {
	return sha256.Sum256(s.pc.SCTP().Transport().GetRemoteCertificate())
}

// fromHere: the browser runs on this same PC. The page asks before it spends a link here: the owner may only have
// clicked it before sending it.
func (s *webSession) fromHere() bool {
	p, err := s.pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || p == nil {
		return false
	}
	from := net.ParseIP(p.Remote.Address)
	return from != nil && (from.IsLoopback() || firstIP(net.InterfaceAddrs, from.Equal) != "")
}

// near: the phone is on a home network with this PC, so there is room for the best picture.
func (s *webSession) near() bool {
	p, err := s.pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || p == nil {
		return false
	}
	ip := net.ParseIP(p.Remote.Address)
	if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return ip != nil
	}
	mine := net.ParseIP(stableIPv6())
	return ip.To4() == nil && mine != nil && ip.Mask(net.CIDRMask(64, 128)).Equal(mine.Mask(net.CIDRMask(64, 128)))
}

type webRequest struct {
	T     string `json:"t"`
	Hello hello  `json:"hello"`
	SDP   string `json:"sdp"`
	ID    string `json:"id"`
	Kind  string `json:"kind"` // cover: "hero" and "logo" are the game's other pictures
	What  string `json:"what"` // pc: the setting to change; none = only ask
	On    bool   `json:"on"`
	Note  string `json:"note"`
	Play  playRequest
}

type playRequest struct {
	Game  string `json:"game"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	FPS   int    `json:"fps"`
	Kbps  int    `json:"kbps"`
	Force bool   `json:"force"` // close the game that is open now
	Watch bool   `json:"watch"` // only see it
}

type webGame struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Open  bool   `json:"open,omitempty"`  // running now
	By    string `json:"by,omitempty"`    // the guest playing it, for the owner to watch
	Close bool   `json:"close,omitempty"` // this phone may close it
	Cover bool   `json:"cover,omitempty"`
	At    int64  `json:"at"`   // when the cover and the next two last changed; 0 = there is none
	Hero  int64  `json:"hero"`
	Logo  int64  `json:"logo"`
	image string
}

// serve handles one phone's requests, in order. Until it has proved who it is, only hello is heard, and once.
func (s *webSession) serve(msgs <-chan []byte, challenge []byte) {
	defer s.close()
	var games []webGame
	notes := 0
	late := time.NewTimer(25 * time.Second) // through the rendezvous both sides first search for a path
	defer late.Stop()
	check := time.NewTicker(time.Second)
	defer check.Stop()
	asking := "" // the PC's window on the game screen that asks something, as last told to the page
	for {
		var raw []byte
		select {
		case raw = <-msgs:
		case <-late.C:
			if s.device().ID == "" {
				return
			}
			continue
		case <-check.C:
			s.mu.Lock()
			closed, playing := s.closed, s.stream != nil
			s.mu.Unlock()
			if closed {
				return
			}
			if now := ""; playing || asking != "" {
				if playing {
					now = foregroundDialog()
				}
				if now != asking {
					asking = now
					s.send(map[string]any{"t": "dialog", "text": now})
				}
			}
			continue
		}
		var r webRequest
		if json.Unmarshal(raw, &r) != nil {
			return
		}
		d := s.device()
		if d.ID == "" {
			pc, err := s.web.fingerprint()
			if r.T != "hello" || err != nil || r.Hello.ID != s.id {
				return
			}
			d, err := s.web.enter(r.Hello, challenge, pc, s.phoneFP())
			if err != nil {
				log.Printf("site: %s: %v", s.id, err)
				s.send(map[string]any{"t": "refused", "msg": err.Error()})
				time.Sleep(time.Second) // let it arrive
				return
			}
			s.mu.Lock()
			s.dev = d
			s.mu.Unlock()
			s.web.drop(d.ID, s) // the same phone came back (page reloaded, network changed): its old connection may still hold the game
			name, _ := os.Hostname()
			s.send(map[string]any{"t": "welcome", "pc": name, "guest": d.Guest, "addrs": s.web.addrs(), "near": s.near(), "v": version})
			continue
		}
		var err error
		switch r.T {
		case "sdp":
			err = s.addMedia(r.SDP)
		case "games":
			if games, err = s.web.library(d); err == nil {
				names := make([]string, len(games))
				for i, g := range games {
					names[i], games[i].At = g.Name, stamp(g.image)
					games[i].Hero, games[i].Logo = stamp(artFile(s.web.app.path, "hero", g.Name)), stamp(artFile(s.web.app.path, "logo", g.Name))
				}
				s.send(map[string]any{"t": "games", "games": games})
				go func() {
					if ensureArt(s.web.app.path, names) {
						s.send(map[string]any{"t": "art"})
					}
				}()
			}
		case "cover":
			for _, g := range games {
				if g.ID == r.ID {
					switch r.Kind {
					case "hero", "logo":
						g.image = artFile(s.web.app.path, r.Kind, g.Name)
					}
					s.sendCover(g, r.Kind)
				}
			}
		case "play":
			err = s.play(d, r.Play)
		case "focus": // a tap on the phone: the game gets the focus back from whatever was clicked on the PC
			s.mu.Lock()
			st, _ := s.stream.(*gameStream)
			s.mu.Unlock()
			if st != nil && st.game != nil {
				go func() {
					if asked, on := st.game.giveFocus(); asked {
						s.send(map[string]any{"t": "focus", "on": on, "asked": true})
					}
				}()
			}
		case "stop":
			s.stop()
		case "close":
			s.stop()
			if err = s.web.closeGame(d); err == nil {
				s.send(map[string]any{"t": "close"})
			}
		case "pc": // the owner's own settings, as in the phone's app
			if d.Guest {
				err = errors.New("só o dono do PC muda isso")
			} else if r.What != "" {
				err = s.web.app.phoneSet(r.What, r.On)
			}
			if err == nil {
				keep, night := s.web.app.phoneState()
				s.send(map[string]any{"t": "pc", "keep": keep, "night": night, "canShutdown": canShutdown})
			}
		case "forget": // "Esquecer este PC" on the phone: the same as removing it here, and only itself
			_, err = s.web.ForgetDevice(d.ID)
		case "note": // how the page is doing: the only way to see what goes on in somebody else's phone
			if notes++; notes <= 50 {
				log.Printf("site: %s: %.600q", d.Name, r.Note)
			}
		case "icon":
			var url string
			if url, err = s.web.iconLink(d); err == nil {
				s.send(map[string]any{"t": "icon", "url": url})
			}
		}
		if err != nil {
			log.Printf("site: %s: %v", r.T, err)
			s.send(map[string]any{"t": "error", "for": r.T, "msg": err.Error()})
		}
	}
}

func (s *webSession) stop() {
	s.mu.Lock()
	st := s.stream
	s.stream = nil
	s.mu.Unlock()
	if st != nil {
		st.Stop()
	}
}

func (s *webSession) play(d WebDevice, p playRequest) error {
	if s.video == nil {
		return errors.New("a página não preparou o vídeo; abra de novo")
	}
	p.W, p.H = min(max(p.W, 640), 3840)&^1, min(max(p.H, 360), 2160)&^1
	p.FPS, p.Kbps = min(max(p.FPS, 30), 120), min(max(p.Kbps, 1000), 60000)
	s.stop()
	st, err := s.web.open(d, p, s)
	if err != nil {
		return err
	}
	s.mu.Lock()
	dead := s.closed
	if !dead {
		s.stream = st
	}
	s.mu.Unlock()
	if dead {
		st.Stop()
		return nil
	}
	id, _ := strconv.Atoi(p.Game)
	s.send(map[string]any{"t": "playing", "w": p.W, "h": p.H, "close": !p.Watch && s.web.mayClose(d, id), "awayMin": int(awayMinutes.Load())})
	return nil
}

// ended tells the page the game stopped on its own.
func (s *webSession) ended(why string) {
	s.stop()
	s.send(map[string]any{"t": "ended", "msg": why})
}

// sendCover sends a picture as {"t":"cover"} followed by its bytes in pieces, made small enough for a phone first.
func (s *webSession) sendCover(g webGame, kind string) {
	b, err := os.ReadFile(g.image)
	if err == nil {
		b = shrinkPicture(b, kind)
	}
	if err != nil || len(b) > 4<<20 {
		b = nil
	}
	s.send(map[string]any{"t": "cover", "id": g.ID, "size": len(b)})
	for len(b) > 0 {
		n := min(len(b), 16<<10)
		if s.ctl.Send(b[:n]) != nil {
			return
		}
		b = b[n:]
	}
}

// The largest each picture needs to be on a phone: decoded, a 3840-wide hero alone takes about 19 MB there.
var pictureMax = map[string]image.Point{"": {400, 600}, "hero": {1600, 1 << 14}, "logo": {800, 800}}

// shrinkPicture makes a picture no larger than its kind needs. A logo stays PNG (it is see-through), the others go as
// JPEG. One already small enough, or one it can't read, goes as it is.
func shrinkPicture(b []byte, kind string) []byte {
	box, ok := pictureMax[kind]
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if !ok || err != nil || cfg.Width <= box.X && cfg.Height <= box.Y || cfg.Width*cfg.Height > 64<<20 {
		return b
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return b
	}
	k := min(float64(box.X)/float64(cfg.Width), float64(box.Y)/float64(cfg.Height))
	small := downscale(src, max(1, int(float64(cfg.Width)*k+.5)), max(1, int(float64(cfg.Height)*k+.5)))
	var out bytes.Buffer
	if kind == "logo" {
		err = png.Encode(&out, small)
	} else {
		err = jpeg.Encode(&out, small, &jpeg.Options{Quality: 85})
	}
	if err != nil {
		return b
	}
	return out.Bytes()
}

// downscale averages each box of the picture's pixels into one, premultiplied so see-through edges stay clean.
func downscale(src image.Image, w, h int) *image.RGBA {
	r := src.Bounds()
	in, ok := src.(*image.RGBA)
	if !ok {
		in = image.NewRGBA(r)
		draw.Draw(in, r, src, r.Min, draw.Src)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0 := y * r.Dy() / h
		y1 := max((y+1)*r.Dy()/h, y0+1)
		for x := range w {
			x0 := x * r.Dx() / w
			x1 := max((x+1)*r.Dx()/w, x0+1)
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				at := in.PixOffset(r.Min.X+x0, r.Min.Y+sy)
				for _, v := range in.Pix[at : at+4*(x1-x0)] {
					sum[at%4] += int(v)
					at++
				}
			}
			n, o := (y1-y0)*(x1-x0), out.PixOffset(x, y)
			for c, v := range sum {
				out.Pix[o+c] = uint8(v / n)
			}
		}
	}
	return out
}
