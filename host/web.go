package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"math/big"
	"net"
	"slices"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// Playing on an iPhone without installing anything: a page (site/, served by GitHub Pages) reaches this PC directly
// over WebRTC. This file decides who may enter; webrtc.go carries it. The threat model is in docs/INSTALACAO.md.

const (
	siteURL      = "https://m4-caco.github.io/GameBridge/"
	iconPage     = siteURL + "?icone"  // an iPhone's step 1: only puts the icon on the Home Screen. No secret in it, so it never expires
	ownerLinkFor = 10 * time.Minute    // the owner's own QR code: full permissions
	guestLinkFor = 24 * time.Hour      // someone has to see the message first
	iconLinkFor  = 90 * 24 * time.Hour // from the page to its Home Screen icon, which iOS gives separate storage: the icon may be opened much later
	linkTries    = 5
)

// WebLink is an open invitation: whoever holds its secret first becomes a device, once.
type WebLink struct {
	Secret string    `json:"secret"` // encrypted with DPAPI
	ID     string    `json:"id"`
	Guest  bool      `json:"guest"`
	Name   string    `json:"name"`
	Until  time.Time `json:"until"`
	Device string    `json:"device,omitempty"` // set: only adds the Home Screen icon to this device
	Tries  int       `json:"tries,omitempty"`
}

// WebDevice is a phone that entered with a link. The streaming service knows it by its own certificate, with its own
// permissions, so a guest's limits hold even if the page were changed.
type WebDevice struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Guest bool     `json:"guest"`
	Keys  []WebKey `json:"keys"` // Safari's, then the Home Screen icon's
	UUID  string   `json:"uuid"` // in the streaming service
	Cert  string   `json:"cert"` // PEM
	Key   string   `json:"key"`  // PEM, encrypted with DPAPI
}

// WebKey is the public half of a key that never leaves the phone.
type WebKey struct {
	ID    string `json:"id"`
	Pub   []byte `json:"pub"`   // SubjectPublicKeyInfo, ECDSA P-256
	Knock string `json:"knock"` // lets the phone's first packet be told from a stranger's; not proof of identity
}

func randomBytes(n int) []byte { b := make([]byte, n); rand.Read(b); return b }

func derive(secret []byte, what string) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(what))
	return m.Sum(nil)
}

// knockOf and idOf come from a link's secret; the phone computes the same.
func knockOf(secret []byte) string {
	return base64.RawStdEncoding.EncodeToString(derive(secret, "knock"))
}
func idOf(secret []byte) string { return hex.EncodeToString(derive(secret, "id")[:8]) }

// encodeLink packs what the phone needs: version, port, certificate fingerprint, secret, this PC's addresses.
func encodeLink(fp [32]byte, secret []byte, addrs []string) string {
	b := append([]byte{1, byte(webPort >> 8), byte(webPort & 0xff)}, fp[:]...)
	b = append(b, secret...)
	for _, a := range addrs {
		if ip := net.ParseIP(a); ip.To4() != nil {
			b = append(append(b, 4), ip.To4()...)
		} else if ip != nil {
			b = append(append(b, 6), ip.To16()...)
		}
	}
	return siteURL + "#" + base64.RawURLEncoding.EncodeToString(b)
}

// iconLink is the link in the address a Home Screen icon is made from. The same one until an icon uses it: a new one each
// time would kill the one an icon just added still has to use.
func (w *Web) iconLink(d WebDevice) (string, error) {
	for _, l := range w.app.Cfg().WebLinks {
		if l.Device == d.ID && l.Tries == 0 && time.Until(l.Until) > iconLinkFor/2 {
			secret, err := unseal(l.Secret)
			if err != nil {
				break
			}
			fp, err := w.fingerprint()
			if err != nil {
				return "", err
			}
			return encodeLink(fp, []byte(secret), w.addrs()), w.listen()
		}
	}
	_, url, err := w.openLink(WebLink{Guest: d.Guest, Name: d.Name, Device: d.ID}, iconLinkFor)
	return url, err
}

