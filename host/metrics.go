package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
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
	// The two PC settings the phone also has, and what its next change must be signed with.
	KeepMonitors bool   `json:"keep"`
	Night        bool   `json:"night"`
	Nonce        string `json:"nonce,omitempty"`
	// The phone may offer "Sair e desligar o PC".
	CanShutdown bool `json:"canShutdown"`
	// A Windows dialog is in front (title): a game that asks something before starting would otherwise leave
	// the phone on its loading screen; the phone shows the screen and says so.
	Dialog string `json:"dialog,omitempty"`
	// Minutes a game left open with nobody playing stays before the PC closes it; -1 = never.
	AwayMin int `json:"awayMin"`
	// This PC's PRO2SIR version (the same the Link's welcome has), for "Versão do PC" in the phone's Sobre.
	Version string `json:"v"`
}

// shellExes are focused-window owners that mean "no game in front".
var shellExes = map[string]bool{"": true, "explorer.exe": true, "searchhost.exe": true, "shellexperiencehost.exe": true,
	"startmenuexperiencehost.exe": true, "lockapp.exe": true, "sunshine.exe": true, "pro2sir.exe": true, "msedge.exe": true}

func isShell(exe string) bool { return shellExes[strings.ToLower(exe)] }

var (
	metricsMu   sync.Mutex
	askedAt     atomic.Int64 // when a phone last asked for the numbers (Unix seconds)
	lastMetrics = Metrics{GPUTemp: -1, GPUUse: -1, CPUUse: -1, CPUTemp: -1}
)

func currentMetrics() Metrics {
	askedAt.Store(time.Now().Unix())
	metricsMu.Lock()
	defer metricsMu.Unlock()
	return lastMetrics
}

func sign(token, what string) string {
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte(what))
	return hex.EncodeToString(m.Sum(nil))
}

// metricsHandler answers a phone that knows the token from the pairing QR: GET /metrics, and POST /set to change one of
// the PC settings. The token itself never travels (only phones from before /set send it, and only to read): requests
// are signed with it, and a change also with the number of the last answer, which is good for one change.
// shortcut: plain HTTP, as nothing here is secret; move to TLS if it ever carries something that is.
func metricsHandler(token string, playing func() *Playing, state func() (keep, night bool), set func(what string, on bool) error) http.Handler {
	var mu sync.Mutex
	nonce := randomSecret()
	same := func(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signed := r.Header.Get("X-GB-Sign")
		mu.Lock()
		defer mu.Unlock()
		if token != "" && r.Method == "POST" && r.URL.Path == "/set" {
			b, _ := io.ReadAll(io.LimitReader(r.Body, 256))
			var in struct {
				What string
				On   bool
			}
			if same(signed, sign(token, "set "+nonce+" "+string(b))) && json.Unmarshal(b, &in) == nil {
				nonce = randomSecret()
				mu.Unlock() // the monitors take a while
				err := set(in.What, in.On)
				mu.Lock()
				if err != nil {
					log.Printf("celular: %s: %v", in.What, err)
					http.Error(w, err.Error(), http.StatusInternalServerError)
				}
				return
			}
		}
		if r.URL.Path != "/metrics" || token == "" || !same(signed, sign(token, "metrics")) && !same(r.Header.Get("X-GB-Token"), token) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		m := currentMetrics()
		m.Dialog = foregroundDialog()
		m.Desktop = m.Dialog == "" && isShell(foregroundExe()) // fresh on every request: the loading screen polls it fast
		m.Tailscale = tailscaleIP(net.InterfaceAddrs)
		m.Displays = displayCount()
		rem := currentRemote()
		m.WAN, m.IPv6, m.Playing = rem.Usable(), rem.IPv6, playing()
		m.KeepMonitors, m.Night = state()
		m.Nonce = nonce
		m.CanShutdown = canShutdown
		m.AwayMin = int(awayMinutes.Load())
		m.Version = version
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(m)
	})
}

func (a *App) phoneState() (keep, night bool) { c := a.Cfg(); return c.KeepMonitors, c.Night.Auto }

func (a *App) phoneSet(what string, on bool) error {
	switch n := a.Cfg().Night; what {
	case "keep":
		return a.SetKeepMonitors(on)
	case "night":
		return a.SetNight(on, n.Profile, n.Restore)
	case "shutdown":
		if !on {
			return nil
		}
		log.Printf("celular: desligar o PC")
		return shutdownOnce(&a.poweredOff, powerOff)
	}
	return errors.New("ajuste desconhecido")
}

// serveMetrics serves the numbers on the LAN, sampled every 2 s while a phone asks for them.
func serveMetrics(a *App) {
	none := currentMetrics()
	go func() {
		for ; ; time.Sleep(2 * time.Second) {
			m := none // nobody looking: no old numbers for the next one who does
			if time.Now().Unix()-askedAt.Load() < 30 {
				m = sampleMetrics()
			}
			metricsMu.Lock()
			lastMetrics = m
			metricsMu.Unlock()
		}
	}()
	ln, err := net.Listen("tcp", ":"+metricsPort)
	if err != nil {
		log.Printf("métricas: %v", err)
		return
	}
	log.Printf("métricas na porta %s", metricsPort)
	mux := http.NewServeMux()
	mux.Handle("/", metricsHandler(a.metricsToken(), a.Playing, a.phoneState, a.phoneSet))
	mux.Handle("/art", a.artHandler(a.metricsToken()))
	mux.Handle("/art/list", a.artHandler(a.metricsToken()))
	(&http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second}).Serve(ln)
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
