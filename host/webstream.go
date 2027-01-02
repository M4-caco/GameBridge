package main

import (
	"bytes"
	"cmp"
	"crypto"
	"crypto/aes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gamebridge/host/gamestream"
)

// A phone on the page is, for the streaming service on this PC, one more paired device: with its own certificate,
// name and permissions. This file pairs it, lists its games and starts them.

// deviceClient talks to the service as d. Only to this PC, so the service's own certificate isn't checked.
func deviceClient(d WebDevice) (*http.Client, error) {
	key, err := unseal(d.Key)
	if err != nil {
		return nil, err
	}
	me, err := tls.X509KeyPair([]byte(d.Cert), []byte(key))
	if err != nil {
		return nil, err
	}
	return &http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, Proxy: nil, TLSClientConfig: &tls.Config{
		InsecureSkipVerify:   true,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &me, nil },
	}}}, nil
}

type serviceAnswer struct {
	Status    int    `xml:"status_code,attr"`
	Message   string `xml:"status_message,attr"`
	Paired    string `xml:"paired"`
	Cert      string `xml:"plaincert"`
	Challenge string `xml:"challengeresponse"`
	Secret    string `xml:"pairingsecret"`
	Version   string `xml:"appversion"`
	Gfe       string `xml:"GfeVersion"`
	Codecs    int    `xml:"ServerCodecModeSupport"`
	Current   int    `xml:"currentgame"`
	RTSP      string `xml:"sessionUrl0"`
	Apps      []struct {
		Title string `xml:"AppTitle"`
		ID    int    `xml:"ID"`
	} `xml:"App"`
}

// ask calls the service as d; https: with d's certificate.
func (d WebDevice) ask(https bool, path string, q url.Values) (out serviceAnswer, err error) {
	cl := &http.Client{Timeout: 20 * time.Second}
	base := "http://localhost:" + hostHTTPPort
	if https {
		base = "https://localhost:" + hostHTTPSPort
		if cl, err = deviceClient(d); err != nil {
			return out, err
		}
	}
	if q == nil {
		q = url.Values{}
	}
	q.Set("uniqueid", d.ID)
	resp, err := cl.Get(base + "/" + path + "?" + q.Encode())
	var dial *net.OpError
	for i := 0; i < 24 && errors.As(err, &dial) && dial.Op == "dial"; i++ { // it restarts now and then, for a few seconds
		time.Sleep(500 * time.Millisecond)
		resp, err = cl.Get(base + "/" + path + "?" + q.Encode())
	}
	if err != nil {
		return out, fmt.Errorf("o serviço de transmissão não respondeu: %w", errors.Unwrap(err))
	}
	defer resp.Body.Close()
	err = xml.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out)
	if err == nil && out.Status != http.StatusOK {
		err = fmt.Errorf("o serviço de transmissão recusou (%d %s)", out.Status, out.Message)
	}
	return out, err
}

// pairDevice gives d a certificate and makes the service accept it, with the permissions its name asks for.
func (w *Web) pairDevice(d *WebDevice) error {
	s, err := w.app.client()
	if err != nil {
		return err
	}
	var dial *net.OpError
	for i := 0; i < 24 && errors.As(s.Ping(), &dial) && dial.Op == "dial"; i++ { // it restarts now and then, for a few seconds
		time.Sleep(500 * time.Millisecond)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "PRO2SIR"}, NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(20, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	d.Cert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	if d.Key, err = seal(string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk}))); err != nil {
		return err
	}
	name := d.Name
	if d.Guest {
		name = guestPrefix + name
	}
	s.pinMu.Lock() // a QR or invite code still open would answer with its own PIN
	defer s.pinMu.Unlock()
	before, err := s.clientIDs()
	if err != nil {
		return err
	}
	for try := 1; ; try++ { // the service refuses the right PIN now and then
		if err = d.pair(s, key, name); err == nil {
			break
		}
		log.Printf("site: pareamento, tentativa %d: %v", try, err)
		clearPairing("localhost", d.ID)
		if try == 4 {
			return errors.New("o PC não conseguiu preparar este celular; tente de novo")
		}
	}
	if !s.newClient(before, s.acceptWait) {
		return errors.New("o PC não conseguiu preparar este celular; tente de novo")
	}
	now, _ := s.clientIDs()
	for id := range now {
		if !before[id] {
			d.UUID = id
		}
	}
	return s.TrustClients()
}

