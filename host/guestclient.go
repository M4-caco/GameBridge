package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The other PC's side of library sharing. Moonlight (portable, in PRO2SIR's own folder) pairs and streams;
// everything else (finding the PC, checking the pairing, listing games) talks to that PC directly.

func moonlightDir() string { return filepath.Join(installDir(), "Moonlight") }
func moonlightExe() string { return filepath.Join(moonlightDir(), "Moonlight.exe") }
func moonlightReady() bool { return fileExists(moonlightExe()) }

// guestStep is what is happening now, for the window's progress text.
var guestStep atomic.Value

func setStep(s string) { guestStep.Store(s) }
func step() string     { s, _ := guestStep.Load().(string); return s }

type progressReader struct {
	r          io.Reader
	got, total int64
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.got += int64(n)
	if p.total > 0 {
		setStep(fmt.Sprintf("Baixando o que falta… %d%% de %d MB", p.got*100/p.total, p.total>>20))
	}
	return n, err
}

// ensureMoonlight downloads the latest portable Moonlight from its GitHub releases when it isn't there yet.
func ensureMoonlight() error {
	if moonlightReady() {
		return nil
	}
	setStep("Baixando o que falta…")
	cl := &http.Client{Timeout: 15 * time.Minute}
	// the "latest" page redirects to .../tag/v6.1.0; unlike GitHub's API it has no hourly limit per address
	const releases = "https://github.com/moonlight-stream/moonlight-qt/releases/"
	resp, err := cl.Head(releases + "latest")
	if err != nil {
		return fmt.Errorf("sem internet para baixar o que falta: %w", err)
	}
	resp.Body.Close()
	tag := path.Base(resp.Request.URL.Path)
	if !strings.HasPrefix(tag, "v") {
		return errors.New("o download não está disponível agora; tente de novo em alguns minutos")
	}
	resp, err = cl.Get(releases + "download/" + tag + "/MoonlightPortable-x64-" + tag[1:] + ".zip")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(&progressReader{r: resp.Body, total: resp.ContentLength})
	if err != nil {
		return fmt.Errorf("o download parou no meio: %w", err)
	}
	setStep("Instalando o que falta…")
	tmp := moonlightDir() + ".new" // so an interrupted install never looks finished
	os.RemoveAll(tmp)
	if err := unzipTo(data, tmp); err != nil {
		return err
	}
	os.RemoveAll(moonlightDir())
	return os.Rename(tmp, moonlightDir())
}

func unzipTo(data []byte, dir string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		dst := filepath.Join(dir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(dst, filepath.Clean(dir)+string(os.PathSeparator)) {
			continue // no paths escaping the folder
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(dst, 0o755)
			continue
		}
		os.MkdirAll(filepath.Dir(dst), 0o755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(dst)
		if err == nil {
			_, err = io.Copy(out, rc)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
		}
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

const hostHTTPPort, hostHTTPSPort = "47989", "47984"

type hostInfo struct {
	Name   string `xml:"hostname"`
	Paired string `xml:"PairStatus"`
}

func getXML(cl *http.Client, url string, out any) error {
	resp, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return xml.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

// findHost returns the first address that answers, and that PC's name.
func findHost(addrs []string) (addr, name string) {
	cl := &http.Client{Timeout: 5 * time.Second}
	for _, a := range addrs {
		var i hostInfo
		if getXML(cl, "http://"+net.JoinHostPort(a, hostHTTPPort)+"/serverinfo", &i) == nil && i.Name != "" {
			return a, i.Name
		}
	}
	return "", ""
}

func moonlightIni() string {
	return filepath.Join(moonlightDir(), "Moonlight Game Streaming Project", "Moonlight.ini")
}

// uidLine is where Moonlight keeps this PC's own uniqueid.
var uidLine = regexp.MustCompile(`(?m)^uniqueid="?([0-9A-Fa-f]+)"?\s*$`)

// iniBytes reads the QByteArray values of a key (in any section or array) from Moonlight's settings file.
func iniBytes(ini, key string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`(?m)^(?:.*\\)?`+key+`="?@ByteArray\((.*?)\)"?\s*$`).FindAllStringSubmatch(ini, -1) {
		out = append(out, strings.ReplaceAll(m[1], `\n`, "\n"))
	}
	return out
}

// guestHTTP is an HTTPS client that identifies as this PC's Moonlight and only accepts PCs it has paired with.
func guestHTTP() (*http.Client, error) {
	b, err := os.ReadFile(moonlightIni())
	if err != nil {
		return nil, err
	}
	certs, keys := iniBytes(string(b), "certificate"), iniBytes(string(b), "key")
	if len(certs) == 0 || len(keys) == 0 {
		return nil, errors.New("sem identidade ainda")
	}
	me, err := tls.X509KeyPair([]byte(certs[0]), []byte(keys[0]))
	if err != nil {
		return nil, err
	}
	known := iniBytes(string(b), "srvcert")
	return &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &me, nil },
		InsecureSkipVerify:   true, // self-signed by design: checked against the pinned certificates below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			for _, k := range known {
				if p, _ := pem.Decode([]byte(k)); p != nil && len(raw) > 0 && bytes.Equal(p.Bytes, raw[0]) {
					return nil
				}
			}
			return errors.New("PC desconhecido")
		},
	}}}, nil
}

