package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"math/big"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"
	"golang.org/x/net/websocket"
)

// Away from home the page can't reach this PC: the router drops what nobody asked for. Both sides must then send to each
// other at the same moment, so they first swap addresses through public message relays (Nostr: no account, many owners).
// A relay sees a random-looking topic and sealed bytes: the keys come from the link or from the phone's pairing. Nothing
// else passes there, never the game, and the phone still has to prove who it is afterwards (enter).

// The page lists the same relays (site/relay.js, and its CSP); any one in common is enough.
var (
	relays      = []string{"wss://relay.primal.net", "wss://nos.lol", "wss://nostr.mom", "wss://relay.ditto.pub", "wss://relay.snort.social"}
	stunServers = []string{"stun:stun.l.google.com:19302", "stun:stun.cloudflare.com:3478"}
)

const (
	relayKind  = 21997 // 20000-29999: passed on, not stored
	relaySkew  = 10 * time.Minute
	relayEvery = 3 * time.Second // how soon a new link is heard
)

// sealer talks about one link or key: only who has its knock can read or write.
type sealer struct {
	id      string // the link's or the key's
	in, out string // topics
	aead    cipher.AEAD
}

func newSealer(id, knock string) *sealer {
	k := derive([]byte(knock), "away")
	b, _ := aes.NewCipher(derive(k, "key"))
	g, _ := cipher.NewGCM(b)
	t := hex.EncodeToString(derive(k, "topic"))
	return &sealer{id: id, in: t + "a", out: t + "b", aead: g}
}

// relayMsg is what goes sealed. The PC answers with the same ID: Hi right away, then its SDP.
type relayMsg struct {
	ID  string `json:"id"`
	At  int64  `json:"at"` // ms
	Hi  bool   `json:"hi,omitempty"`
	SDP string `json:"sdp,omitempty"`
}

func (s *sealer) seal(topic string, m relayMsg) string {
	b, _ := json.Marshal(m)
	n := randomBytes(s.aead.NonceSize())
	return base64.StdEncoding.EncodeToString(s.aead.Seal(n, n, b, []byte(topic)))
}

func (s *sealer) open(topic, text string) (m relayMsg, err error) {
	b, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(b) < s.aead.NonceSize() {
		return m, errors.New("mensagem inválida")
	}
	if b, err = s.aead.Open(nil, b[:s.aead.NonceSize()], b[s.aead.NonceSize():], []byte(topic)); err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

// rendezvous listens on the relays while a link is open or a phone is paired, unless the owner turned it off.
type rendezvous struct {
	web  *Web
	stop chan bool

	mu    sync.Mutex
	conns map[*websocket.Conn]bool
	seen  map[string]time.Time // offers already answered: each relay delivers its own copy, and anyone may repeat one later

	allMu   sync.Mutex
	all     map[string]*sealer // the last answer of sealers: every relay asks each relayEvery, all day, and it nearly never changes
	allAt   time.Time
	links   []WebLink // what it was made from: every change of the config makes new lists
	devices []WebDevice
}

func (w *Web) meet() *rendezvous {
	r := &rendezvous{web: w, stop: make(chan bool), conns: map[*websocket.Conn]bool{}, seen: map[string]time.Time{}}
	for _, u := range relays {
		go r.relay(u)
	}
	return r
}

// close ends it; the relays' connections close on their next tick.
func (r *rendezvous) close() { close(r.stop) }

func sameList[T any](a, b []T) bool { return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0]) }

// sealers is who may call now, by topic. A link may stay a minute after it expires: enter refuses it anyway.
func (r *rendezvous) sealers() map[string]*sealer {
	c, out := r.web.app.Cfg(), map[string]*sealer{}
	if c.WebHomeOnly {
		return out
	}
	r.allMu.Lock()
	defer r.allMu.Unlock()
	if time.Since(r.allAt) < time.Minute && sameList(c.WebLinks, r.links) && sameList(c.WebDevices, r.devices) {
		return r.all
	}
	r.all, r.allAt, r.links, r.devices = out, time.Now(), c.WebLinks, c.WebDevices
	add := func(id string) {
		if k := r.web.knock(id); k != "" { // "" = expired
			s := newSealer(id, k)
			out[s.in] = s
		}
	}
	for _, l := range c.WebLinks {
		add(l.ID)
	}
	for _, d := range c.WebDevices {
		for _, k := range d.Keys {
			add(k.ID)
		}
	}
	return out
}

// relay keeps one relay connected while there is someone to hear.
func (r *rendezvous) relay(url string) {
	for pause := 5 * time.Second; ; {
		if len(r.sealers()) > 0 {
			start := time.Now()
			err := r.listen(url)
			if err != nil {
				log.Printf("site: %s: %v", url, err)
			}
			if time.Since(start) > time.Minute {
				pause = 5 * time.Second
			}
			if err != nil {
				select {
				case <-r.stop:
					return
				case <-time.After(pause):
				}
				pause = min(2*pause, 5*time.Minute)
			}
		}
		select {
		case <-r.stop:
			return
		case <-time.After(relayEvery):
		}
	}
}

