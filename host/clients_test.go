package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrustClients(t *testing.T) {
	if permGuest != 1<<8|1<<24|1<<25|1<<26 {
		t.Fatal("permGuest must be input_controller | list | view | launch")
	}
	if permAll != 119480064 {
		t.Fatal("permAll must match the host's PERM::_all")
	}
	var updated []map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !fakeHostAuth(w, r, "a", "b") {
			return
		}
		switch r.URL.Path {
		case "/api/clients/list":
			w.Write([]byte(`{"named_certs":[{"name":"velho","uuid":"1","perm":119480064,"always_use_virtual_display":true},{"name":"PRO2SIR","uuid":"2","perm":50331648,"do":[]},{"name":"Convidado: Ana","uuid":"3","perm":119480064}]}`))
		case "/api/clients/update":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			updated = append(updated, b)
			w.Write([]byte(`{"status":true}`))
		}
	}))
	defer srv.Close()
	s, _ := NewSunshine(strings.Replace(srv.URL, "127.0.0.1", "localhost", 1), "a", "b")
	if err := s.TrustClients(); err != nil {
		t.Fatal(err)
	}
	if len(updated) != 2 || updated[1]["uuid"] != "3" || updated[1]["perm"].(float64) != permGuest {
		t.Fatalf("guest must be limited to controller + games, updated %v", updated)
	}
	if updated[0]["uuid"] != "2" || updated[0]["perm"].(float64) != permAll || updated[0]["always_use_virtual_display"] != true || updated[0]["name"] != "PRO2SIR" {
		t.Fatalf("updated %v", updated)
	}
}

// A device that shows its own PIN (an iPhone, someone's Mac): only the right PIN counts, and only an owner's device
// gets every permission.
func TestPairPIN(t *testing.T) {
	const right = "0427"
	waiting, clients := true, []map[string]any{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !fakeHostAuth(w, r, "a", "b") {
			return
		}
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		switch r.URL.Path {
		case "/api/pin": // the real one also says true to a wrong PIN
			if waiting && in["pin"] == right {
				clients = append(clients, map[string]any{"name": in["name"], "uuid": in["name"], "perm": 0x3 << 24})
			}
			json.NewEncoder(w).Encode(map[string]bool{"status": waiting})
		case "/api/clients/list":
			json.NewEncoder(w).Encode(map[string]any{"named_certs": clients})
		case "/api/clients/update":
			for i, c := range clients {
				if c["uuid"] == in["uuid"] {
					clients[i] = in
				}
			}
			w.Write([]byte(`{"status":true}`))
		}
	}))
	defer srv.Close()
	s, _ := NewSunshine(strings.Replace(srv.URL, "127.0.0.1", "localhost", 1), "a", "b")
	s.acceptWait = 50 * time.Millisecond
	if err := s.PairPIN("9999", "iPhone"); err == nil || !strings.Contains(err.Error(), "não bateu") {
		t.Fatalf("wrong PIN: %v", err)
	}
	if err := s.PairPIN(" "+right+" ", "iPhone"); err != nil {
		t.Fatal(err)
	}
	if err := s.PairGuest(right, "Ana"); err != nil {
		t.Fatal(err)
	}
	if clients[0]["perm"] != float64(permAll) || clients[1]["perm"] != float64(permGuest) {
		t.Fatalf("permissions: %v", clients)
	}
	waiting = false
	if err := s.PairPIN(right, "iPhone"); err == nil || !strings.Contains(err.Error(), "nenhum aparelho") {
		t.Fatalf("nobody waiting: %v", err)
	}
}
