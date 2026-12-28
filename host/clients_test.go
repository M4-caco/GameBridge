package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
