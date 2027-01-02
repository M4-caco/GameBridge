//go:build e2e

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestMain lets this test be its own second start with the administrator's permission, as PRO2SIR is.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--parts" {
		fail(runParts(os.Args[2:]))
		return
	}
	os.Exit(m.Run())
}

func powershell(t *testing.T, script string) string {
	out, err := exec.Command("powershell", "-NoProfile", "-Command", script).CombinedOutput()
	if err != nil {
		t.Logf("%s: %v", script, err)
	}
	return strings.TrimSpace(string(out))
}

func partsLog() string {
	b, _ := os.ReadFile(filepath.Join(partsDir(), "instalacao.log"))
	return string(b)
}

// what a person can see of the parts: lines in "Aplicativos instalados" and shortcuts
func visible(t *testing.T) string {
	return powershell(t, `Get-ChildItem HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall, HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall | Get-ItemProperty | ? { $_.DisplayName -match 'Apollo|ViGEm|PawnIO|VBCABLE' -and -not $_.SystemComponent } | % { $_.DisplayName }
		Get-ChildItem "$env:ProgramData\Microsoft\Windows\Start Menu", "$env:APPDATA\Microsoft\Windows\Start Menu", "$env:PUBLIC\Desktop", "$env:USERPROFILE\Desktop" -Recurse -Include *Apollo*, *Sunshine* | % { $_.FullName }
		[Environment]::GetEnvironmentVariable('Path', 'Machine') -split ';' | ? { $_ -match 'Apollo|Transmissao' }`)
}

// Real pairing on Windows: the streaming service and Moonlight are the real ones, nothing is faked.
// The CI job "Teste real" installs the service and runs this with -tags e2e.
func TestGuestPairingForReal(t *testing.T) {
	host, err := NewApp(filepath.Join(t.TempDir(), "host.json"))
	if err != nil {
		t.Fatal(err)
	}
	if installed, _ := sunshineService(); installed {
		t.Fatal("the machine should come clean")
	}
	windows := make(chan string) // the only window while installing is PRO2SIR's own
	stop := make(chan struct{})
	go func() {
		seen := map[string]bool{}
		for {
			select {
			case <-stop:
				windows <- fmt.Sprint(seen)
				return
			case <-time.After(200 * time.Millisecond):
				for _, w := range windowsOpen() {
					seen[filepath.Base(w.Exe)] = true
				}
				if s := step(); s != "" {
					seen["etapa: "+s] = true
				}
			}
		}
	}()
	start := time.Now()
	if err := installHostParts(map[string]bool{"service": true, "display": true, "gamepad": true}); err != nil { // PRO2SIR's own installer step
		t.Fatalf("%v\n%s", err, partsLog())
	}
	close(stop)
	t.Logf("installed in %v; windows and steps seen: %s", time.Since(start).Round(time.Second), <-windows)
	if dir := serviceDir(); !strings.EqualFold(dir, ownServiceDir()) || !fileExists(filepath.Join(dir, "sunshine.exe")) {
		t.Errorf("the service must live in PRO2SIR's folder: %s", dir)
	}
	if v := visible(t); v != "" {
		t.Errorf("the person can see: %s", v)
	}
	if acl := powershell(t, `icacls '`+partsDir()+`'; icacls '`+ownServiceDir()+`'`); regexp.MustCompile(`(Users|Everyone|Authenticated Users):.*\((F|M|W|GW|GA|WD|AD)\b`).MatchString(acl) {
		t.Errorf("a normal user can write where programs run with full rights:\n%s", acl)
	}
	t.Logf("brought: %v", readBrought(partsDir()))
	state, msg := "", ""
	t.Cleanup(func() { // the uninstall test takes the service's log away
		if b, err := os.ReadFile(filepath.Join(serviceDir(), "config", "sunshine.log")); err == nil && t.Failed() {
			os.WriteFile(filepath.Join(os.TempDir(), "servico.log"), b, 0o644)
		}
	})
	for i := 0; i < 150 && state != "ok"; i++ {
		state, msg = host.SunshineState()
		time.Sleep(2 * time.Second)
	}
	if state != "ok" {
		ps, _ := exec.Command("powershell", "-NoProfile", "-Command", "Get-CimInstance Win32_Process | ? { $_.CreationDate -gt (Get-Date).AddMinutes(-7) } | % { \"$($_.CreationDate) $($_.Name) $($_.CommandLine)\" }; Get-Item $env:TEMP\\Apollo* | % { \"$($_.Name) $($_.Length)\" }").CombinedOutput()
		t.Logf("%s", ps)
		t.Fatalf("service: %s %s\n%s", state, msg, partsLog())
	}
	if strings.Contains(partsLog(), "terminando") {
		t.Logf("the service's installer didn't create the service:\n%s", partsLog())
	}
	muteService(true)
	t.Logf("notifications: %s", powershell(t, `Get-ChildItem 'HKCU:\Control Panel\NotifyIconSettings' | Get-ItemProperty | % { "$($_.PSChildName) $($_.ExecutablePath)" }
		Get-ChildItem HKCU:\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings | Get-ItemProperty | % { "$($_.PSChildName) Enabled=$($_.Enabled)" }`))
	if err := installHostParts(map[string]bool{"cpu": true}); err != nil {
		t.Fatalf("%v\n%s", err, partsLog())
	}
	for i := 0; ; i++ {
		if resp, err := http.Get("http://127.0.0.1:8085/data.json"); err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Logf("CPU reader after %d s: %d %.300s; temperature %d (a virtual machine has none)", i*2, resp.StatusCode, b, lhmCPUTemp())
			break
		}
		if time.Sleep(2 * time.Second); i == 60 {
			t.Fatalf("no CPU reader\n%s", partsLog())
		}
	}
	for _, n := range needs(false, checkParts()) {
		t.Logf("need %-8s ok=%-5v own=%-5v %s", n.ID, n.OK, n.Own, n.Desc)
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
	start = time.Now()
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
		b, _ := os.ReadFile(filepath.Join(serviceDir(), "config", "sunshine.log"))
		streaming = strings.Contains(string(b), "CLIENT CONNECTED")
	}
	t.Log("streaming:", streaming)
	b, _ := os.ReadFile(filepath.Join(serviceDir(), "config", "sunshine.log"))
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

	for _, g := range must(s.devices()) {
		s.RemoveGuest(g.UUID)
	}
	testSite(t, host, s)
}

