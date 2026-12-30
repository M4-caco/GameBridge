package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// localIP returns the LAN IPv4 the phone should reach. Dialing UDP sends no packet; it only picks the route.
func localIP() (string, error) {
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		defer c.Close()
		if a := c.LocalAddr().(*net.UDPAddr).IP; a.IsPrivate() {
			return a.String(), nil
		}
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			return n.IP.String(), nil
		}
	}
	return "", fmt.Errorf("nenhum endereço de rede local encontrado; o PC está conectado ao roteador?")
}

func newPIN() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(10000))
	return fmt.Sprintf("%04d", n.Int64())
}

// pairLink is what the QR code holds; the PRO2SIR Android app opens it (PairLinkActivity). The gamebridge:// scheme stays: phones already know it.
func pairLink(ip, pin, metricsToken string) string {
	q := url.Values{"host": {ip}, "port": {"47989"}, "pin": {pin}, "mtok": {metricsToken}, "mport": {metricsPort}}
	return "gamebridge://pair?" + q.Encode()
}

// apkQR: where a phone without the app gets it, the same file the app updates itself from (GbUpdater.BASE), and its QR code.
func apkQR() (map[string]string, error) {
	link := updateBase + "PRO2SIR.apk"
	png, err := qrcode.Encode(link, qrcode.Medium, 256)
	return map[string]string{"url": link, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)}, err
}

// writePairingPage renders the QR as a local HTML page and returns its path.
func writePairingPage(link, pin, ip string) (string, error) {
	png, err := qrcode.Encode(link, qrcode.Medium, 360)
	if err != nil {
		return "", err
	}
	// Same tokens as ui/setup.html (chão, folha, texto, marca).
	page := fmt.Sprintf(`<!doctype html><meta charset="utf-8"><title>PRO2SIR · Conectar celular</title>
<style>body{font:14px/20px "Segoe UI Variable","Segoe UI",system-ui,sans-serif;background:#0E0F11;color:#F4F4F5;display:grid;place-items:center;min-height:100vh;margin:0}
main{background:#17181C;border:1px solid rgba(255,255,255,.08);padding:32px 40px;border-radius:28px;text-align:center;max-width:440px}
img{background:#fff;padding:12px;border-radius:14px}h1{margin:0 0 8px;font-size:22px;line-height:28px}p{color:#A1A1AA;font-size:15px;line-height:22px}
b{color:#F4F4F5}.pin{color:#FF6A00;font-size:20px;letter-spacing:4px}</style>
<main><h1>Conectar celular ao PRO2SIR</h1>
<img src="data:image/png;base64,%s" width="360" height="360" alt="QR code de pareamento">
<p>No app <b>PRO2SIR</b>, toque no botão de QR code e aponte para este código.<br>A câmera do celular também funciona: toque no link que aparecer.</p>
<p>PC: %s · PIN <b class="pin">%s</b><br>Este código vale por 2 minutos.</p></main>`,
		base64.StdEncoding.EncodeToString(png), html.EscapeString(ip), pin)
	p := filepath.Join(os.TempDir(), "pro2sir-pareamento.html")
	return p, os.WriteFile(p, []byte(page), 0o600)
}

// sendPIN gives the host the PIN of a device that is pairing; accepted=false: nobody is waiting with that PIN.
func (s *Sunshine) sendPIN(pin, name string) (accepted bool, err error) {
	var r struct {
		Status bool `json:"status"`
	}
	err = s.do("POST", "/api/pin", map[string]any{"pin": pin, "name": name}, &r)
	return r.Status, err
}

// sharedUID is the uniqueid that Moonlight on phones uses, the same on every one. On a PC it has its own since 6.2.0.
const sharedUID = "0123456789ABCDEF"

// clearPairing makes the host at addr forget a pairing that uid left halfway. It keeps that attempt and mixes it with
// the next one, which is then refused or even crashes the service.
func clearPairing(addr, uid string) {
	cl := http.Client{Timeout: 3 * time.Second}
	if resp, err := cl.Get("http://" + net.JoinHostPort(addr, hostHTTPPort) + "/pair?uniqueid=" + uid + "&clientpairingsecret=00"); err == nil {
		resp.Body.Close()
	}
}

// ApprovePairings offers our PIN to the host until a phone that started pairing with it is accepted.
// The host has no list of pending requests: POST /api/pin answers status=false while nobody is waiting.
// Safe against other devices on the LAN: pairing verifies the PIN cryptographically, so a client that
// does not know this PIN still fails. The service sometimes refuses the right PIN (seen in the real test), so an
// accepted PIN only counts once the new device is in its list; until then the PIN is offered again, at most
// maxAnswers times so nobody can keep guessing it.
func (s *Sunshine) ApprovePairings(pin, name string, until time.Time, every time.Duration, live func() bool) (approved []string, err error) {
	const maxAnswers = 5
	clearPairing("localhost", sharedUID)
	before, listErr := s.clientIDs()
	answers := 0
	for time.Now().Before(until) && live() { // live: false once a newer PIN replaced this one
		s.pinMu.Lock()
		accepted, err := s.sendPIN(pin, name)
		s.pinMu.Unlock()
		if err != nil && answers == 0 {
			return approved, err
		}
		if accepted { // after an answer, an error is the service restarting: keep offering
			if answers++; listErr != nil || s.newClient(before, s.acceptWait) {
				return []string{"celular"}, nil // one phone per QR code
			}
			if answers == maxAnswers {
				return nil, errors.New("o pareamento foi recusado várias vezes; gere um código novo")
			}
			log.Printf("pareamento recusado pelo serviço, tentativa %d", answers)
			continue
		}
		time.Sleep(every)
	}
	return approved, nil
}

func (s *Sunshine) clientIDs() (map[string]bool, error) {
	list, err := s.devices()
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, c := range list {
		ids[c.UUID] = true
	}
	return ids, nil
}

// newClient waits for a device that wasn't in before.
func (s *Sunshine) newClient(before map[string]bool, wait time.Duration) bool {
	for end := time.Now().Add(wait); ; time.Sleep(wait / 20) {
		now, _ := s.clientIDs()
		for id := range now {
			if !before[id] {
				return true
			}
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// startPairing shows the QR page and approves the phone in the host; status receives progress text.
func startPairing(c Config, status func(string)) error {
	s, err := clientFor(c)
	if err != nil {
		return err
	}
	if err := s.Ping(); err != nil {
		return err
	}
	ip, err := localIP()
	if err != nil {
		return err
	}
	pin := newPIN()
	page, err := writePairingPage(pairLink(ip, pin, c.MetricsToken), pin, ip)
	if err != nil {
		return err
	}
	openURL(page)
	status("aguardando o celular ler o QR code…")
	got, err := s.ApprovePairings(pin, "PRO2SIR", time.Now().Add(2*time.Minute), 500*time.Millisecond, func() bool { return true })
	os.Remove(page) // the PIN is single-use; don't leave it lying around
	switch {
	case err != nil:
		return err
	case len(got) == 0:
		status("QR code expirou sem nenhum celular")
	default:
		status("celular pareado: " + got[0])
	}
	return nil
}
