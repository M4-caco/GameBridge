package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsNeedsToken(t *testing.T) {
	h := metricsHandler("segredo")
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
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"gpuTemp"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	metricsHandler("").ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil)) // empty server token never authorizes
	if w.Code != 403 {
		t.Fatal("empty token accepted")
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