// testSite plays from the page: a real browser, the real service, no install and no typing.
func testSite(t *testing.T, host *App, s *Sunshine) {
	if err := addSiteRule(); err != nil { // the CI user is an administrator
		t.Fatal("firewall:", err)
	}
	if err := allowSite(); err != nil {
		t.Fatal(err)
	}
	// this Windows Server has no driver for Xbox controllers, so nothing can read the virtual one: the service's own log
	// says which buttons reach it
	for i := 0; i < 30 && s.Ping() != nil; i++ { // still closing the last game
		time.Sleep(time.Second)
	}
	var cur map[string]any
	if err := s.do("GET", "/api/config", nil, &cur); err != nil {
		t.Fatal(err)
	}
	next, _ := mergeConfig(cur, map[string]string{"min_log_level": "verbose"})
	if err := s.do("POST", "/api/config", next, nil); err != nil {
		t.Fatal(err)
	}
	s.do("POST", "/api/restart", nil, nil)
	time.Sleep(10 * time.Second)
	for i := 0; i < 30 && s.Ping() != nil; i++ {
		time.Sleep(time.Second)
	}
	host.web.addrs = testAddrs
	defer host.web.Close()
	go http.ListenAndServe("127.0.0.1:8099", http.FileServer(http.Dir("../site"))) // stands for GitHub Pages
	link := func(guest bool, name string) string {
		r, err := host.web.CreateWebLink(guest, name)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Replace(r["url"].(string), siteURL, "http://localhost:8099/", 1)
	}
	browser := func(link, profile, step string) *exec.Cmd {
		c := exec.Command("node", "testdata/site.js", link, filepath.Join(os.TempDir(), profile), step)
		return c
	}
	run := func(link, profile, step string) string {
		out, err := browser(link, profile, step).CombinedOutput()
		t.Logf("%s %s: %s", profile, step, out)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	perms := func() map[string]int {
		var r struct {
			Clients []map[string]any `json:"named_certs"`
		}
		if err := s.do("GET", "/api/clients/list", nil, &r); err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, c := range r.Clients {
			out[c["name"].(string)] = int(c["perm"].(float64))
		}
		return out
	}

	if _, err := host.CreateInvite("Ana"); err != nil { // a code left open must not spoil it
		t.Fatal(err)
	}
	if err := s.do("POST", "/api/apps", map[string]any{"name": "Outro Jogo", "cmd": "calc.exe", "index": -1}, nil); err != nil {
		t.Fatal(err)
	}
	caio := WebDevice{ID: "00112233445566aa", Name: "Caio", Guest: true}
	if err := host.web.pairDevice(&caio); err != nil {
		t.Fatal(err)
	}
	other := ""
	for _, g := range must(host.web.listGames(caio)) {
		if g.Name == "Outro Jogo" {
			other = g.ID
		}
	}
	own := link(false, "")
	var out syncBuffer
	play := browser(own, "dono", "play")
	play.Stdout, play.Stderr = &out, &out
	if err := play.Start(); err != nil {
		t.Fatal(err)
	}
	screens, button := "", false
	for i := 0; i < 150 && !strings.Contains(out.String(), "STILL") && !strings.Contains(out.String(), "FAILED"); i++ {
		time.Sleep(time.Second)
		if !strings.Contains(out.String(), "PLAYING") {
			continue
		}
		if !button {
			b, _ := os.ReadFile(filepath.Join(serviceDir(), "config", "sunshine.log"))
			button = regexp.MustCompile(`buttonFlags \[0*1000\](?s:.{0,120})leftStickX \[16\d{3}\]`).Match(b) // A held, the stick half way
		}
		if screens == "" { // meanwhile a guest whose page asks to close the owner's game: the PC refuses and the owner plays on
			if _, err := host.web.openStream(caio, playRequest{Game: other, W: 1280, H: 720, FPS: 60, Kbps: 5000, Force: true}, nil); err != errOtherGame {
				t.Errorf("a guest could close the owner's game: %v", err)
			}
			b, _ := exec.Command("powershell", "-NoProfile", "-Command", "Add-Type -AssemblyName System.Windows.Forms; [Windows.Forms.Screen]::AllScreens | % { \"$($_.DeviceName) $($_.Bounds)\" }").CombinedOutput()
			screens = string(b)
		}
	}
	err := play.Wait()
	t.Logf("owner's phone: %s\nscreens while playing: %s", out.String(), screens)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"w":2622,"h":1206`) || !strings.Contains(screens, "Width=2622,Height=1206") {
		t.Fatal("the picture and the PC's screen must have the iPhone's size")
	}
	if !button {
		t.Fatal("the phone's A button did not reach the service")
	}
	if b, _ := os.ReadFile(filepath.Join(serviceDir(), "config", "sunshine.log")); !strings.Contains(string(b), "will be Xbox 360 controller") {
		t.Fatal("no virtual controller")
	}
	if p := perms(); p["iPhone"] != permAll {
		t.Fatalf("permissions: %v", p)
	}
	if err := s.RemoveGuest(caio.UUID); err != nil {
		t.Fatal(err)
	}
	testLiveMonitors(t, host, browser("http://localhost:8099/", "dono", "reload"))
	// again, with the address alone: no link
	if o := run("http://localhost:8099/", "dono", "list"); !strings.Contains(o, "Jogo Teste") {
		t.Fatal("it must come back by itself")
	}
	// the link was used: another phone can't use it
	if o := run(own, "ladrao", "refused"); !strings.Contains(o, "RESULT") {
		t.Fatal("a used link must not work")
	}

	// a guest: the PC's own screen stays on and is still the main one, and she sees the game and nothing else
	s.do("POST", "/api/apps/close", nil, nil)
	exec.Command("taskkill", "/F", "/IM", "notepad.exe").Run()
	for i := 0; i < 30 && must(s.openApp()) != ""; i++ {
		time.Sleep(time.Second)
	}
	time.Sleep(3 * time.Second)
	defer physicalPixels()()
	look := func(when string) (home, hers *display) {
		all := displays()
		for i, d := range all {
			t.Logf("%s: screen %+v", when, d)
			if d.Virtual {
				hers = &all[i]
			} else if home == nil || d.Primary {
				home = &all[i]
			}
		}
		for _, w := range windowsOpen() {
			t.Logf("%s: window %s %v", when, filepath.Base(w.Exe), w.Rect)
		}
		return home, hers
	}
	before, _ := look("before the guest")
	var bia syncBuffer
	guest := browser(link(true, "Bia"), "bia", "reload")
	guest.Stdout, guest.Stderr = &bia, &bia
	if err := guest.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 90 && !strings.Contains(bia.String(), "PLAYING") && !strings.Contains(bia.String(), "FAILED"); i++ {
		time.Sleep(time.Second)
	}
	time.Sleep(5 * time.Second)
	home, hers := look("guest playing")
	if home == nil || before == nil || *home != *before || !home.Primary {
		t.Errorf("the owner's screen changed: %+v, was %+v", home, before)
	}
	covered := false
	if hers != nil {
		for _, w := range windowsOpen() {
			covered = covered || strings.EqualFold(filepath.Base(w.Exe), "notepad.exe") && w.Rect.covers(hers.Rect)
		}
	}
	if !covered {
		t.Error("the game must fill the guest's own screen")
	} else { // the owner opens something and it lands on her screen: it goes to his
		secret := exec.Command("powershell", "-NoProfile", "-Command", fmt.Sprintf(`Add-Type -AssemblyName System.Windows.Forms; $f = New-Object Windows.Forms.Form; $f.Text = 'segredo'; $f.StartPosition = 'Manual'; $f.SetBounds(%d, 200, 800, 600); $f.TopMost = $true; [Windows.Forms.Application]::Run($f)`, hers.Rect.L+300))
		if err := secret.Start(); err != nil {
			t.Fatal(err)
		}
		found := false
		for i := 0; i < 20 && !found; i++ {
			time.Sleep(time.Second)
			for _, w := range windowsOpen() {
				found = found || w.PID == uint32(secret.Process.Pid) && w.Rect.overlap(home.Rect) == w.Rect.area()
			}
		}
		look("after the owner's window")
		secret.Process.Kill()
		if !found {
			t.Error("the owner's window must leave the guest's screen")
		}
	}
	if p := host.Playing(); p == nil || *p != (Playing{"Bia", "Jogo Teste"}) {
		t.Errorf("the owner must see that Bia is playing: %+v", p)
	}
	watched := run("http://localhost:8099/", "dono", "watch") // the owner sees the same picture meanwhile
	if m := regexp.MustCompile(`STILL .*"w":2622.*"frames":(\d+)`).FindStringSubmatch(watched); m == nil || m[1] == "0" || !strings.Contains(watched, "Bia em Jogo Teste") {
		t.Error("the owner must be able to watch")
	}
	err = guest.Wait()
	t.Logf("guest: %s", bia.String())
	if err != nil || !strings.Contains(bia.String(), "STILL") || !strings.Contains(bia.String(), "RELOADED") {
		t.Fatal("the guest must play, also while being watched")
	}
	if p := perms(); p[guestPrefix+"Bia"] != permGuest {
		t.Fatalf("a guest's phone must be games and controller only: %v", p)
	}
	testStubbornGame(t, host, s, run, link)

	// the game closes by itself: the service must notice, and the owner's choice about the monitors comes back
	exec.Command("taskkill", "/F", "/IM", "notepad.exe").Run()
	dd := ""
	for i := 0; i < 60 && dd != "ensure_only_display"; i++ {
		time.Sleep(time.Second)
		var cur map[string]any
		if open, err := s.openApp(); err == nil && open == "" && s.do("GET", "/api/config", nil, &cur) == nil { // it restarts meanwhile
			dd, _ = cur["dd_configuration_option"].(string)
		}
	}
	if dd != "ensure_only_display" || host.guestIn.Load() {
		t.Errorf("the owner's choice didn't come back: %q", dd)
	}
	for i := 0; i < 30 && s.Ping() != nil; i++ {
		time.Sleep(time.Second)
	}
	for _, d := range host.Cfg().WebDevices {
		if found, err := host.web.ForgetDevice(d.UUID); !found || err != nil {
			t.Fatal(found, err)
		}
	}
	if o := run("http://localhost:8099/", "bia", "refused"); !strings.Contains(o, "RESULT") {
		t.Fatal("a removed phone must not get in")
	}
	if p := perms(); len(p) != 0 {
		t.Fatalf("removed phones left in the service: %v", p)
	}
}

// testLiveMonitors turns the PC's monitor on and off while the owner plays: the game's screen must stay the main one, with
// its size, and the picture must go on.
func testLiveMonitors(t *testing.T, host *App, play *exec.Cmd) {
	var out syncBuffer
	play.Stdout, play.Stderr = &out, &out
	if err := play.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 90 && !strings.Contains(out.String(), "PLAYING") && !strings.Contains(out.String(), "FAILED"); i++ {
		time.Sleep(time.Second)
	}
	time.Sleep(3 * time.Second)
	for _, keep := range []bool{true, false, true, false} {
		start := time.Now()
		if err := host.SetKeepMonitors(keep); err != nil {
			t.Error(err)
		}
		took := time.Since(start)
		time.Sleep(2 * time.Second)
		all, others, good := displays(), 0, false
		for _, d := range all {
			if d.Virtual {
				good = d.Primary && d.Rect.R-d.Rect.L == 2622 && d.Rect.B-d.Rect.T == 1206
			} else {
				others++
			}
		}
		t.Logf("monitor on = %v, in %v: %+v", keep, took.Round(time.Millisecond), all)
		if !good || (others > 0) != keep {
			t.Errorf("monitor on = %v: %+v", keep, all)
		}
	}
	err := play.Wait()
	t.Logf("owner's phone meanwhile: %s", out.String())
	if err != nil || !regexp.MustCompile(`STILL .*"w":2622.*"frames":[1-9]`).MatchString(out.String()) || !strings.Contains(out.String(), "RELOADED") {
		t.Error("the picture must go on while the monitors change")
	}
}

// stubborn fills the first monitor that isn't the virtual one, whatever the main one is, as some games do.
const stubborn = `Add-Type -OutputAssembly '%s' -OutputType WindowsApplication -ReferencedAssemblies System.Windows.Forms,System.Drawing -TypeDefinition 'using System; using System.Drawing; using System.Windows.Forms;
public class G : Form { static void Main() { var s = Screen.AllScreens; var on = s[0]; foreach (var x in s) if (x.DeviceName == @"%s") on = x;
 var f = new G { FormBorderStyle = FormBorderStyle.None, StartPosition = FormStartPosition.Manual, Bounds = on.Bounds, BackColor = Color.Green, Text = "teimoso" };
 var t = new Timer { Interval = 50 }; t.Tick += (a, b) => f.BackColor = Color.FromArgb(0, DateTime.Now.Millisecond / 4, 90); t.Start(); Application.Run(f); } }'`

func testStubbornGame(t *testing.T, host *App, s *Sunshine, run func(link, profile, step string) string, link func(bool, string) string) {
	home := ""
	for _, d := range displays() {
		if !d.Virtual {
			home = d.Name
		}
	}
	exe := filepath.Join(t.TempDir(), "teimoso.exe")
	if o, err := exec.Command("powershell", "-NoProfile", "-Command", fmt.Sprintf(stubborn, exe, home)).CombinedOutput(); err != nil || !fileExists(exe) {
		t.Fatalf("%v %s", err, o)
	}
	s.do("POST", "/api/apps/close", nil, nil)
	exec.Command("taskkill", "/F", "/IM", "notepad.exe").Run()
	time.Sleep(5 * time.Second)
	err := errors.New("")
	for i := 0; i < 30 && err != nil; i++ { // it restarts to give the owner's choice back
		time.Sleep(time.Second)
		err = s.do("POST", "/api/apps", map[string]any{"name": "A Teimoso", "cmd": `"` + exe + `"`, "index": -1}, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Command("taskkill", "/F", "/IM", "teimoso.exe").Run()
	if o := run(link(true, "Lia"), "lia", "icon"); !strings.Contains(o, "ICON OK") {
		t.Error("the iPhone's browser and its icon must both stay connected")
	}
	if o := run(link(false, ""), "dono2", "steps"); !strings.Contains(o, "STEPS OK") {
		t.Error("the owner's icon must connect with the link pasted in it")
	}
	o := run("http://localhost:8099/", "bia", "play:A Teimoso")
	for _, d := range displays() {
		t.Logf("stubborn game: screen %+v", d)
		if d.Primary && d.Virtual {
			t.Error("the owner's screen must be the main one")
		}
	}
	for _, w := range windowsOpen() {
		t.Logf("stubborn game: window %s %v", exeName(w.Exe), w.Rect)
	}
	if !strings.Contains(o, "STILL") {
		t.Error("the game that opened on the owner's screen must go to the guest's")
	}
	for round := 1; round <= 8; round++ { // it once worked only half of the times
		s.do("POST", "/api/apps/close", nil, nil)
		exec.Command("taskkill", "/F", "/IM", "teimoso.exe").Run()
		for i := 0; i < 40 && host.guestIn.Load(); i++ { // until the owner's choice is back
			time.Sleep(time.Second)
		}
		time.Sleep(5 * time.Second)
		start := time.Now()
		out, err := exec.Command("node", "testdata/site.js", "http://localhost:8099/", filepath.Join(os.TempDir(), "bia"), "quick:A Teimoso").CombinedOutput()
		t.Logf("round %d: %v, %v", round, time.Since(start).Round(time.Second), err)
		if err != nil {
			t.Errorf("round %d: %s", round, out)
		}
	}
	// she leaves it open, opens another game (hers is closed for that) and closes that one: nothing may stay running
	open := func() string { n, _ := s.openApp(); return n }
	o = run("http://localhost:8099/", "bia", "swap:Jogo Teste")
	if n := open(); !strings.Contains(o, "STILL") || n != "Jogo Teste" {
		t.Errorf("she must be able to change games, open now: %q", n)
	}
	o = run("http://localhost:8099/", "bia", "end:Jogo Teste")
	if n := open(); !strings.Contains(o, "OPEN Fechar Jogo Teste") || !strings.Contains(o, "ENDED 0") || n != "" {
		t.Errorf("the game must close on the PC, open now: %q", n)
	}
	// a launcher that opens the game from somewhere else, with another name, on the owner's screen
	other := filepath.Join(t.TempDir(), "outro.exe")
	b, err := os.ReadFile(exe)
	if err == nil {
		err = os.WriteFile(other, b, 0o755)
	}
	for i := 0; i < 30 && (i == 0 || err != nil); i++ {
		time.Sleep(time.Second)
		err = s.do("POST", "/api/apps", map[string]any{"name": "B Launcher", "cmd": `cmd.exe /c start "" "` + other + `"`, "auto-detach": true, "index": -1}, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Command("taskkill", "/F", "/IM", "outro.exe").Run()
	o = run("http://localhost:8099/", "bia", "end:B Launcher")
	left, _ := exec.Command("tasklist", "/FI", "IMAGENAME eq outro.exe").CombinedOutput()
	if !strings.Contains(o, "STILL") || !strings.Contains(o, "ENDED 0") || strings.Contains(string(left), "outro.exe") {
		t.Errorf("any program that opens must go to her screen, and close with the game: %s", left)
	}
	// a game that a store started: the service doesn't know its program
	if err := exec.Command(exe).Start(); err != nil {
		t.Fatal(err)
	}
	owners := exec.Command("ping", "-n", "60", "127.0.0.1")
	owners.Start()
	defer owners.Process.Kill()
	time.Sleep(2 * time.Second)
	g := &openGame{own: []string{strings.ToLower(filepath.Dir(exe)) + `\`}, pids: map[uint32]bool{}}
	if n := len(g.running()); n != 1 {
		t.Errorf("the game's programs: %d", n)
	}
	if err := g.finish(); err != nil || len(g.running()) != 0 || !running(uint32(owners.Process.Pid)) {
		t.Errorf("only the game must close: %v", err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Uninstalling takes away everything PRO2SIR brought. Runs after the tests that play.
func TestUninstallForReal(t *testing.T) {
	if here, _ := sunshineService(); !here || !readBrought(partsDir())["service"] {
		t.Skip("nothing installed")
	}
	if err := installHostParts(map[string]bool{"audio": true, "firewall": true}); err != nil {
		t.Errorf("%v\n%s", err, partsLog())
	}
	steam, cable := virtualAudioDevices()
	t.Logf("speakers: steam=%v cable=%v; brought: %v; visible: %q", steam, cable, readBrought(partsDir()), visible(t))
	// keeping the parts: they must come back to Windows' list, or nobody could remove them
	if err := asAdmin("show"); err != nil {
		t.Error(err)
	}
	if v := visible(t); !strings.Contains(v, "Apollo") || !strings.Contains(v, "ViGEm") || !strings.Contains(v, "PawnIO") {
		t.Errorf("parts that stay must be listed: %q", v)
	}
	start := time.Now()
	if err := asAdmin("remove"); err != nil {
		t.Fatalf("%v\n%s", err, partsLog())
	}
	t.Logf("removed in %v", time.Since(start).Round(time.Second))
	os.RemoveAll(filepath.Join(os.Getenv("LOCALAPPDATA"), "SudoMaker")) // uninstall does this one, without the administrator
	checkNothingLeft(t)
}

func checkNothingLeft(t *testing.T) {
	t.Helper()
	left := powershell(t, `Get-Service ApolloService -ErrorAction SilentlyContinue | % { "service $($_.Name)" }
		Get-ChildItem HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall | Get-ItemProperty | ? { $_.DisplayName -match 'Apollo|ViGEm|PawnIO|VBCABLE' } | % { "app $($_.DisplayName)" }
		'C:\Program Files\PRO2SIR', 'C:\Program Files\PRO2SIR Sensores', 'C:\Program Files\Apollo', 'C:\Program Files\PawnIO', 'C:\Program Files\VB\CABLE', 'HKLM:\SOFTWARE\SudoMaker' | ? { Test-Path $_ } | % { "folder $_"; Get-ChildItem $_ -Recurse | % FullName }
		Get-NetFirewallRule | ? DisplayName -match 'Apollo|PRO2SIR' | % { "rule $($_.DisplayName)" }
		Get-ScheduledTask 'PRO2SIR*' -ErrorAction SilentlyContinue | % { "task $($_.TaskName)" }
		'root', 'TrustedPublisher' | % { certutil -store $_ | ? { $_ -match 'sudovda' } } | Select-Object -Unique
		Get-ChildItem "$env:LOCALAPPDATA\Programs\PRO2SIR\PRO2SIR.exe", "$env:LOCALAPPDATA\SudoMaker" -Recurse -ErrorAction SilentlyContinue | % FullName
		Get-PnpDevice | ? FriendlyName -match 'SudoMaker|Nefarius|VB-Audio' | ? Status -eq OK | % { "device $($_.FriendlyName)" }
		[Environment]::GetEnvironmentVariable('Path', 'Machine') -split ';' | ? { $_ -match 'Apollo|PRO2SIR' } | % { "path $_" }`)
	if left != "" {
		t.Errorf("left behind:\n%s", left)
	}
	if p := checkParts(); p.Service || p.VirtualDisplay || p.Gamepad {
		t.Errorf("still counted as installed: %+v", p)
	}
}

// setupProgram is the real program, built here, with the name that makes it the installer.
func setupProgram(t *testing.T) string {
	exe := filepath.Join(t.TempDir(), "PRO2SIR-Setup.exe")
	if out, err := exec.Command("go", "build", "-ldflags", "-H windowsgui", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return exe
}

// click answers a Windows question box and returns false if it never came.
func click(t *testing.T, title string, button uintptr) bool {
	for i := 0; i < 600; i++ {
		if hwnd := findDialog(title); hwnd != 0 {
			time.Sleep(500 * time.Millisecond)
			t.Logf("%q: %q", title, dialogText(hwnd))
			answerDialog(hwnd, button)
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Errorf("%q never came", title)
	return false
}

func uninstallByHand(t *testing.T, answer uintptr, end bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, installedExe(), "--uninstall")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	click(t, "Desinstalar o PRO2SIR?", answer)
	if end {
		click(t, "PRO2SIR", 0)
	}
	if err := cmd.Wait(); err != nil {
		t.Errorf("uninstall: %v\n%s", err, partsLog())
	}
	if fileExists(installDir()) {
		t.Error("PRO2SIR's folder is still there")
	}
}

// The whole way of a new person: the installer's window, everything installed, PRO2SIR open, and the uninstaller.
func TestWholeInstallForReal(t *testing.T) {
	if here, _ := sunshineService(); here {
		t.Skip("the service is still here")
	}
	exe := setupProgram(t)
	exec.Command("taskkill", "/F", "/IM", "msedge.exe").Run() // an open one would take the address over and hide it
	setup := exec.Command(exe)
	if err := setup.Start(); err != nil {
		t.Fatal(err)
	}
	defer setup.Process.Kill()
	url := ""
	for i := 0; i < 30 && url == ""; i++ {
		time.Sleep(time.Second)
		url = regexp.MustCompile(`http://127\.0\.0\.1:\d+/\?t=[0-9a-f]{32}`).FindString(powershell(t, `(Get-CimInstance Win32_Process -Filter "Name='msedge.exe'").CommandLine`))
	}
	if url == "" {
		t.Fatal("the installer's window didn't open")
	}
	base, token, _ := strings.Cut(url, "/?t=")
	post := func(path, body string) string { // what the page does
		r, _ := http.NewRequest("POST", base+path, strings.NewReader(body))
		r.Header.Set("X-Setup-Token", token)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return fmt.Sprintf("%d %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	start, answer := time.Now(), make(chan string)
	go func() { answer <- post("/install", `{"autostart":true,"desktop":true,"guest":false}`) }()
	for steps, out := map[string]bool{}, ""; out == ""; {
		select {
		case out = <-answer:
			t.Logf("install: %s in %v; what the person saw: %v", out, time.Since(start).Round(time.Second), steps)
		case <-time.After(300 * time.Millisecond):
			steps[regexp.MustCompile(`\d+%.*`).ReplaceAllString(post("/step", "{}"), "")] = true
		}
	}
	for _, n := range needs(false, checkParts()) {
		t.Logf("need %-8s ok=%-5v own=%-5v", n.ID, n.OK, n.Own)
		if !n.OK && n.Fix == "install" {
			t.Errorf("%s is missing\n%s", n.ID, partsLog())
		}
	}
	t.Logf("open: %s", post("/open", "{}"))
	cfg, _ := configPath()
	running := false
	for i := 0; i < 30 && !running; i++ {
		time.Sleep(time.Second)
		_, _, running = runningInstance(cfg)
	}
	if !running {
		t.Error("PRO2SIR didn't open")
	}
	uninstallByHand(t, 6, true) // Sim
	checkNothingLeft(t)
}

// A PC where an older PRO2SIR, or the person, put the service in its usual folder: everything goes on as it was.
func TestOldInstallForReal(t *testing.T) {
	if here, _ := sunshineService(); here {
		t.Skip("the service is still here")
	}
	data, err := serviceSetup.get()
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "servico.exe")
	if err := os.WriteFile(exe, data, 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(programFiles(), "Apollo")
	runHidden(exe, "/S")
	if here, _ := sunshineService(); !here { // now and then it skips its last steps
		for _, bat := range []string{`drivers\sudovda\install`, `scripts\migrate-config`, `scripts\add-firewall-rule`, `scripts\install-service`, `scripts\autostart-service`} {
			runBat(filepath.Join(old, bat+".bat"), "")
		}
	}
	before := visible(t)
	if dir := serviceDir(); !strings.EqualFold(dir, old) {
		t.Fatalf("the service's folder: %s", dir)
	}
	cfg, err := configPath() // the real one: PRO2SIR opens with it below
	if err != nil {
		t.Fatal(err)
	}
	host, err := NewApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	state := ""
	for i := 0; i < 60 && state != "ok"; i++ {
		state, _ = host.SunshineState()
		time.Sleep(time.Second)
	}
	if b, err := os.ReadFile(filepath.Join(serviceDir(), "config", "sunshine.log")); state != "ok" || err != nil || len(b) == 0 {
		t.Fatalf("state %q, log %v", state, err)
	}
	if _, err := host.CreateInvite("Ana"); err != nil {
		t.Error(err)
	}
	// the automatic update: silent, and the service and its login go on as they were
	if out, err := exec.Command(setupProgram(t), "/VERYSILENT").CombinedOutput(); err != nil {
		t.Errorf("update: %v %s", err, out)
	}
	var st struct{ Sunshine, SunshineMsg string }
	for i := 0; i < 40 && st.Sunshine != "ok"; i++ {
		time.Sleep(time.Second)
		if url, _, open := runningInstance(cfg); open {
			if resp, err := callInstance("GET", url, "/api/status"); err == nil {
				json.NewDecoder(resp.Body).Decode(&st)
				resp.Body.Close()
			}
		}
	}
	if st.Sunshine != "ok" {
		t.Errorf("PRO2SIR after the update: %+v", st)
	}
	muteService(true)
	// a click on install, and then uninstalling PRO2SIR with its parts: the person's service must not move
	if err := installHostParts(map[string]bool{"service": true}); err != nil {
		t.Errorf("%v\n%s", err, partsLog())
	}
	rec := readBrought(partsDir())
	t.Logf("brought: %v", rec)
	if rec["service"] || rec["display"] {
		t.Errorf("PRO2SIR took the person's service for its own: %v", rec)
	}
	delete(rec, "gamepad")
	if err := rec.save(partsDir()); err != nil { // this machine lost the driver in the tests before; a real one had it
		t.Error(err)
	}
	uninstallByHand(t, 6, false) // Sim, to the plain question: there is nothing of ours to offer
	if here, running := sunshineService(); !here || !running || !checkParts().VirtualDisplay || !fileExists(filepath.Join(old, "config", "sunshine_state.json")) {
		t.Error("the person's service was touched")
	}
	if state, msg := host.SunshineState(); state != "ok" {
		t.Errorf("after all: %s %s", state, msg)
	}
	if after := visible(t); !strings.Contains(after, "Apollo") || !strings.Contains(before, "Apollo") {
		t.Errorf("its line and shortcuts must stay: before %q, after %q", before, after)
	}
}