// openLink creates a link. It replaces the previous one of the same kind and name, so a lost message can be sent again.
func (w *Web) openLink(l WebLink, valid time.Duration) (WebLink, string, error) {
	secret := randomBytes(16)
	enc, err := seal(string(secret))
	if err != nil {
		return l, "", err
	}
	fp, err := w.fingerprint()
	if err != nil {
		return l, "", err
	}
	l.Secret, l.ID, l.Until = enc, idOf(secret), time.Now().Add(valid)
	err = w.app.update(func(c *Config) {
		c.WebLinks = append(slices.DeleteFunc(slices.Clone(c.WebLinks), func(o WebLink) bool {
			return time.Now().After(o.Until) || (o.Guest == l.Guest && o.Name == l.Name && o.Device == l.Device)
		}), l)
	})
	if err != nil {
		return l, "", err
	}
	return l, encodeLink(fp, secret, w.addrs()), w.listen()
}

// iconStep2: on an iPhone the page gives this link to the icon, which has storage of its own, instead of spending it in Safari.
func iconStep2(link string) string { return strings.Replace(link, "#", "?colar#", 1) }

// CreateWebLink makes the owner's link (full permissions) or a guest's (games and controller only).
func (w *Web) CreateWebLink(guest bool, name string) (map[string]any, error) {
	if _, err := w.app.client(); err != nil {
		return nil, err
	}
	if err := allowSite(); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = map[bool]string{true: "Convidado", false: "iPhone"}[guest]
	}
	valid := ownerLinkFor
	if guest {
		valid = guestLinkFor
	}
	l, url, err := w.openLink(WebLink{Guest: guest, Name: name}, valid)
	if err != nil {
		return nil, err
	}
	if !guest {
		url = iconStep2(url)
	}
	png, err := qrcode.Encode(url, qrcode.Medium, 512)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": l.ID, "url": url, "until": l.Until, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)}, nil
}

func (w *Web) CancelLink(id string) error {
	return w.app.update(func(c *Config) {
		c.WebLinks = slices.DeleteFunc(slices.Clone(c.WebLinks), func(l WebLink) bool { return l.ID == id })
	})
}

// knock finds who a phone's first packet says it is: a live link or a device's key. "" = a stranger, who gets no answer.
func (w *Web) knock(id string) string {
	c := w.app.Cfg()
	for _, l := range c.WebLinks {
		if l.ID == id && time.Now().Before(l.Until) && l.Tries < linkTries {
			if s, err := unseal(l.Secret); err == nil {
				return knockOf([]byte(s))
			}
		}
	}
	for _, d := range c.WebDevices {
		for _, k := range d.Keys {
			if k.ID == id {
				return k.Knock
			}
		}
	}
	return ""
}

func (w *Web) guestLink(id string) bool {
	return slices.ContainsFunc(w.app.Cfg().WebLinks, func(l WebLink) bool { return l.ID == id && l.Guest })
}

// hello is how a phone proves who it is, right after the encrypted channel opens.
type hello struct {
	ID  string `json:"id"`            // the link's or the key's
	Pub []byte `json:"pub,omitempty"` // entering with a link: the phone's new key
	MAC []byte `json:"mac,omitempty"` // entering with a link: proof of its secret
	Sig []byte `json:"sig"`           // the phone's key over transcript
	// Kind is what the page runs on, to name the owner's device.
	Kind string `json:"kind,omitempty"`
}

// transcript ties the proof to this one connection: a fresh challenge and both ends' certificates, so it can't be
// replayed or relayed.
func transcript(challenge []byte, pcFP, phoneFP [32]byte, pub []byte) []byte {
	h := sha256.Sum256(pub)
	return slices.Concat([]byte("PRO2SIR web 1\x00"), challenge, pcFP[:], phoneFP[:], h[:])
}

var errRefused = errors.New("este link não vale mais: peça outro para o dono do PC")

