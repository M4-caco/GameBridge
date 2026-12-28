//go:build e2e

package main

import (
	"bytes"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	app, _ := NewApp(filepath.Join(t.TempDir(), "config.json"))
	w := NewWeb(app)
	defer w.Close()
	w.addrs = func() []string { return testAddrs() }
	w.register = func(d *WebDevice) error { return nil }
	w.library = func(WebDevice) ([]webGame, error) {
		return []webGame{{ID: "1", Name: "Jogo de Teste"}, {ID: "2", Name: "Outro Jogo"}}, nil
	}
	w.open = func(d WebDevice, p playRequest, s *webSession) (webStream, error) {
		f := &fakeStream{stop: make(chan bool)}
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
	url = strings.Replace(url, siteURL, "http://localhost:8099/", 1)
	os.WriteFile(filepath.Join(dir, "link"), []byte(url), 0o600)
	fmt.Println(url)
	for i := 0; i < 1800; i++ {
		if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
}

// testAddrs is this machine as another device would reach it: Safari doesn't try 127.0.0.1.
func testAddrs() []string {
	return []string{firstIP(net.InterfaceAddrs, func(ip net.IP) bool { return ip.To4() != nil && !ip.IsLoopback() })}
}

func plain(s string) (string, error) { return s, nil }

type fakeStream struct {
	stop chan bool
	pads int
}

func (f *fakeStream) Pad(p padState) {
	if f.pads++; f.pads%50 == 1 {
		log.Printf("pads %d %+v", f.pads, p)
	}
}
func (f *fakeStream) Release()      {}
func (f *fakeStream) NeedKeyframe() { log.Print("keyframe asked") }
func (f *fakeStream) Stop()         { close(f.stop) }

func (f *fakeStream) run(raw []byte, p playRequest, s *webSession) {
	log.Printf("play %+v", p)
	write := s.videoWriter()
	aud := []byte{0, 0, 0, 1, 9}
	pics := bytes.Split(raw, aud)[1:]
	tick := time.NewTicker(time.Second / 60)
	defer tick.Stop()
	start := time.Now()
	go f.tone(os.Getenv("PRO2SIR_TONE"), s)
	for i := 0; ; i++ {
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