// pair is the protocol's handshake, with both ends here: the PIN goes in through the service's own panel.
func (d WebDevice) pair(s *Sunshine, key *rsa.PrivateKey, name string) error {
	pin, salt := newPIN(), randomBytes(16)
	k := sha256.Sum256(append(bytes.Clone(salt), pin...))
	type first struct {
		a   serviceAnswer
		err error
	}
	got := make(chan first, 1)
	go func() {
		a, err := d.ask(false, "pair", url.Values{"devicename": {"PRO2SIR"}, "updateState": {"1"}, "phrase": {"getservercert"},
			"salt": {hex.EncodeToString(salt)}, "clientcert": {hex.EncodeToString([]byte(d.Cert))}})
		got <- first{a, err}
	}()
	accepted := false
	for end := time.Now().Add(5 * time.Second); !accepted && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		var err error
		if accepted, err = s.sendPIN(pin, name); err != nil {
			return err
		}
	}
	if !accepted {
		return errors.New("o pedido não chegou ao serviço")
	}
	f := <-got
	if f.err != nil {
		return f.err
	}
	certPEM, _ := hex.DecodeString(f.a.Cert)
	b, _ := pem.Decode(certPEM)
	if b == nil {
		return errors.New("resposta sem certificado")
	}
	server, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		return err
	}
	mine, _ := pem.Decode([]byte(d.Cert))
	me, err := x509.ParseCertificate(mine.Bytes)
	if err != nil {
		return err
	}
	step := func(name string, v []byte) (serviceAnswer, error) {
		a, err := d.ask(false, "pair", url.Values{"devicename": {"PRO2SIR"}, "updateState": {"1"}, name: {hex.EncodeToString(v)}})
		if err == nil && a.Paired != "1" {
			err = errors.New("recusado em " + name)
		}
		return a, err
	}
	challenge := randomBytes(16)
	a, err := step("clientchallenge", ecb(k[:16], challenge, true))
	if err != nil {
		return err
	}
	enc, _ := hex.DecodeString(a.Challenge)
	if len(enc) < 48 {
		return errors.New("resposta curta")
	}
	dec := ecb(k[:16], enc[:48], false)
	secret := randomBytes(16)
	h := sha256.Sum256(concat(dec[32:48], me.Signature, secret))
	if a, err = step("serverchallengeresp", ecb(k[:16], h[:], true)); err != nil {
		return err
	}
	ps, _ := hex.DecodeString(a.Secret)
	if len(ps) < 16 || server.CheckSignature(x509.SHA256WithRSA, ps[:16], ps[16:]) != nil {
		return errors.New("o serviço não provou quem é")
	}
	if want := sha256.Sum256(concat(challenge, server.Signature, ps[:16])); !bytes.Equal(want[:], dec[:32]) {
		return errors.New("PIN trocado")
	}
	hs := sha256.Sum256(secret)
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hs[:])
	if err != nil {
		return err
	}
	_, err = step("clientpairingsecret", concat(secret, sig))
	return err
}

func concat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// ecb is AES one block at a time, as the pairing protocol wants (only over random data).
func ecb(key, in []byte, encrypt bool) []byte {
	c, _ := aes.NewCipher(key)
	out := make([]byte, len(in))
	for i := 0; i+16 <= len(in); i += 16 {
		if encrypt {
			c.Encrypt(out[i:], in[i:i+16])
		} else {
			c.Decrypt(out[i:], in[i:i+16])
		}
	}
	return out
}

// listGames is what the service lets this device see, games only.
func (w *Web) listGames(d WebDevice) ([]webGame, error) {
	var info serviceAnswer
	var infoErr error
	covers := map[string]string{}
	var both sync.WaitGroup // three encrypted connections to the service: together, the phone waits for the slowest only
	both.Add(2)
	go func() { defer both.Done(); info, infoErr = d.ask(true, "serverinfo", nil) }()
	go func() {
		defer both.Done()
		if s, err := w.app.client(); err == nil {
			apps, _ := s.apps()
			for _, a := range apps {
				name, _ := a["name"].(string)
				if p, _ := a["image-path"].(string); filepath.IsAbs(p) && fileExists(p) {
					covers[name] = p
				}
			}
		}
	}()
	list, err := d.ask(true, "applist", nil)
	both.Wait()
	if err = cmp.Or(err, infoErr); err != nil {
		return nil, err
	}
	by := ""
	if p := w.app.Playing(); p != nil && !d.Guest {
		by = p.Who
	}
	out := []webGame{}
	for _, a := range list.Apps {
		if notGame(a.Title) {
			continue
		}
		out = append(out, webGame{ID: strconv.Itoa(a.ID), Name: a.Title, Open: a.ID == info.Current, Close: a.ID == info.Current && w.mayClose(d, a.ID), By: map[bool]string{true: by}[a.ID == info.Current], Cover: covers[a.Title] != "", image: covers[a.Title]})
	}
	return out, nil
}

