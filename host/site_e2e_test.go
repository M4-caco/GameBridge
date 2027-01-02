//go:build e2e

package main

import (
	"bytes"
	"cmp"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4/pkg/media/oggreader"
)

// TestSiteWithTestPicture serves the page and a made-up game (an H.264 file) to try browsers without a PC with games:
// PRO2SIR_PICTURE=test.h264 go test -tags e2e -run TestPicture. It prints the link and runs until the file "stop" exists.
func TestSiteWithTestPicture(t *testing.T) {
	file := os.Getenv("PRO2SIR_PICTURE")
	if file == "" {
		t.Skip("PRO2SIR_PICTURE not set")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	seal, unseal = plain, plain
	dir := os.Getenv("PRO2SIR_OUT")
	page := "http://localhost:8099/"
	if ip := os.Getenv("PRO2SIR_INTERNET"); ip != "" { // see TestInternet
		relays, stunServers, page = []string{"ws://" + ip + ":8098"}, testStun(ip), "http://"+ip+":8099/"
	}
	app, _ := NewApp(filepath.Join(t.TempDir(), "config.json"))
	w := NewWeb(app)
	defer w.Close()
	w.addrs = func() []string { return testAddrs() }
	w.register = func(d *WebDevice) error { return nil }
	w.library = func(WebDevice) ([]webGame, error) {
		out := []webGame{}
		for i, name := range []string{"Jogo de Teste", "Outro Jogo", "Vale das Sombras", "Corrida Neon", "Reino Partido", "Estrela Perdida"} {
			pic := filepath.Join(dir, fmt.Sprint(i, ".jpg")) // made-up covers and wide pictures, if there are any
			if b, err := os.ReadFile(filepath.Join(dir, fmt.Sprint(i, "-hero.jpg"))); err == nil {
				os.MkdirAll(filepath.Dir(artPath(app.path, "hero", name)), 0o700)
				if !fileExists(artPath(app.path, "hero", name)) { // its date tells the phone to ask again
					os.WriteFile(artPath(app.path, "hero", name), b, 0o600)
				}
			}
			out = append(out, webGame{ID: fmt.Sprint(i + 1), Name: name, Open: i == 1, Close: i == 1, Cover: fileExists(pic), image: pic})
		}
		return out, nil
	}
	first := 0
	w.open = func(d WebDevice, p playRequest, s *webSession) (webStream, error) {
		time.Sleep(1500 * time.Millisecond) // as a game takes to open
		f, raw := &fakeStream{stop: make(chan bool)}, raw
		first = cmp.Or(first, p.Kbps)
		for _, kbps := range []int{1000, 2200, 4500} { // the same picture, lighter, if there are such files
			if b, err := os.ReadFile(fmt.Sprint(file, "-", kbps)); err == nil && p.Kbps < first && (kbps <= p.Kbps || kbps == 1000) {
				raw = b
			}
		}
		go f.run(raw, p, s)
		return f, nil
	}
	http.Handle("/", http.FileServer(http.Dir("../site")))
	if diag := os.Getenv("PRO2SIR_DIAG"); diag != "" { // a script that reports how the page is doing, only in tests
		http.HandleFunc("/app.js", func(w http.ResponseWriter, r *http.Request) {
			a, _ := os.ReadFile("../site/app.js")
			b, _ := os.ReadFile(diag)
			w.Header().Set("Content-Type", "text/javascript")
			w.Write(append(a, b...))
		})
		http.HandleFunc("/diag", func(w http.ResponseWriter, r *http.Request) {
			b := make([]byte, 4096)
			n, _ := r.Body.Read(b)
			log.Printf("PAGE %s", b[:n])
		})
	}
	go http.ListenAndServe("127.0.0.1:8099", nil)
	_, url, err := w.openLink(WebLink{Name: "iPhone"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	url = strings.Replace(url, siteURL, page, 1)
	os.WriteFile(filepath.Join(dir, "link"), []byte(url), 0o600)
	fmt.Println(url)
	for i := 0; i < 1800; i++ {
		if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
}

// TestInternet stands for the internet between two separate networks (testdata/nat.sh): a relay, a STUN server and the
// page, changed to use them. PRO2SIR_INTERNET is this machine's address there.
func TestInternet(t *testing.T) {
	ip := os.Getenv("PRO2SIR_INTERNET")
	if ip == "" {
		t.Skip("PRO2SIR_INTERNET not set")
	}
	go http.ListenAndServe(ip+":8098", testRelay())
	files := http.FileServer(http.Dir("../site"))
	go http.ListenAndServe(ip+":8099", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name := strings.TrimPrefix(r.URL.Path, "/"); name == "" || name == "relay.js" {
			b, _ := os.ReadFile(filepath.Join("../site", cmp.Or(name, "index.html")))
			for _, u := range relays {
				b = bytes.ReplaceAll(b, []byte(u), []byte("ws://"+ip+":8098"))
			}
			for i, u := range stunServers {
				b = bytes.ReplaceAll(b, []byte(u), []byte(testStun(ip)[i]))
			}
			w.Header().Set("Content-Type", map[bool]string{true: "text/html", false: "text/javascript"}[name == ""])
			w.Write(b)
			return
		}
		files.ServeHTTP(w, r)
	}))
	c, err := net.ListenPacket("udp", ":3478")
	if err != nil {
		t.Fatal(err)
	}
	for b := make([]byte, 1500); ; {
		n, from, err := c.ReadFrom(b)
		if err != nil {
			t.Fatal(err)
		}
		m := &stun.Message{Raw: bytes.Clone(b[:n])}
		if a := from.(*net.UDPAddr); m.Decode() == nil {
			c.WriteTo(stun.MustBuild(m, stun.BindingSuccess, &stun.XORMappedAddress{IP: a.IP, Port: a.Port}).Raw, from)
		}
	}
}

// testStun is the test internet's STUN server by IPv4 and by IPv6.
func testStun(ip string) []string {
	return []string{"stun:" + ip + ":3478", "stun:[2001:db8:ff::1]:3478"}
}

// testAddrs is this machine as another device would reach it: Safari doesn't try 127.0.0.1.
func testAddrs() []string {
	return []string{firstIP(net.InterfaceAddrs, func(ip net.IP) bool { return ip.To4() != nil && !ip.IsLoopback() })}
}

func plain(s string) (string, error) { return s, nil }

type fakeStream struct {
	stop chan bool
	pads int
	key  atomic.Bool // a whole picture was asked for: the file starts with one
}

func (f *fakeStream) Pad(p padState) {
	if f.pads++; f.pads%50 == 1 {
		log.Printf("pads %d %+v", f.pads, p)
	}
}
func (f *fakeStream) Release()      {}
func (f *fakeStream) NeedKeyframe() { log.Print("keyframe asked"); f.key.Store(true) }
func (f *fakeStream) Stop()         { close(f.stop) }

func (f *fakeStream) run(raw []byte, p playRequest, s *webSession) {
	log.Printf("play %+v", p)
	write := s.videoWriter()
	aud := []byte{0, 0, 0, 1, 9}
	pics := bytes.Split(raw, aud)[1:]
	tick := time.NewTicker(time.Second / 60)
	defer tick.Stop()
	start, holds := time.Now(), []int{}
	go f.tone(os.Getenv("PRO2SIR_TONE"), s)
	for i := 0; ; i++ {
		// as when the game's window moves on a real PC: the picture stops for a while and comes back
		if at := time.Since(start); os.Getenv("PRO2SIR_HOLD") != "" && (at > 4*time.Second && len(holds) == 0 || at > 14*time.Second && len(holds) == 1) {
			holds = append(holds, i)
			s.send(map[string]any{"t": "hold", "on": true})
			time.Sleep(3 * time.Second)
			s.send(map[string]any{"t": "hold", "on": false})
			f.key.Store(true)
		}
		if f.key.Swap(false) {
			i = 0
		}
		select {
		case <-f.stop:
			return
		case <-tick.C:
			write(append(bytes.Clone(aud), pics[i%len(pics)]...), uint32(time.Since(start).Seconds()*90000))
		}
	}
}

// tone plays an Ogg/Opus file over and over.
func (f *fakeStream) tone(file string, s *webSession) {
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	for {
		r, _, err := oggreader.NewWith(bytes.NewReader(b))
		if err != nil {
			log.Print(err)
			return
		}
		for {
			page, h, err := r.ParseNextPage()
			if err != nil {
				break
			}
			if bytes.HasPrefix(page, []byte("OpusTags")) || h.GranulePosition == 0 {
				continue
			}
			select {
			case <-f.stop:
				return
			case <-time.After(20 * time.Millisecond):
				s.writeAudio(page, 20*time.Millisecond)
			}
		}
	}
}
