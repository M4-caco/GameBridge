package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// The service keeps one session: every login ends the previous one. Calls made at the same time (the window polls
// the status while it loads the games) must share a login instead of throwing each other out.
func TestParallelCallsShareOneLogin(t *testing.T) {
	var mu sync.Mutex
	logins := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/api/login" {
			var b map[string]string
			json.NewDecoder(r.Body).Decode(&b)
			if b["password"] != "certa" {
				w.WriteHeader(401)
				return
			}
			logins++
			http.SetCookie(w, &http.Cookie{Name: "auth", Value: fmt.Sprint(logins), Path: "/", Secure: true})
			return
		}
		if c, err := r.Cookie("auth"); err != nil || c.Value != fmt.Sprint(logins) {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"apps":[]}`))
	}))
	defer srv.Close()
	url := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	s, _ := NewSunshine(url, "u", "certa")
	pings := func() {
		t.Helper()
		var wg sync.WaitGroup
		for range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := s.Ping(); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}
	pings()
	if logins != 1 {
		t.Fatalf("logins = %d, want 1", logins)
	}
	mu.Lock()
	logins++ // someone opened the web panel: our session is gone
	mu.Unlock()
	pings()
	if logins != 3 {
		t.Fatalf("logins = %d, want 3 (ours, the panel's, ours again)", logins)
	}
	bad, _ := NewSunshine(url, "u", "errada")
	if err := bad.Ping(); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("wrong password: %v", err)
	}
}
