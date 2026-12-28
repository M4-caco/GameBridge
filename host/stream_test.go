package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStreamSettingsAndMerge(t *testing.T) {
	want, ok := streamSettings(false, true, false)
	if !ok || want["virtual_sink"] != "CABLE Input" || want["headless_mode"] != "enabled" || want["system_tray"] != "disabled" {
		t.Fatalf("cable: %v %v", want, ok)
	}
	if w, ok := streamSettings(true, true, false); !ok || w["virtual_sink"] != "" {
		t.Fatalf("steam speakers should use Sunshine default: %v", w)
	}
	if _, ok := streamSettings(false, false, false); ok {
		t.Fatal("no virtual device must report audio not ok")
	}
	cur := map[string]any{"status": true, "version": "x", "platform": "windows", "sunshine_name": "PC", "dd_configuration_option": "verify_only"}
	out, changed := mergeConfig(cur, map[string]string{"dd_configuration_option": "verify_only", "dd_hdr_option": "auto"})
	if !changed || out["sunshine_name"] != "PC" || out["dd_hdr_option"] != "auto" || out["status"] != nil {
		t.Fatalf("merge: %v %v", out, changed)
	}
	if _, changed := mergeConfig(out, map[string]string{"dd_hdr_option": "auto"}); changed {
		t.Fatal("second merge should be a no-op")
	}
}

func TestStreamSettingsScreens(t *testing.T) {
	if w, _ := streamSettings(true, false, false); w["dd_configuration_option"] != "ensure_only_display" {
		t.Fatalf("default should leave only the phone's screen on, got %q", w["dd_configuration_option"])
	}
	if w, _ := streamSettings(true, false, true); w["dd_configuration_option"] != "ensure_primary" {
		t.Fatalf("keepMonitors should keep the monitors on, got %q", w["dd_configuration_option"])
	}
}

// The service ignores POST /api/restart without a JSON content type; TuneStream must send it and restart once
// when settings were written earlier but never loaded.
func TestTuneStreamRestartsOnce(t *testing.T) {
	restarts := 0
	conf := map[string]any{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			http.SetCookie(w, &http.Cookie{Name: "auth", Value: "x"})
		case "/api/config":
			if r.Method == "POST" {
				json.NewDecoder(r.Body).Decode(&conf)
			} else {
				json.NewEncoder(w).Encode(conf)
			}
		case "/api/restart":
			if r.Header.Get("Content-Type") != "application/json" {
				http.Error(w, "bad content type", 400)
				return
			}
			restarts++
		}
	}))
	defer srv.Close()
	s, err := NewSunshine(srv.URL, "u", "p")
	if err != nil {
		t.Fatal(err)
	}
	applied := filepath.Join(t.TempDir(), "stream-applied.json")
	for i := 0; i < 2; i++ {
		if _, _, err := s.TuneStream(Night{}, false, applied); err != nil {
			t.Fatal(err)
		}
	}
	if restarts != 1 {
		t.Fatalf("restarts = %d, want 1 (first run writes and restarts, second has nothing to do)", restarts)
	}
	os.Remove(applied) // settings already in the file but never loaded by the service
	s.TuneStream(Night{}, false, applied)
	if restarts != 2 {
		t.Fatalf("restarts = %d, want 2", restarts)
	}
}
