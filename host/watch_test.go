package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPlaying(t *testing.T) {
	on := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/clients/list":
			fmt.Fprintf(w, `{"status":true,"named_certs":[{"name":"Meu celular","uuid":"1","connected":true},{"name":"Convidado: Ana","uuid":"2","connected":%v}]}`, on)
		case "/api/apps":
			fmt.Fprint(w, `{"current_app":"B","apps":[{"name":"Outro","uuid":"A"},{"name":"Hogwarts Legacy","uuid":"B"}]}`)
		}
	}))
	defer srv.Close()
	s, err := NewSunshine(srv.URL, "u", "p")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := s.playing(); p != nil || err != nil {
		t.Fatalf("nobody but the owner is on: %+v %v", p, err)
	}
	on = true
	if p, err := s.playing(); err != nil || p == nil || *p != (Playing{"Ana", "Hogwarts Legacy"}) {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestWatchURL(t *testing.T) {
	w := newTestWeb(t)
	first, err := w.WatchURL()
	if err != nil {
		t.Fatal(err)
	}
	if l := w.app.Cfg().WebLinks; len(l) != 1 || l[0].Guest || l[0].Name != thisPC || len(first) < len(siteURL)+60 {
		t.Fatalf("%q %+v", first, l)
	}
	w.app.update(func(c *Config) { c.WebDevices = []WebDevice{{ID: "x", Name: thisPC}} })
	if again, err := w.WatchURL(); err != nil || again != siteURL+"?assistir" {
		t.Fatalf("this PC is already in: %q %v", again, err)
	}
}
