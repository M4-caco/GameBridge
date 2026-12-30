package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsNeedsToken(t *testing.T) {
	nobody, changes := func() *Playing { return nil }, []string{}
	state, set := func() (bool, bool) { return true, false }, func(what string, on bool) error { changes = append(changes, fmt.Sprint(what, on)); return nil }
	h := metricsHandler("segredo", nobody, state, set)
	for _, tok := range []string{"", "errado"} {
		r := httptest.NewRequest("GET", "/metrics", nil)
		r.Header.Set("X-GB-Token", tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("token %q: %d", tok, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "/metrics", nil)
	r.Header.Set("X-GB-Token", "segredo")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"gpuTemp"`) || !strings.Contains(w.Body.String(), `"v":"`+version+`"`) {
		t.Fatalf("%d %s", w.Code, w.Body) // "v": the PC's version, shown in the phone's Sobre
	}
	w = httptest.NewRecorder()
	metricsHandler("", nobody, state, set).ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil)) // empty server token never authorizes
	if w.Code != 403 {
		t.Fatal("empty token accepted")
	}

	// changing a setting: signed, for the last answer, and once
	ask := func(method, path, body, signed string) *httptest.ResponseRecorder {
		r, w := httptest.NewRequest(method, path, strings.NewReader(body)), httptest.NewRecorder()
		r.Header.Set("X-GB-Sign", signed)
		h.ServeHTTP(w, r)
		return w
	}
	var m Metrics
	if w := ask("GET", "/metrics", "", sign("segredo", "metrics")); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &m) != nil || !m.KeepMonitors || m.Night || m.Nonce == "" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	const body = `{"what":"keep","on":true}`
	good := sign("segredo", "set "+m.Nonce+" "+body)
	for _, bad := range []string{"", "segredo", sign("outro", "set "+m.Nonce+" "+body), sign("segredo", "set x "+body), sign("segredo", "metrics")} {
		if w := ask("POST", "/set", body, bad); w.Code != 403 {
			t.Fatalf("%q: %d", bad, w.Code)
		}
	}
	if w := ask("POST", "/set", `{"what":"keep","on":false}`, good); w.Code != 403 {
		t.Fatal("another change with the same signature")
	}
	if w := ask("POST", "/set", body, good); w.Code != 200 || len(changes) != 1 || changes[0] != "keeptrue" {
		t.Fatalf("%d %v", w.Code, changes)
	}
	if w := ask("POST", "/set", body, good); w.Code != 403 || len(changes) != 1 {
		t.Fatal("the same change twice")
	}
}

func TestParseNvidiaSmi(t *testing.T) {
	temp, use := parseNvidiaSmi("62, 85\n")
	if temp != 62 || use != 85 {
		t.Fatal(temp, use)
	}
	if temp, use = parseNvidiaSmi("garbage"); temp != -1 || use != -1 {
		t.Fatal("garbage must be unknown")
	}
}

func TestIsShell(t *testing.T) {
	if !isShell("Explorer.EXE") || !isShell("") || isShell("FC26.exe") || isShell("fritchii.exe") {
		t.Fatal("isShell")
	}
}

func TestCPUTempFromLHM(t *testing.T) {
	var root lhmNode
	json.Unmarshal([]byte(`{"Text":"Sensor","Children":[{"Text":"PC","Children":[
	 {"Text":"AMD Ryzen 7 5700X","ImageURL":"images_icon/cpu.png","Children":[
	  {"Text":"Clocks","Children":[{"Text":"Core #1","Value":"4600 MHz"}]},
	  {"Text":"Temperatures","Children":[{"Text":"Core (Tctl/Tdie)","Value":"61,6 °C"},{"Text":"CCD1 (Tdie)","Value":"58,0 °C"}]}]},
	 {"Text":"NVIDIA GeForce RTX 4060","ImageURL":"images_icon/nvidia.png","Children":[
	  {"Text":"Temperatures","Children":[{"Text":"GPU Core","Value":"55,0 °C"}]}]}]}]}`), &root)
	if v := cpuTempFrom(root); v != 62 {
		t.Fatalf("got %d", v)
	}
	if cpuTempFrom(lhmNode{}) != -1 {
		t.Fatal("empty tree")
	}
}

func TestTailscaleIP(t *testing.T) {
	mk := func(cidrs ...string) func() ([]net.Addr, error) {
		return func() ([]net.Addr, error) {
			var out []net.Addr
			for _, c := range cidrs {
				ip, n, _ := net.ParseCIDR(c)
				n.IP = ip
				out = append(out, n)
			}
			return out, nil
		}
	}
	if got := tailscaleIP(mk("192.168.0.10/24", "100.101.7.3/32")); got != "100.101.7.3" {
		t.Fatalf("got %q", got)
	}
	if got := tailscaleIP(mk("192.168.0.10/24", "100.200.0.1/24")); got != "" { // 100.200 is outside 100.64/10
		t.Fatalf("got %q", got)
	}
}