func (r *rendezvous) listen(url string) error {
	conf, err := websocket.NewConfig(url, "http://localhost/")
	if err != nil {
		return err
	}
	conf.Dialer = &net.Dialer{Timeout: 10 * time.Second}
	conf.TlsConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	c, err := websocket.DialConfig(conf)
	if err != nil {
		return err
	}
	c.MaxPayloadBytes = 64 << 10
	r.mu.Lock()
	r.conns[c] = true
	r.mu.Unlock()
	failed := make(chan error, 1)
	defer func() {
		r.mu.Lock()
		delete(r.conns, c)
		r.mu.Unlock()
		c.Close()
	}()
	go func() {
		for {
			var raw []byte
			if err := websocket.Message.Receive(c, &raw); err != nil {
				failed <- err
				return
			}
			c.SetReadDeadline(time.Now().Add(150 * time.Second)) // asking again below makes a live relay answer
			var m []json.RawMessage
			var what string
			if json.Unmarshal(raw, &m) != nil || len(m) < 2 || json.Unmarshal(m[0], &what) != nil {
				continue
			}
			switch {
			case what == "EVENT" && len(m) == 3:
				r.hear(m[2])
			case what == "CLOSED":
				failed <- errors.New(string(raw))
				return
			}
		}
	}()
	var had []string
	var asked time.Time
	for tick := time.NewTicker(relayEvery); ; {
		all := r.sealers()
		topics := make([]string, 0, len(all))
		for t := range all {
			topics = append(topics, t)
		}
		slices.Sort(topics)
		if len(topics) == 0 {
			return nil
		}
		if !slices.Equal(topics, had) || time.Since(asked) > time.Minute {
			r.mu.Lock()
			err := send(c, []any{"REQ", "p", map[string]any{"kinds": []int{relayKind}, "#x": topics, "since": time.Now().Unix() - 60}})
			r.mu.Unlock()
			if err != nil {
				return err
			}
			had, asked = topics, time.Now()
		}
		select {
		case <-r.stop:
			tick.Stop()
			return nil
		case err := <-failed:
			tick.Stop()
			return err
		case <-tick.C:
		}
	}
}

// hear answers an offer: on every relay, since the phone may not be on all of them.
func (r *rendezvous) hear(raw json.RawMessage) {
	var e relayEvent
	if json.Unmarshal(raw, &e) != nil || len(e.Tags) == 0 || len(e.Tags[0]) != 2 {
		return
	}
	s := r.sealers()[e.Tags[0][1]]
	if s == nil {
		return
	}
	m, err := s.open(s.in, e.Content)
	if err != nil || m.SDP == "" || !r.fresh(m) {
		return
	}
	go func() {
		r.say(s, relayMsg{ID: m.ID, Hi: true}) // so the page can tell "PC off" from "no way through"
		sdp, err := r.web.away(s.id, m.SDP)
		if err != nil {
			log.Printf("site: %s: %v", s.id, err)
			return
		}
		r.say(s, relayMsg{ID: m.ID, SDP: sdp})
	}()
}

// fresh is true once for each recent offer.
func (r *rendezvous) fresh(m relayMsg) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for id, t := range r.seen {
		if now.Sub(t) > 2*relaySkew+time.Minute {
			delete(r.seen, id)
		}
	}
	if d := now.Sub(time.UnixMilli(m.At)); d > relaySkew || d < -relaySkew || !r.seen[m.ID].IsZero() {
		return false
	}
	r.seen[m.ID] = now
	return true
}

func (r *rendezvous) say(s *sealer, m relayMsg) {
	m.At = time.Now().UnixMilli()
	e := []any{"EVENT", newRelayEvent(s.out, s.seal(s.out, m))}
	r.mu.Lock()
	defer r.mu.Unlock()
	for c := range r.conns {
		send(c, e) // a dead relay is noticed by listen
	}
}

func send(c *websocket.Conn, v any) error {
	c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	defer c.SetWriteDeadline(time.Time{}) // or a later automatic pong would fail and end the connection
	return websocket.JSON.Send(c, v)
}