var (
	errOtherGame = errors.New("o PC está com outro jogo aberto. Peça para o dono fechar")
	errWontClose = errors.New("o jogo não deixou o PRO2SIR fechar. Feche no PC")
)

// launchVerb says how to get into game id while the PC has current open (0 = none). Whoever is stuck with it (a guest,
// and somebody else's game) can't close it, whatever the page asks for: the service itself would let it.
func launchVerb(stuck bool, current, id int, force bool) (verb string, closeFirst bool, err error) {
	switch {
	case current == 0:
		return "launch", false, nil
	case current == id:
		return "resume", false, nil
	case stuck || !force:
		return "", false, errOtherGame
	}
	return "launch", true, nil
}

// openStream launches (or goes back to) the game and sends it to the phone.
func (w *Web) openStream(d WebDevice, p playRequest, s *webSession) (webStream, error) {
	info, err := d.ask(true, "serverinfo", nil)
	if err != nil {
		return nil, err
	}
	id, err := strconv.Atoi(p.Game)
	if err != nil {
		return nil, errors.New("jogo desconhecido")
	}
	mine := w.mayClose(d, info.Current)
	verb, closeFirst, err := launchVerb(!mine, info.Current, id, p.Force)
	if err == errOtherGame && mine {
		name := "Um jogo"
		if list, err := d.ask(true, "applist", nil); err == nil {
			for _, a := range list.Apps {
				if a.ID == info.Current {
					name = a.Title
				}
			}
		}
		return nil, errors.New("busy:" + name)
	}
	if err != nil {
		return nil, err
	}
	w.setOpening(true) // from before the other game closes: nothing may tidy up in between
	defer w.setOpening(false)
	if closeFirst {
		if err := w.closeGame(d); err != nil && err != errWontClose {
			return nil, err
		}
		for i := 0; i < 30 && gamestream.Busy(); i++ { // the phone that was in it is told the game closed
			time.Sleep(100 * time.Millisecond)
		}
	}
	if gamestream.Busy() && verb == "resume" && !d.Guest { // someone is in it from the page: see the same picture
		w.viewers.add(s, s.videoWriter())
		gamestream.NeedKeyframe() // a picture that doesn't depend on the ones before
		return viewing{web: w, s: s}, nil
	}
	if gamestream.Busy() { // before asking the service for anything: whoever is playing must not notice
		return nil, gamestream.ErrBusy
	}
	var game *openGame
	if d.Guest || verb == "launch" { // before the service restarts: it is what knows where the game is
		if game, err = w.opened(d, id, verb == "launch"); err != nil && d.Guest {
			return nil, err
		}
	}
	if d.Guest && verb == "launch" {
		if err := w.ownerKeepsScreens(d); err != nil {
			return nil, err
		}
		game.since = time.Now()
	}
	g := &gameStream{web: w, done: make(chan struct{})}
	pass := &gate{open: !d.Guest, key: !d.Guest} // a guest's opens when the game is on the screen
	video := s.videoWriter()
	c := gamestream.Config{Address: "127.0.0.1", Version: info.Version, GfeVersion: info.Gfe, Codecs: info.Codecs,
		Width: p.W, Height: p.H, FPS: p.FPS, Kbps: p.Kbps,
		Video: func(b []byte, ts uint32) {
			if pass.picture(b) {
				video(b, ts)
				w.viewers.video(b, ts)
			}
		},
		Audio: func(b []byte, l time.Duration) {
			if pass.sound() {
				s.writeAudio(b, l)
				w.viewers.audio(b, l)
			}
		},
		Ended: func(code int) {
			if code == 0 {
				s.ended("O jogo foi fechado no PC.")
			} else {
				log.Printf("site: a transmissão parou (%d)", code)
				s.ended("A transmissão parou. Abra o jogo de novo.")
			}
		}}
	copy(c.Key[:], randomBytes(16))
	copy(c.IV[:4], randomBytes(4))
	ans, err := d.ask(true, verb, url.Values{"appid": {p.Game}, "mode": {fmt.Sprintf("%dx%dx%d", p.W, p.H, p.FPS)}, "additionalStates": {"1"}, "sops": {"0"},
		"rikey": {hex.EncodeToString(c.Key[:])}, "rikeyid": {strconv.Itoa(int(int32(binary.BigEndian.Uint32(c.IV[:]))))},
		"localAudioPlayMode": {"0"}, "surroundAudioInfo": {"196610"}, "remoteControllersBitmap": {"1"}, "gcmap": {"1"}, "gcpersist": {"0"}, "corever": {"1"}})
	if err != nil {
		return nil, err
	}
	c.RTSP = ans.RTSP
	if err := gamestream.Start(c); err != nil {
		return nil, err
	}
	log.Printf("site: %s recebendo o jogo", d.Name)
	if !p.Watch && game == nil { // the owner going back to the game: the one already known, or found now
		game, _ = w.opened(d, id, false)
	}
	if game != nil && !p.Watch {
		g.game = game
		go game.focus(g.done)
		go watchFocus(g.done, time.Second, func() (bool, bool) { win, on := game.front(); return win != nil, on },
			func(on bool) { s.send(map[string]any{"t": "focus", "on": on}) })
	}
	if d.Guest {
		first := true
		go game.guard(g.done, func(show bool) {
			pass.set(show)
			if show {
				gamestream.NeedKeyframe()
			}
			if !first {
				s.send(map[string]any{"t": "hold", "on": !show})
				w.viewers.hold(!show)
			}
			first = false
		}, s.ended)
	}
	if p.Watch && !d.Guest {
		return viewing{full: g}, nil
	}
	return g, nil
}

