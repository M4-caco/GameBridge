package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// metricsPort serves the PC's performance numbers to the phone's in-game bar (LAN only).
const metricsPort = "47996"

// Metrics is what the phone shows: GPU temperature/usage, CPU usage, memory. -1 = unknown.
type Metrics struct {
	GPUTemp  int     `json:"gpuTemp"`
	GPUUse   int     `json:"gpuUse"`
	CPUUse   int     `json:"cpuUse"`
	CPUTemp  int     `json:"cpuTemp"`
	RAMUsed  float64 `json:"ramUsedGB"`
	RAMTotal float64 `json:"ramTotalGB"`
	// Desktop is true while the focused window is the desktop/shell (no game in front yet); the phone
	// keeps its loading screen up until a game shows, so the PC's desktop is never seen.
	Desktop bool `json:"desktop"`
}

// shellExes are focused-window owners that mean "no game in front".
var shellExes = map[string]bool{"": true, "explorer.exe": true, "searchhost.exe": true, "shellexperiencehost.exe": true,
	"startmenuexperiencehost.exe": true, "lockapp.exe": true, "sunshine.exe": true, "pro2sir.exe": true, "msedge.exe": true}

func isShell(exe string) bool { return shellExes[strings.ToLower(exe)] }

var (
	metricsMu   sync.Mutex
	lastMetrics = Metrics{GPUTemp: -1, GPUUse: -1, CPUUse: -1, CPUTemp: -1}
)

// metricsHandler answers GET /metrics for a phone that knows the token from the pairing QR.
// shortcut: plain HTTP with a token (read-only, non-sensitive numbers); move to TLS if it ever carries control.
func metricsHandler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-GB-Token")
		if r.URL.Path != "/metrics" || token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		metricsMu.Lock()
		m := lastMetrics
		metricsMu.Unlock()
		m.Desktop = isShell(foregroundExe()) // fresh on every request: the loading screen polls it fast
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(m)
	})
}

// serveMetrics samples every 2 s and serves the numbers on the LAN.
func serveMetrics(token string) {
	go func() {
		for {
			m := sampleMetrics()
			metricsMu.Lock()
			lastMetrics = m
			metricsMu.Unlock()
			time.Sleep(2 * time.Second)
		}
	}()
	ln, err := net.Listen("tcp", ":"+metricsPort)
	if err != nil {
		log.Printf("métricas: %v", err)
		return
	}
	log.Printf("métricas na porta %s", metricsPort)
	(&http.Server{Handler: metricsHandler(token), ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}).Serve(ln)
}

// parseNvidiaSmi reads "temperature, utilization" from nvidia-smi's CSV output.
func parseNvidiaSmi(out string) (temp, use int) {
	temp, use = -1, -1
	var t, u int
	if n, _ := fmt.Sscanf(out, "%d, %d", &t, &u); n == 2 {
		temp, use = t, u
	}
	return
}
