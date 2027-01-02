//go:build e2e

package main

import (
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
	if err := installHostParts(map[string]bool{"cpu": true}); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		if resp, err := http.Get("http://127.0.0.1:8085/data.json"); err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Logf("CPU reader after %d s: %d %.300s; temperature %d (a virtual machine has none)", i*2, resp.StatusCode, b, lhmCPUTemp())
			break
		}
		if time.Sleep(2 * time.Second); i == 60 {
			log, _ := os.ReadFile(filepath.Join(os.TempDir(), "pro2sir-cpu.ps1.log"))
			t.Fatalf("no CPU reader\n%s", log)
		}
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
	for range 3 { // how long the phone waits for its list, and what it is made of
		took := func(f func()) time.Duration { at := time.Now(); f(); return time.Since(at).Round(time.Millisecond) }
		t.Logf("list of games: %v (applist %v, serverinfo %v, covers %v)", took(func() { must(host.web.listGames(caio)) }),
			took(func() { must(caio.ask(true, "applist", nil)) }), took(func() { must(caio.ask(true, "serverinfo", nil)) }), took(func() { must(s.apps()) }))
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
			b, _ := os.ReadFile(filepath.Join(sunshineDir(), "config", "sunshine.log"))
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
	if b, _ := os.ReadFile(filepath.Join(sunshineDir(), "config", "sunshine.log")); !strings.Contains(string(b), "will be Xbox 360 controller") {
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
