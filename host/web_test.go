package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pion/stun/v4"
)

func newTestWeb(t *testing.T) *Web {
	t.Helper()
	seal, unseal = plainText, plainText
	was, wasStun := relays, stunServers
	relays = nil // no test calls outside
	t.Cleanup(func() { relays, stunServers = was, wasStun })
	t.Cleanup(func() { seal, unseal = protect, unprotect })
	app, err := NewApp(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	app.web.register = func(*WebDevice) error { return nil }
	app.web.addrs = func() []string { return []string{"192.168.0.10", "2001:db8::1"} }
	t.Cleanup(app.web.Close)
	return app.web
}

func plainText(s string) (string, error) { return s, nil }

// phone does what site/app.js does.
type phone struct {
	key    *ecdsa.PrivateKey
	pub    []byte
	fp     [32]byte
	secret []byte
}

func newPhone(t *testing.T, url string) *phone {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	p := &phone{key: k, pub: pub}
	rand.Read(p.fp[:])
	_, frag, ok := strings.Cut(url, "#")
	b, err := base64.RawURLEncoding.DecodeString(frag)
	if !ok || err != nil || len(b) != 51+5+17 || b[0] != 1 || int(b[1])<<8|int(b[2]) != webPort {
		t.Fatalf("link %q %v", url, err)
	}
	p.secret = b[35:51]
	return p
}

func (p *phone) sign(msg []byte) []byte {
	h := sha256.Sum256(msg)
	r, s, _ := ecdsa.Sign(rand.Reader, p.key, h[:])
	return append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
}

func (p *phone) withLink(ch []byte, pc [32]byte) hello {
	msg := transcript(ch, pc, p.fp, p.pub)
	return hello{ID: idOf(p.secret), Pub: p.pub, MAC: derive(p.secret, "enter"+string(msg)), Sig: p.sign(msg)}
}

func (p *phone) again(ch []byte, pc [32]byte) hello {
	h := sha256.Sum256(p.pub)
	return hello{ID: hex.EncodeToString(h[:8]), Sig: p.sign(transcript(ch, pc, p.fp, p.pub))}
}

func link(t *testing.T, w *Web, l WebLink, valid time.Duration) string {
	t.Helper()
	_, url, err := w.openLink(l, valid)
	if err != nil {
		t.Fatal(err)
	}
	return url
}

func TestWebLinks(t *testing.T) {
	w := newTestWeb(t)
	pc, _ := w.fingerprint()
	ch := randomBytes(32)
	enter := func(h hello, p *phone) (WebDevice, error) { return w.enter(h, ch, pc, p.fp) }
	refused := func(what string, h hello, p *phone) {
		t.Helper()
		if d, err := enter(h, p); err == nil || d.ID != "" {
			t.Fatalf("%s got in: %+v", what, d)
		}
	}

	url := link(t, w, WebLink{Guest: true, Name: "Ana"}, time.Hour)
	ana, thief := newPhone(t, url), newPhone(t, url)
	bad := ana.withLink(ch, pc)
	bad.MAC = randomBytes(32)
	refused("a wrong secret", bad, ana)
	other := thief.withLink(ch, pc)
	other.Pub = ana.pub
	refused("someone else's key", other, thief)
	var elsewhere [32]byte
	refused("a proof made for another PC's certificate", ana.withLink(ch, elsewhere), ana)
	refused("a proof made for another connection", ana.withLink(randomBytes(32), pc), ana)
	d, err := enter(ana.withLink(ch, pc), ana)
	if err != nil || !d.Guest || d.Name != "Ana" || len(w.app.Cfg().WebLinks) != 0 {
		t.Fatalf("the right one: %+v %v", d, err)
	}
	refused("a used link", thief.withLink(ch, pc), thief)

	// next time: its own key, over this connection only
	h := ana.again(ch, pc)
	if again, err := enter(h, ana); err != nil || again.ID != d.ID || !again.Guest {
		t.Fatalf("coming back: %+v %v", again, err)
	}
	if _, err := w.enter(h, randomBytes(32), pc, ana.fp); err == nil {
		t.Fatal("a recorded hello was accepted again")
	}
	if _, err := w.enter(h, ch, pc, thief.fp); err == nil {
		t.Fatal("a hello relayed through another connection was accepted")
	}
	refused("an unknown key", thief.again(ch, pc), thief)

	// the Home Screen icon is the same device, with the same limits
	icon := newPhone(t, link(t, w, WebLink{Guest: true, Name: "Ana", Device: d.ID}, time.Hour))
	if i, err := enter(icon.withLink(ch, pc), icon); err != nil || i.ID != d.ID {
		t.Fatalf("icon: %+v %v", i, err)
	}
	icon2 := newPhone(t, link(t, w, WebLink{Guest: true, Name: "Ana", Device: d.ID}, time.Hour))
	if _, err := enter(icon2.withLink(ch, pc), icon2); err != nil {
		t.Fatal(err)
	}
	if _, err := enter(icon.again(ch, pc), icon); err != nil { // adding a second icon leaves the first one in
		t.Fatal(err)
	}
	u1, err1 := w.iconLink(d)
	u2, err2 := w.iconLink(d)
	if err1 != nil || err2 != nil || u1 != u2 { // asking again must not kill the link an icon still has to use
		t.Fatalf("icon link changed: %v %v", err1, err2)
	}
	for range 4 {
		u, _ := w.iconLink(d)
		p := newPhone(t, u)
		if _, err := enter(p.withLink(ch, pc), p); err != nil {
			t.Fatal(err)
		}
		icon2 = p
	}
	if u, _ := w.iconLink(d); u == u1 {
		t.Fatal("a used icon link was given again")
	}
	if n := len(w.app.Cfg().WebDevices[0].Keys); n != 4 {
		t.Fatalf("%d keys", n)
	}
	refused("the oldest icon", icon.again(ch, pc), icon)
	if _, err := enter(ana.again(ch, pc), ana); err != nil {
		t.Fatal("the browser lost its key", err)
	}
	if n := len(w.app.Cfg().WebDevices); n != 1 {
		t.Fatalf("%d devices", n)
	}
	waiting := newPhone(t, link(t, w, WebLink{Guest: true, Name: "Ana", Device: d.ID}, time.Hour))

	// removed: every door closes
	if found, err := w.ForgetDevice(d.ID); !found || err != nil {
		t.Fatal(found, err)
	}
	refused("a removed phone", ana.again(ch, pc), ana)
	refused("a removed phone's icon", icon2.again(ch, pc), icon2)
	refused("a removed phone's open icon link", waiting.withLink(ch, pc), waiting)

	// expired, cancelled, guessed
	p := newPhone(t, link(t, w, WebLink{Name: "iPhone"}, -time.Second))
	refused("an expired link", p.withLink(ch, pc), p)
	l, url, _ := w.openLink(WebLink{Name: "iPhone"}, time.Hour)
	w.CancelLink(l.ID)
	p = newPhone(t, url)
	refused("a cancelled link", p.withLink(ch, pc), p)
	p = newPhone(t, link(t, w, WebLink{Name: "iPhone"}, time.Hour))
	for i := 0; i < linkTries; i++ {
		h := p.withLink(ch, pc)
		h.MAC = randomBytes(32)
		refused("a guess", h, p)
	}
	refused("the right secret after too many guesses", p.withLink(ch, pc), p)
	if s := w.State(); strings.Contains(strings.ToLower(fmt.Sprint(s)), "secret") {
		t.Fatalf("the window must not get secrets: %v", s)
	}
}

// Nothing answers a stranger: only a packet keyed with a live link's or a paired phone's knock opens a connection.
func TestWebIsSilentToStrangers(t *testing.T) {
	w := newTestWeb(t)
	p := newPhone(t, link(t, w, WebLink{Name: "iPhone"}, time.Hour))
	c, err := net.Dial("udp4", "127.0.0.1:47997")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	request := func(user, key string) []byte {
		return stun.MustBuild(stun.TransactionID, stun.BindingRequest, stun.NewUsername(user), stun.NewShortTermIntegrity(key), stun.Fingerprint).Raw
	}
	silent := func(what string, b []byte) {
		t.Helper()
		c.Write(b)
		c.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		if n, err := c.Read(make([]byte, 1500)); err == nil {
			t.Fatalf("%s got an answer of %d bytes", what, n)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.sessions) != 0 {
			t.Fatalf("%s opened a connection", what)
		}
	}
	id, knock := idOf(p.secret), knockOf(p.secret)
	silent("noise", []byte("GET / HTTP/1.1\r\n\r\n"))
	silent("an unsigned request", stun.MustBuild(stun.TransactionID, stun.BindingRequest).Raw)
	silent("an unknown name", request("0011223344556677/aaaa:bbbb", knock))
	silent("a known name without the key", request(id+"/aaaa:bbbb", "wrong"))
	silent("a name with something else in it", request(id+"/aa\r\na=x:bbbb", knock))
	c.Write(request(id+"/aaaa:bbbb", knock))
	for i := 0; ; i++ {
		w.mu.Lock()
		n := len(w.sessions)
		w.mu.Unlock()
		if n == 1 {
			break
		}
		if i == 50 {
			t.Fatal("the link's own phone was ignored")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestParsePad(t *testing.T) {
	b := []byte{0, 7, 1, 0, 1, 0, 1, 255, 0, 0x80, 0, 0x7f, 0xff, 0, 0, 0, 1}
	p, ok := parsePad(b)
	if !ok || p.Seq != 7 || len(p.Pads) != 1 || p.Pads[0] != (pad{1, 1<<16 | 1, 255, 0, -32768, 32767, 0, 1}) {
		t.Fatalf("%v %+v", ok, p)
	}
	if f := padFlags(p.Pads[0].Buttons); f != 0x1400 { // A and Guide
		t.Fatalf("%x", f)
	}
	for _, bad := range [][]byte{{}, {1}, b[:10], append(make([]byte, 2), 9, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0), make([]byte, 2+5*padBytes)} {
		if _, ok := parsePad(bad); ok {
			t.Fatalf("accepted %x", bad)
		}
	}
}

func TestSiteAllowed(t *testing.T) {
	const exe = `C:\Users\Ana\PRO2SIR.exe`
	allow := "v2.33|Action=Allow|Active=TRUE|Dir=In|Protocol=17|LPort=47997|App=" + exe + "|Name=PRO2SIR (jogar pelo site)|"
	block := "v2.33|Action=Block|Active=TRUE|Dir=In|Protocol=17|Profile=Public|App=c:\\users\\ana\\pro2sir.exe|Name=pro2sir.exe|"
	for _, c := range []struct {
		rules []string
		ok    bool
	}{
		{nil, false},
		{[]string{allow}, true},
		{[]string{allow, block}, false},
		{[]string{strings.Replace(allow, "Protocol=17", "Protocol=6", 1)}, false},
		{[]string{strings.Replace(allow, "Active=TRUE", "Active=FALSE", 1)}, false},
		{[]string{strings.Replace(allow, "LPort=47997", "LPort=47996", 1)}, false},
		{[]string{strings.Replace(allow, "PRO2SIR.exe", "outro.exe", 1)}, false},
		{[]string{"v2.33|Action=Allow|Active=TRUE|Dir=In|App=" + exe + "|Name=x|"}, true},
	} {
		if ok, _ := siteAllowed(c.rules, exe); ok != c.ok {
			t.Errorf("%v: %v", c.rules, ok)
		}
	}
	if _, b := siteAllowed([]string{allow, block}, exe); len(b) != 1 || b[0] != "pro2sir.exe" {
		t.Fatal(b)
	}
}

// Only the owner closes a game that is open, and only after saying so.
func TestGuestNeverClosesAGame(t *testing.T) {
	for _, c := range []struct {
		guest       bool
		current, id int
		force       bool
		verb        string
		closes, ok  bool
	}{
		{true, 0, 7, false, "launch", false, true},
		{true, 7, 7, true, "resume", false, true},
		{true, 5, 7, false, "", false, false},
		{true, 5, 7, true, "", false, false},
		{false, 5, 7, false, "", false, false},
		{false, 5, 7, true, "launch", true, true},
	} {
		if verb, closes, err := launchVerb(c.guest, c.current, c.id, c.force); verb != c.verb || closes != c.closes || (err == nil) != c.ok {
			t.Errorf("%+v: %q %v %v", c, verb, closes, err)
		}
	}
}

func TestShrinkPicture(t *testing.T) {
	pic := func(w, h int) []byte {
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := range m.Pix {
			m.Pix[i] = 200
		}
		m.Set(0, 0, color.NRGBA{}) // see-through corner
		var b bytes.Buffer
		png.Encode(&b, m)
		return b.Bytes()
	}
	for _, c := range []struct {
		kind       string
		w, h, W, H int
		format     string
	}{
		{"hero", 3840, 1240, 1600, 517, "jpeg"},
		{"", 600, 900, 400, 600, "jpeg"},
		{"logo", 1280, 720, 800, 450, "png"},
		{"hero", 1200, 400, 1200, 400, "png"}, // small enough: as it is
	} {
		got := shrinkPicture(pic(c.w, c.h), c.kind)
		cfg, format, err := image.DecodeConfig(bytes.NewReader(got))
		if err != nil || cfg.Width != c.W || cfg.Height != c.H || format != c.format {
			t.Fatalf("%+v: %dx%d %s %v", c, cfg.Width, cfg.Height, format, err)
		}
	}
	if b := []byte("not a picture"); !bytes.Equal(shrinkPicture(b, "hero"), b) {
		t.Fatal("changed what it can't read")
	}
	m, _ := png.Decode(bytes.NewReader(shrinkPicture(pic(1600, 1600), "logo")))
	if c := color.NRGBAModel.Convert(m.At(1, 1)).(color.NRGBA); c.A != 200 || c.R < 198 || c.R > 201 || c.G != c.R || c.B != c.R {
		t.Fatalf("averaged badly: %v", c)
	}
}

type idleStream struct{}

func (idleStream) Pad(padState)  {}
func (idleStream) Release()      {}
func (idleStream) NeedKeyframe() {}
func (idleStream) Stop()         {}

// "Jogando agora" in the PC's window: only with a game's picture open, not with the list of games.
func TestWebPlayingNeedsAStream(t *testing.T) {
	w := NewWeb(nil)
	s := &webSession{web: w, name: "a", dev: WebDevice{ID: "d1"}}
	w.sessions["a"] = s
	if !w.connected("d1") || w.playing("d1") {
		t.Fatal("connected to the list only: not playing")
	}
	s.stream = idleStream{}
	if !w.playing("d1") || w.playing("d2") {
		t.Fatal("with a stream: playing, and only that device")
	}
}