func guestPaired(addr string) bool { return pairedErr(addr) == nil }

// pairedErr is nil when the PC at addr accepts this one, else why not.
func pairedErr(addr string) error {
	cl, err := guestHTTP()
	if err != nil {
		return err
	}
	var i hostInfo // the service only says "paired" when asked with an id (any)
	if err := getXML(cl, "https://"+net.JoinHostPort(addr, hostHTTPSPort)+"/serverinfo?uniqueid="+sharedUID, &i); err != nil {
		return err
	}
	if i.Paired != "1" {
		return errors.New("não pareado")
	}
	return nil
}

// moonlightHost is an address as Moonlight matches it: with the port, and IPv6 in brackets.
func moonlightHost(addr string) string { return net.JoinHostPort(addr, hostHTTPPort) }

// syncBuffer collects a program's output while it is still running.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// pairWith pairs with the PC at addr. It tries again because the service sometimes refuses the right PIN, and
// then still remembers that failed attempt on the next one.
func pairWith(addr, pin string) (err error) {
	for try := 1; try <= 4; try++ {
		if err = pairOnce(addr, pin); err == nil {
			return nil
		}
		log.Printf("pareamento, tentativa %d: %v", try, err)
	}
	return errors.New("o pareamento não terminou: peça um código novo (vale 10 minutos) e tente de novo")
}

// pairOnce runs Moonlight's pairing without a window and closes it as soon as the other PC confirms, so its own
// "paired, click OK" message never needs a click.
func pairOnce(addr, pin string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	clearPairing(addr, sharedUID)
	if ini, err := os.ReadFile(moonlightIni()); err == nil {
		if m := uidLine.FindSubmatch(ini); m != nil {
			clearPairing(addr, string(m[1]))
		}
	}
	cmd := exec.CommandContext(ctx, moonlightExe(), "pair", moonlightHost(addr), "--pin", pin)
	cmd.Dir = moonlightDir() // portable.dat there keeps its settings in that folder
	var out syncBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	defer func() { cancel(); <-exited }()
	for {
		if guestPaired(addr) {
			time.Sleep(time.Second) // let it finish writing its settings
			return nil
		}
		if _, why, failed := strings.Cut(out.String(), "Qt Critical: "); failed {
			why, _, _ = strings.Cut(why, "\n")
			return errors.New(strings.TrimSpace(why))
		}
		select {
		case <-exited:
			if guestPaired(addr) {
				return nil
			}
			return errors.New("sem resposta")
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// GuestConnect does everything from a pasted code: downloads what is missing, finds the PC and pairs with it.
func (a *App) GuestConnect(code string) (string, error) {
	defer setStep("")
	inv, err := decodeInvite(code)
	if err != nil {
		return "", err
	}
	if err := ensureMoonlight(); err != nil {
		return "", err
	}
	setStep("Procurando o outro PC…")
	addr, name := findHost(inv.Addrs)
	if addr == "" {
		return "", errors.New("não consegui chegar ao outro PC. Ele precisa estar ligado com o PRO2SIR aberto. Se vocês estão em casas diferentes, veja no PC dos jogos a página Celular → Jogar fora de casa")
	}
	if !guestPaired(addr) {
		setStep("Pareando com " + name + "…")
		if err := pairWith(addr, inv.Pin); err != nil {
			return "", err
		}
	}
	return name, a.update(func(c *Config) { c.GuestAddrs, c.GuestHostName = inv.Addrs, name })
}

var errGuestOffline = errors.New("o outro PC não respondeu agora. Ele precisa estar ligado com o PRO2SIR aberto; se o endereço dele mudou, peça um código novo")

func (a *App) GuestGames() ([]string, error) {
	addr, _ := findHost(a.Cfg().GuestAddrs)
	if addr == "" {
		return nil, errGuestOffline
	}
	cl, err := guestHTTP()
	if err != nil {
		return nil, err
	}
	var list struct {
		Status int `xml:"status_code,attr"`
		Apps   []struct {
			Title string `xml:"AppTitle"`
		} `xml:"App"`
	}
	if err := getXML(cl, "https://"+net.JoinHostPort(addr, hostHTTPSPort)+"/applist", &list); err != nil || list.Status != http.StatusOK {
		return nil, errors.New("o outro PC não reconheceu este: peça um código novo")
	}
	names := []string{}
	for _, g := range list.Apps {
		switch strings.ToLower(g.Title) {
		case "", "desktop", "virtual display", "virtual desktop", "steam big picture": // games only
		default:
			names = append(names, g.Title)
		}
	}
	return names, nil
}

// GuestPlay opens the game full screen; it runs on the other PC's graphics card.
func (a *App) GuestPlay(game string) error {
	addr, _ := findHost(a.Cfg().GuestAddrs)
	if addr == "" {
		return errGuestOffline
	}
	if err := ensureMoonlight(); err != nil {
		return err
	}
	cmd := exec.Command(moonlightExe(), "stream", moonlightHost(addr), game, "--display-mode", "fullscreen")
	cmd.Dir = moonlightDir()
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	go brandProcess(uint32(cmd.Process.Pid), game, done)
	return nil
}
