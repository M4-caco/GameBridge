package main

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"golang.org/x/net/websocket"
)

// testRelay passes messages on by topic, as a Nostr relay does.
func testRelay() http.Handler {
	type client struct {
		ws     *websocket.Conn
		topics []string
	}
	var mu sync.Mutex
	clients := map[*client]bool{}
	return websocket.Server{Handler: func(ws *websocket.Conn) {
		me := &client{ws: ws}
		mu.Lock()
		clients[me] = true
		mu.Unlock()
		defer func() { mu.Lock(); delete(clients, me); mu.Unlock() }()
		for {
			var m []json.RawMessage
			if websocket.JSON.Receive(ws, &m) != nil || len(m) < 2 {
				return
			}
			mu.Lock()
			switch string(m[0]) {
			case `"REQ"`:
				var f struct {
					X []string `json:"#x"`
				}
				json.Unmarshal(m[2], &f)
				me.topics = f.X
				websocket.JSON.Send(ws, []any{"EOSE", m[1]})
			case `"EVENT"`:
				var e relayEvent
				json.Unmarshal(m[1], &e)
				for c := range clients {
					if slices.Contains(c.topics, e.Tags[0][1]) {
						websocket.JSON.Send(c.ws, []any{"EVENT", "p", m[1]})
					}
				}
			}
			mu.Unlock()
		}
	}}
}

func TestSchnorr(t *testing.T) { // BIP 340's own test vectors
	for _, v := range [][5]string{
		{"0000000000000000000000000000000000000000000000000000000000000003", "f9308a019258c31049344f85f89d5229b531c845836f99b08601f113bce036f9",
			strings.Repeat("0", 64), strings.Repeat("0", 64),
			"e907831f80848d1069a5371b402410364bdf1c5f8307b0084c55f1ce2dca821525f66a4a85ea8b71e482a74f382d2ce5ebeee8fdb2172f477df4900d310536c0"},
		{"b7e151628aed2a6abf7158809cf4f3c762e7160f38b4da56a784d9045190cfef", "dff1d77f2a671c5f36183726db2341be58feae1da2deced843240f7b502ba659",
			"0000000000000000000000000000000000000000000000000000000000000001", "243f6a8885a308d313198a2e03707344a4093822299f31d0082efa98ec4e6c89",
			"6896bd60eeae296db48a229ff71dfe071bde413e6d43f917dc8dcf8c78de33418906d11ac976abccb20b091292bff4ea897efcb639ea871cfa95f6de339e4b0a"},
	} {
		b := func(i int) []byte { x, _ := hex.DecodeString(v[i]); return x }
		if pub, sig := schnorr(b(0), b(3), b(2)); hex.EncodeToString(pub) != v[1] || hex.EncodeToString(sig) != v[4] {
			t.Fatalf("pub %x sig %x", pub, sig)
		}
	}
}

// TestRendezvous connects a phone that knows no address of the PC, and tries what a hostile relay could do.
func TestRendezvous(t *testing.T) {
	w := newTestWeb(t)
	srv := httptest.NewServer(testRelay())
	defer srv.Close()
	relays, stunServers = []string{"ws" + strings.TrimPrefix(srv.URL, "http")}, nil
	p := newPhone(t, link(t, w, WebLink{Name: "iPhone"}, time.Hour))
	id, knock := idOf(p.secret), knockOf(p.secret)

	pc, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
	defer pc.Close()
	yes, zero := true, uint16(0)
	ctl, _ := pc.CreateDataChannel("control", &webrtc.DataChannelInit{Negotiated: &yes, ID: &zero})
	challenge := make(chan string, 1)
	ctl.OnMessage(func(m webrtc.DataChannelMessage) { challenge <- string(m.Data) })
	o, _ := pc.CreateOffer(nil)
	done := webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(o)
	<-done

	ws, err := websocket.Dial(relays[0], "", "http://localhost/")
	if err != nil {
		t.Fatal(err)
	}
	s := newSealer(id, knock)
	websocket.JSON.Send(ws, []any{"REQ", "p", map[string]any{"#x": []string{s.out}}})
	send := func(s *sealer, topic, content string) {
		websocket.JSON.Send(ws, []any{"EVENT", newRelayEvent(topic, content)})
	}
	next := func(d time.Duration) (m relayMsg, ok bool) {
		ws.SetReadDeadline(time.Now().Add(d))
		for {
			var in []json.RawMessage
			if websocket.JSON.Receive(ws, &in) != nil {
				return m, false
			}
			if string(in[0]) != `"EVENT"` {
				continue
			}
			var e relayEvent
			json.Unmarshal(in[2], &e)
			if m, err := s.open(s.out, e.Content); err == nil {
				return m, true
			}
		}
	}
	for i := 0; ; i++ { // until the PC is on the relay
		w.relays.mu.Lock()
		n := len(w.relays.conns)
		w.relays.mu.Unlock()
		if n == 1 {
			break
		}
		if i == 100 {
			t.Fatal("the PC never came to the relay")
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)

	offer := relayMsg{ID: "1", At: time.Now().UnixMilli(), SDP: pc.LocalDescription().SDP}
	other := newSealer(id, "guess")
	send(s, s.in, other.seal(s.in, offer)) // wrong key
	good := s.seal(s.in, offer)
	send(s, s.in, "AAAA"+good[4:])      // changed on the way
	send(s, s.in, s.seal(s.out, offer)) // meant for the other direction
	old := offer
	old.At -= (relaySkew + time.Minute).Milliseconds()
	send(s, s.in, s.seal(s.in, old)) // recorded earlier
	send(s, s.in, good)
	send(s, s.in, good) // twice: another relay's copy, or a replay
	if m, ok := next(5 * time.Second); !ok || !m.Hi || m.ID != "1" {
		t.Fatalf("no sign of the PC: %+v", m)
	}
	m, ok := next(5 * time.Second)
	if !ok || m.SDP == "" {
		t.Fatalf("no answer: %+v", m)
	}
	fp, _ := w.fingerprint()
	if !strings.Contains(strings.ReplaceAll(strings.ToLower(m.SDP), ":", ""), hex.EncodeToString(fp[:])) {
		t.Fatal("the answer lacks the certificate the link announces")
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: m.SDP}); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-challenge:
		if !strings.Contains(c, `"challenge"`) {
			t.Fatal(c)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the connection never opened")
	}
	w.mu.Lock()
	n := len(w.sessions)
	w.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d connections for one good offer", n)
	}
	if m, ok := next(300 * time.Millisecond); ok {
		t.Fatalf("answered again: %+v", m)
	}
	before := len(w.relays.sealers())
	link(t, w, WebLink{Guest: true, Name: "Ana"}, time.Hour)
	if n := len(w.relays.sealers()); n != before+1 {
		t.Fatalf("a new link must be heard at once: %d, were %d", n, before)
	}
	w.app.update(func(c *Config) { c.WebHomeOnly = true })
	if len(w.relays.sealers()) != 0 {
		t.Fatal("still listening after the owner turned it off")
	}
}

// The page must know the PC's relays, and its CSP must let it reach them and nothing else.
func TestSameRelaysOnThePage(t *testing.T) {
	js, _ := os.ReadFile("../site/relay.js")
	page, _ := os.ReadFile("../site/index.html")
	if !strings.Contains(string(js), `["`+strings.Join(relays, `", "`)+`"]`) || !strings.Contains(string(page), "connect-src 'self' "+strings.Join(relays, " ")+";") {
		t.Fatal("relays differ between rendezvous.go, relay.js and index.html")
	}
}
