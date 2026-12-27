//go:build e2e

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Real pairing on Windows: the streaming service and Moonlight are the real ones, nothing is faked.
// The CI job "Teste real" installs the service and runs this with -tags e2e.
func TestGuestPairingForReal(t *testing.T) {
	host, err := NewApp(filepath.Join(t.TempDir(), "host.json"))
	if err != nil {
		t.Fatal(err)
	}
	if installed, _ := sunshineService(); !installed {
		if err := installHostParts(map[string]bool{"service": true}); err != nil { // PRO2SIR's own installer step
			t.Fatal(err)
		}
	}
	state, msg := "", ""
	for i := 0; i < 150 && state != "ok"; i++ {
		state, msg = host.SunshineState()
		time.Sleep(2 * time.Second)
	}
	if state != "ok" {
		log, _ := os.ReadFile(filepath.Join(os.TempDir(), "pro2sir-instalar.ps1.log"))
		ps, _ := exec.Command("powershell", "-NoProfile", "-Command", "Get-CimInstance Win32_Process | ? { $_.CreationDate -gt (Get-Date).AddMinutes(-7) } | % { \"$($_.CreationDate) $($_.Name) $($_.CommandLine)\" }; Get-Item $env:TEMP\\Apollo* | % { \"$($_.Name) $($_.Length)\" }").CombinedOutput()
		t.Logf("%s", ps)
		t.Fatalf("service: %s %s\n%s", state, msg, log)
	}
	if log, _ := os.ReadFile(filepath.Join(os.TempDir(), "pro2sir-instalar.ps1.log")); strings.Contains(string(log), "terminando a instala") {
		t.Logf("the service's installer didn't create the service:\n%s", log)
	}
	time.Sleep(20 * time.Second) // the installer window is still finishing the gamepad driver
	for _, n := range needs(false, checkParts()) {
		t.Logf("need %-8s ok=%-5v %s", n.ID, n.OK, n.Desc)
		if !n.OK && (n.ID == "service" || n.ID == "display" || n.ID == "gamepad" || n.ID == "windows") {
			t.Errorf("%s should be installed by now", n.ID)
		}
	}
	code, err := host.CreateInvite("Ana")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("code:", code)

	guest, _ := NewApp(filepath.Join(t.TempDir(), "guest.json"))
	if err := ensureMoonlight(); err != nil {
		t.Fatal(err)
	}
	go func() { // is any Moonlight window visible while pairing?
		for {
			out, _ := exec.Command("powershell", "-NoProfile", "-Command", "Get-Process Moonlight -ErrorAction SilentlyContinue | % { \"window=$($_.MainWindowHandle) '$($_.MainWindowTitle)'\" }").Output()
			if s := strings.TrimSpace(string(out)); s != "" {
				println(s)
			}
			time.Sleep(300 * time.Millisecond)
		}
	}()
	start := time.Now()
	name, err := guest.GuestConnect("Instale o PRO2SIR e cole: " + code)
	if err != nil {
		b, _ := os.ReadFile(moonlightIni())
		t.Logf("%.900q", b) // throwaway keys of a CI machine
		t.Fatal(err)
	}
	t.Logf("paired with %s in %s ", name, time.Since(start).Round(time.Second))

	time.Sleep(5 * time.Second) // permissions are applied right after pairing
	s, _ := host.client()
	var r struct {
		Clients []map[string]any `json:"named_certs"`
	}
	if err := s.do("GET", "/api/clients/list", nil, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Clients) != 1 || r.Clients[0]["name"] != "Convidado: Ana" || int(r.Clients[0]["perm"].(float64)) != permGuest {
		t.Fatalf("guest must be controller + games only: %v", r.Clients)
	}
	if err := s.do("POST", "/api/apps", map[string]any{"name": "Jogo Teste", "cmd": "notepad.exe", "index": -1}, nil); err != nil {
		t.Fatal(err)
	}
	games, err := guest.GuestGames()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("games: %q", games)
	if len(games) != 1 || games[0] != "Jogo Teste" {
		t.Fatal("the guest must see the games and nothing else")
	}

	// a second code on an already paired PC just reconnects
	code, _ = host.CreateInvite("Ana")
	if _, err := guest.GuestConnect(code); err != nil {
		t.Fatal(err)
	}
	// removed by the owner: no more access, and a new code pairs again
	g, _ := s.Guests()
	if len(g) != 1 {
		t.Fatalf("guests %v", g)
	}
	if err := s.RemoveGuest(g[0].UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := guest.GuestGames(); err == nil {
		t.Fatal("a removed guest must lose access")
	}
	code, _ = host.CreateInvite("Ana")
	if _, err := guest.GuestConnect(code); err != nil {
		t.Fatal("pairing again:", err)
	}
	if games, err := guest.GuestGames(); err != nil || len(games) != 1 {
		t.Fatalf("after pairing again: %q %v", games, err)
	}
	// the service refuses the right PIN now and then: pairing must still work every time
	for i := 0; i < 12; i++ {
		g, _ := s.Guests()
		for _, x := range g {
			s.RemoveGuest(x.UUID)
		}
		code, _ := host.CreateInvite("Ana")
		start := time.Now()
		if _, err := guest.GuestConnect(code); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		t.Logf("round %d: %s", i, time.Since(start).Round(time.Second))
	}
	time.Sleep(5 * time.Second)

	// play: the game starts on the host and Moonlight really receives video
	if err := guest.GuestPlay("Jogo Teste"); err != nil {
		t.Fatal(err)
	}
	streaming := false
	for i := 0; i < 40 && !streaming; i++ {
		time.Sleep(time.Second)
		b, _ := os.ReadFile(filepath.Join(sunshineDir(), "config", "sunshine.log"))
		streaming = strings.Contains(string(b), "CLIENT CONNECTED")
	}
	t.Log("streaming:", streaming)
	b, _ := os.ReadFile(filepath.Join(sunshineDir(), "config", "sunshine.log"))
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, "Launching") || strings.Contains(l, "Executing") || strings.Contains(l, "CLIENT") || strings.Contains(l, "Error") || strings.Contains(l, "Virtual Display") {
			t.Log(strings.TrimSpace(l))
		}
	}
	if !streaming {
		t.Fatal("the stream did not start")
	}
	if ini, _ := os.ReadFile(moonlightIni()); !uidLine.Match(ini) {
		t.Fatal("this Moonlight's own uniqueid was not found: a pairing left halfway would not be cleared")
	}
	exec.Command("taskkill", "/F", "/IM", "Moonlight.exe").Run()

	// an iPhone's Moonlight makes its own PIN and the owner types it here. This Moonlight does the same.
	for _, g := range must(s.devices()) {
		s.RemoveGuest(g.UUID)
	}
	if _, err := host.StartPair(); err != nil { // a QR code left open would answer the iPhone with its own PIN
		t.Fatal(err)
	}
	if _, err := host.StartIPhone(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	for _, c := range []struct {
		typed string
		ok    bool
	}{{"9999", false}, {"4271", true}} {
		paired := make(chan error, 1)
		go func() { paired <- pairOnce("localhost", "4271") }()
		time.Sleep(5 * time.Second) // now it shows the PIN and waits
		if err := s.PairPIN(c.typed, "iPhone"); (err == nil) != c.ok {
			t.Fatalf("typed %s: %v", c.typed, err)
		} else {
			t.Logf("typed %s: %v", c.typed, err)
		}
		if err := <-paired; (err == nil) != c.ok {
			t.Fatalf("typed %s: the device says %v", c.typed, err)
		}
	}
	if err := s.do("GET", "/api/clients/list", nil, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Clients) != 1 || r.Clients[0]["name"] != "iPhone" || int(r.Clients[0]["perm"].(float64)) != permAll || r.Clients[0]["always_use_virtual_display"] != true {
		t.Fatalf("the owner's iPhone must have every permission: %v", r.Clients)
	}
	connected := func() int {
		b, _ := os.ReadFile(filepath.Join(sunshineDir(), "config", "sunshine.log"))
		return strings.Count(string(b), "CLIENT CONNECTED")
	}
	was := connected()
	// "Full" on an iPhone 17 Pro: the game's screen must have the phone's own shape, or it opens with black bars
	play := exec.Command(moonlightExe(), "stream", moonlightHost("localhost"), "Jogo Teste", "--resolution", "2622x1206")
	play.Dir = moonlightDir()
	if err := play.Start(); err != nil {
		t.Fatal(err)
	}
	screens := ""
	for i := 0; i < 20 && !(connected() > was && strings.Contains(screens, "Width=2622,Height=1206")); i++ {
		out, _ := exec.Command("powershell", "-NoProfile", "-Command", "Add-Type -AssemblyName System.Windows.Forms; [Windows.Forms.Screen]::AllScreens | % { \"$($_.DeviceName) $($_.Bounds)\" }").CombinedOutput()
		screens = string(out)
		time.Sleep(time.Second)
	}
	t.Logf("screens while playing: %s", screens)
	if connected() == was {
		t.Fatal("the stream did not start for the iPhone")
	}
	if !strings.Contains(screens, "Width=2622,Height=1206") {
		t.Fatal("the game's screen does not have the iPhone's size")
	}
	t.Log("streaming to the device paired as iPhone")
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