// gameStream passes the phone's controllers on.
type gameStream struct {
	web  *Web
	game *openGame // nil when it isn't known which game it is
	mu   sync.Mutex
	last uint16
	any  bool
	mask uint16
	done chan struct{} // closed when it stops
	once sync.Once
}

// The browser's standard button order, in the protocol's bits: A B X Y LB RB (triggers) Select Start L3 R3 ↑ ↓ ← → Guide.
var padBits = [17]uint32{0x1000, 0x2000, 0x4000, 0x8000, 0x100, 0x200, 0, 0, 0x20, 0x10, 0x40, 0x80, 1, 2, 4, 8, 0x400}

func padFlags(standard uint32) (flags uint32) {
	for i, f := range padBits {
		if standard&(1<<i) != 0 {
			flags |= f
		}
	}
	return flags
}

func (g *gameStream) Pad(p padState) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.any && int16(p.Seq-g.last) <= 0 {
		return // arrived late: a newer one is already in
	}
	g.last, g.any = p.Seq, true
	mask := uint16(0)
	for _, x := range p.Pads {
		mask |= 1 << x.Index
	}
	for _, x := range p.Pads {
		gamestream.Pad(x.Index, mask, padFlags(x.Buttons), x.LT, x.RT, x.LX, -max(x.LY, -32767), x.RX, -max(x.RY, -32767)) // up is positive there
	}
	if len(p.Pads) == 0 && g.mask != 0 {
		gamestream.Pad(0, 0, 0, 0, 0, 0, 0, 0, 0)
	}
	g.mask = mask
}

func (g *gameStream) Release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := 0; i < 4; i++ {
		if g.mask&(1<<i) != 0 {
			gamestream.Pad(i, g.mask, 0, 0, 0, 0, 0, 0, 0)
		}
	}
}

func (g *gameStream) NeedKeyframe() { gamestream.NeedKeyframe() }
func (g *gameStream) Stop() {
	g.once.Do(func() { close(g.done) })
	gamestream.Stop()
	g.web.viewers.end()
}

func (w *Web) setOpening(on bool) { w.mu.Lock(); w.opening = on; w.mu.Unlock() }

// notGame are the service's own entries, which make no sense with only a controller.
func notGame(title string) bool {
	switch strings.ToLower(title) {
	case "", "desktop", "virtual display", "virtual desktop", "steam big picture", "remote input", "terminate":
		return true
	}
	return false
}