func verify(pub, msg, sig []byte) bool {
	k, err := x509.ParsePKIXPublicKey(pub)
	p, ok := k.(*ecdsa.PublicKey)
	if err != nil || !ok || p.Curve.Params().BitSize != 256 || len(sig) != 64 {
		return false
	}
	h := sha256.Sum256(msg)
	return ecdsa.Verify(p, h[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

// enter checks a hello. For a link it consumes it and registers the phone.
func (w *Web) enter(h hello, challenge []byte, pcFP, phoneFP [32]byte) (d WebDevice, err error) {
	c := w.app.Cfg()
	for _, d := range c.WebDevices {
		for _, k := range d.Keys {
			if k.ID == h.ID {
				if !verify(k.Pub, transcript(challenge, pcFP, phoneFP, k.Pub), h.Sig) {
					return WebDevice{}, errRefused
				}
				return d, nil
			}
		}
	}
	msg := transcript(challenge, pcFP, phoneFP, h.Pub)
	var link WebLink
	var again []byte
	err = w.app.update(func(c *Config) { // one at a time: two phones with the same link can't both get in
		links := slices.Clone(c.WebLinks)
		i := slices.IndexFunc(links, func(l WebLink) bool { return l.ID == h.ID })
		if i < 0 || time.Now().After(links[i].Until) || links[i].Tries >= linkTries {
			return
		}
		secret, err := unseal(links[i].Secret)
		if err != nil || !hmac.Equal(h.MAC, derive([]byte(secret), "enter"+string(msg))) || !verify(h.Pub, msg, h.Sig) {
			links[i].Tries++
		} else {
			link, again = links[i], derive([]byte(secret), "again")
			links = slices.Delete(links, i, i+1)
		}
		c.WebLinks = links
	})
	if err != nil {
		return d, err
	}
	if link.ID == "" {
		return d, errRefused
	}
	// The phone works both out too, and saves them before it says hello: a page closed halfway doesn't waste the link.
	name := sha256.Sum256(h.Pub)
	k := WebKey{ID: hex.EncodeToString(name[:8]), Pub: bytes.Clone(h.Pub), Knock: base64.RawStdEncoding.EncodeToString(again)}
	if link.Device != "" {
		err = w.app.update(func(c *Config) {
			c.WebDevices = slices.Clone(c.WebDevices)
			for i := range c.WebDevices {
				if x := &c.WebDevices[i]; x.ID == link.Device {
					// the browser's, and the last three icons': one added again must not cut off the one in use
					x.Keys = append(slices.Clone(x.Keys[:1]), append(slices.Clone(x.Keys[max(1, len(x.Keys)-2):]), k)...)
					d = *x
				}
			}
		})
		if err == nil && d.ID == "" {
			err = errRefused
		}
		return d, err
	}
	if !link.Guest && link.Name != thisPC && (h.Kind == "Android" || h.Kind == "iPad" || h.Kind == "computador") {
		link.Name = h.Kind
	}
	d = WebDevice{ID: hex.EncodeToString(randomBytes(8)), Name: link.Name, Guest: link.Guest, Keys: []WebKey{k}}
	if err := w.register(&d); err != nil { // give the link back: the phone did nothing wrong
		w.app.update(func(c *Config) { c.WebLinks = append(slices.Clone(c.WebLinks), link) })
		return d, err
	}
	return d, w.app.update(func(c *Config) { c.WebDevices = append(slices.Clone(c.WebDevices), d) })
}

// ForgetDevice removes a phone, by its ID or its UUID in the streaming service, and cuts it off right now.
func (w *Web) ForgetDevice(id string) (found bool, err error) {
	var gone *WebDevice
	err = w.app.update(func(c *Config) {
		c.WebDevices = slices.DeleteFunc(slices.Clone(c.WebDevices), func(d WebDevice) bool {
			if id == "" || (d.ID != id && d.UUID != id) {
				return false
			}
			gone = &d
			return true
		})
		if gone != nil {
			c.WebLinks = slices.DeleteFunc(slices.Clone(c.WebLinks), func(l WebLink) bool { return l.Device == gone.ID })
		}
	})
	if gone == nil || err != nil {
		return false, err
	}
	w.drop(gone.ID, nil)
	if gone.UUID == "" {
		return true, nil
	}
	s, err := w.app.client()
	if err != nil {
		return true, err
	}
	return true, s.RemoveGuest(gone.UUID)
}

// State is what the window shows; no secrets in it.
func (w *Web) State() map[string]any {
	type link struct {
		ID    string    `json:"id"`
		Name  string    `json:"name"`
		Guest bool      `json:"guest"`
		Until time.Time `json:"until"`
	}
	type device struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Guest bool   `json:"guest"`
		On    bool   `json:"on"`
	}
	links, devices := []link{}, []device{}
	c := w.app.Cfg()
	for _, l := range c.WebLinks {
		if l.Device == "" && time.Now().Before(l.Until) {
			links = append(links, link{l.ID, l.Name, l.Guest, l.Until})
		}
	}
	for _, d := range c.WebDevices {
		devices = append(devices, device{d.ID, d.Name, d.Guest, w.connected(d.ID)})
	}
	return map[string]any{"links": links, "devices": devices, "away": !c.WebHomeOnly}
}

// webAddrs is where the phone looks for this PC: the home network first.
func webAddrs() []string {
	ip, _ := localIP()
	return inviteAddrs(ip, currentRemote())
}