// away answers an offer that came by a relay. Unlike the direct way, both sides look for a path (full ICE) and the
// phone's certificate is known from the start; what follows is the same.
func (w *Web) away(id, offer string) (string, error) {
	s := &webSession{web: w, name: hex.EncodeToString(randomBytes(8)), id: id, away: true, started: time.Now(), packets: newPacketizer()}
	w.mu.Lock()
	full := len(w.sessions) >= maxSessions || w.mux == nil
	if !full {
		w.sessions[s.name] = s
	}
	w.mu.Unlock()
	if full {
		return "", errors.New("conexões demais")
	}
	var e webrtc.SettingEngine
	e.SetICEMulticastDNSMode(ice.MulticastDNSModeQueryOnly) // browsers hide their home address behind a .local name
	sdp, err := s.open(e, webrtc.Configuration{ICEServers: []webrtc.ICEServer{{URLs: stunServers}}}, offer)
	if err != nil {
		s.close()
	}
	return sdp, err
}

// ---- Nostr's envelope (NIP-01). Relays only pass on signed messages, so each run signs with a throwaway key: it proves
// nothing to us and protects nothing, which is why this arithmetic doesn't need to run in constant time.

type relayEvent struct {
	ID      string     `json:"id"`
	Pub     string     `json:"pubkey"`
	At      int64      `json:"created_at"`
	Kind    int        `json:"kind"`
	Tags    [][]string `json:"tags"`
	Content string     `json:"content"`
	Sig     string     `json:"sig"`
}

var relayKey = sync.OnceValue(func() []byte { return randomBytes(32) })

func newRelayEvent(topic, content string) relayEvent {
	e := relayEvent{At: time.Now().Unix(), Kind: relayKind, Tags: [][]string{{"x", topic}}, Content: content}
	x, _ := schnorr(relayKey(), make([]byte, 32), make([]byte, 32))
	e.Pub = hex.EncodeToString(x)
	id := e.hash()
	_, sig := schnorr(relayKey(), id, randomBytes(32))
	e.ID, e.Sig = hex.EncodeToString(id), hex.EncodeToString(sig)
	return e
}

func (e relayEvent) hash() []byte {
	b, _ := json.Marshal([]any{0, e.Pub, e.At, e.Kind, e.Tags, e.Content}) // nothing here needs escaping
	h := sha256.Sum256(b)
	return h[:]
}

func bigHex(s string) *big.Int { n, _ := new(big.Int).SetString(s, 16); return n }

var (
	curveP = bigHex("fffffffffffffffffffffffffffffffffffffffffffffffffffffffefffffc2f") // secp256k1
	curveN = bigHex("fffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364141")
	curveG = [2]*big.Int{bigHex("79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798"),
		bigHex("483ada7726a3c4655da4fbfc0e1108a8fd17b448a68554199c47d08ffb10d4b8")}
)

// times is k·G (0 < k < n).
func times(k *big.Int) (x, y *big.Int) {
	add := func(ax, ay, bx, by *big.Int) (*big.Int, *big.Int) {
		if ax == nil {
			return bx, by
		}
		num, den := new(big.Int).Sub(by, ay), new(big.Int).Sub(bx, ax)
		if den.Sign() == 0 { // only ever a doubling here
			num.Mul(num.Mul(ax, ax), big.NewInt(3))
			den.Lsh(ay, 1)
		}
		l := num.Mul(num, den.ModInverse(den.Mod(den, curveP), curveP))
		l.Mod(l, curveP)
		x := new(big.Int).Mul(l, l)
		x.Mod(x.Sub(x.Sub(x, ax), bx), curveP)
		y := new(big.Int).Sub(ax, x)
		return x, y.Mod(y.Sub(y.Mul(y, l), ay), curveP)
	}
	for i := k.BitLen() - 1; i >= 0; i-- {
		if x != nil {
			x, y = add(x, y, x, y)
		}
		if k.Bit(i) == 1 {
			x, y = add(x, y, curveG[0], curveG[1])
		}
	}
	return x, y
}

func tagged(tag string, parts ...[]byte) []byte {
	t := sha256.Sum256([]byte(tag))
	h := sha256.Sum256(slices.Concat(append([][]byte{t[:], t[:]}, parts...)...))
	return h[:]
}

// schnorr is BIP 340: the public key of secret, and its signature of msg.
func schnorr(secret, msg, aux []byte) (pub, sig []byte) {
	even := func(k *big.Int) (*big.Int, []byte) {
		x, y := times(k)
		if y.Bit(0) == 1 {
			k = new(big.Int).Sub(curveN, k)
		}
		return k, x.FillBytes(make([]byte, 32))
	}
	d, pub := even(new(big.Int).SetBytes(secret))
	t := tagged("BIP0340/aux", aux)
	for i, b := range d.FillBytes(make([]byte, 32)) {
		t[i] ^= b
	}
	k := new(big.Int).SetBytes(tagged("BIP0340/nonce", t, pub, msg))
	k, r := even(k.Mod(k, curveN))
	e := new(big.Int).SetBytes(tagged("BIP0340/challenge", r, pub, msg))
	s := e.Mod(e.Add(e.Mul(e, d), k), curveN)
	return pub, append(r, s.FillBytes(make([]byte, 32))...)
}
