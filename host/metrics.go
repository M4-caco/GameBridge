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
	// Tailscale address of this PC, so the phone can still find it away from home.
	Tailscale string `json:"ts,omitempty"`
	// Screens on the PC (monitors plus the virtual one): the phone's "Trocar de tela" lists this many.
	Displays int `json:"displays,omitempty"`
	// Public addresses for playing away from home (learned by the phone while at home).
	WAN  string `json:"wan,omitempty"`
	IPv6 string `json:"v6,omitempty"`
	// A guest in a game now, so the owner's phone can offer to watch.
	Playing *Playing `json:"playing,omitempty"`
}

// shellExes are focused-window owners that mean "no game in front".
var shellExes = map[string]bool{"": true, "explorer.exe": true, "searchhost.exe": true, "shellexperiencehost.exe": true,
	"startmenuexperiencehost.exe": true, "lockapp.exe": true, "sunshine.exe": true, "pro2sir.exe": true, "msedge.exe": true}

func isShell(exe string) bool { return shellExes[strings.ToLower(exe)] }

var (
	metricsMu   sync.Mutex
	lastMetrics = Metrics{GPUTemp: -1, GPUUse: -1, CPUUse: -1, CPUTemp: -1}
)

func currentMetrics() Metrics {
	metricsMu.Lock()
	defer metricsMu.Unlock()
	return lastMetrics
}

// metricsHandler answers GET /metrics for a phone that knows the token from the pairing QR.
// shortcut: plain HTTP with a token (read-only, non-sensitive numbers); move to TLS if it ever carries control.
func metricsHandler(token string, playing func() *Playing) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-GB-Token")
		if r.URL.Path != "/metrics" || token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		m := currentMetrics()
		m.Desktop = isShell(foregroundExe()) // fresh on every request: the loading screen polls it fast
		m.Tailscale = tailscaleIP(net.InterfaceAddrs)
		m.Displays = displayCount()
		rem := currentRemote()
		m.WAN, m.IPv6, m.Playing = rem.Usable(), rem.IPv6, playing()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(m)
	})
}

// serveMetrics samples every 2 s and serves the numbers on the LAN.
func serveMetrics(token string, playing func() *Playing) {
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
	(&http.Server{Handler: metricsHandler(token, playing), ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}).Serve(ln)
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

// lhmCPUTemp reads the CPU package temperature from LibreHardwareMonitor's web server
// (http://localhost:8085/data.json, "Options > Remote Web Server" in that free app). Windows itself
// has no API for CPU temperature; -1 when LibreHardwareMonitor isn't running.
func lhmCPUTemp() int {
	c := http.Client{Timeout: 400 * time.Millisecond}
	resp, err := c.Get("http://127.0.0.1:8085/data.json")
	if err != nil {
		return -1
	}
	defer resp.Body.Close()
	var root lhmNode
	if json.NewDecoder(resp.Body).Decode(&root) != nil {
		return -1
	}
	return cpuTempFrom(root)
}

type lhmNode struct {
	Text     string    `json:"Text"`
	Value    string    `json:"Value"`
	ImageURL string    `json:"ImageURL"`
	Children []lhmNode `json:"Children"`
}

// cpuTempFrom walks the sensor tree: the CPU node (cpu.png), its Temperatures group, and the
// "Package"/"Tctl"/"Core (Tctl/Tdie)" sensor (falls back to the first temperature listed).
func cpuTempFrom(n lhmNode) int {
	var walk func(lhmNode, bool, bool) int
	walk = func(n lhmNode, inCPU, inTemps bool) int {
		inCPU = inCPU || strings.Contains(n.ImageURL, "cpu")
		inTemps = inTemps || (inCPU && n.Text == "Temperatures")
		if inTemps && len(n.Children) == 0 {
			t := strings.ToLower(n.Text)
			if strings.Contains(t, "package") || strings.Contains(t, "tctl") || strings.Contains(t, "tdie") {
				var v float64
				if _, err := fmt.Sscanf(strings.ReplaceAll(n.Value, ",", "."), "%f", &v); err == nil {
					return int(v + 0.5)
				}
			}
		}
		for _, c := range n.Children {
			if v := walk(c, inCPU, inTemps); v >= 0 {
				return v
			}
		}
		return -1
	}
	return walk(n, false, false)
}

// tailscaleIP returns this PC's IPv4 address in Tailscale's range (100.64.0.0/10), or "".
func tailscaleIP(addrs func() ([]net.Addr, error)) string {
	return firstIP(addrs, func(ip net.IP) bool { return ip.To4() != nil && sharedNet.Contains(ip) })
}
