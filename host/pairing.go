package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"html"
	"math/big"
	"net"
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

// pairLink is what the QR code holds; the GameBridge Android app opens it (PairLinkActivity).
func pairLink(ip, pin string) string {
	q := url.Values{"host": {ip}, "port": {"47989"}, "pin": {pin}}
	return "gamebridge://pair?" + q.Encode()
}

// writePairingPage renders the QR as a local HTML page and returns its path.
func writePairingPage(link, pin, ip string) (string, error) {
	png, err := qrcode.Encode(link, qrcode.Medium, 360)
	if err != nil {
		return "", err
	}
	page := fmt.Sprintf(`<!doctype html><meta charset="utf-8"><title>GameBridge - Conectar celular</title>
<style>body{font-family:Segoe UI,sans-serif;background:#0f172a;color:#e2e8f0;display:grid;place-items:center;min-height:100vh;margin:0}
main{background:#1e293b;padding:32px 40px;border-radius:16px;text-align:center;max-width:440px}
img{background:#fff;padding:12px;border-radius:12px}h1{margin:0 0 8px;font-size:22px}p{color:#94a3b8;line-height:1.5}
b{color:#4ade80;font-size:20px;letter-spacing:4px}</style>
<main><h1>Conectar celular ao GameBridge</h1>
<img src="data:image/png;base64,%s" width="360" height="360" alt="QR code de pareamento">
<p>No app <b style="font-size:inherit;letter-spacing:0">GameBridge</b>, toque no botão de QR code (laranja) e aponte para este código.<br>A câmera do celular também funciona: toque no link que aparecer.</p>
<p>PC: %s · PIN <b>%s</b><br>Este código vale por 2 minutos.</p></main>`,
		base64.StdEncoding.EncodeToString(png), html.EscapeString(ip), pin)
	p := filepath.Join(os.TempDir(), "gamebridge-pareamento.html")
	return p, os.WriteFile(p, []byte(page), 0o600)
}

type pendingPairing struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
}

func (s *Sunshine) PendingPairings() ([]pendingPairing, error) {
	var r struct {
		Pairings []pendingPairing `json:"pairings"`
	}
	return r.Pairings, s.do("GET", "/api/pin", nil, &r)
}

// ApprovePairings feeds our PIN to every pairing request that shows up until the deadline.
// Safe against other devices on the LAN: Sunshine's pairing verifies the PIN cryptographically,
// so a client that does not know this PIN still fails.
func (s *Sunshine) ApprovePairings(pin string, until time.Time, every time.Duration) (approved []string, err error) {
	tried := map[string]bool{}
	for time.Now().Before(until) {
		list, err := s.PendingPairings()
		if err != nil {
			return approved, err
		}
		for _, p := range list {
			if tried[p.ID] {
				continue
			}
			tried[p.ID] = true
			body := map[string]any{"pairing_id": p.ID, "pin": pin, "name": "GameBridge " + p.Name}
			if err := s.do("POST", "/api/pin", body, nil); err == nil {
				approved = append(approved, p.Name)
				// shortcut: stops at the first accepted request; if another device raced in first, just generate a new QR.
				return approved, nil // one phone per QR code
			}
		}
		time.Sleep(every)
	}
	return approved, nil
}

// startPairing shows the QR page and approves the phone in Sunshine; status receives progress text.
func startPairing(c Config, status func(string)) error {
	pass, err := unprotect(c.SunshinePassword)
	if err != nil {
		return err
	}
	s, err := NewSunshine(c.SunshineURL, c.SunshineUser, pass)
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
	page, err := writePairingPage(pairLink(ip, pin), pin, ip)
	if err != nil {
		return err
	}
	openURL(page)
	status("aguardando o celular ler o QR code…")
	got, err := s.ApprovePairings(pin, time.Now().Add(2*time.Minute), 500*time.Millisecond)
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
