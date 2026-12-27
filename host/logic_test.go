package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"
)

func TestInputStructLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("layout checked for amd64 only")
	}
	if s := unsafe.Sizeof(keyboardInput{}); s != 40 {
		t.Fatalf("keyboardInput = %d, want 40", s)
	}
	if s := unsafe.Sizeof(mouseInput{}); s != 40 {
		t.Fatalf("mouseInput = %d, want 40", s)
	}
	if o := unsafe.Offsetof(keyboardInput{}.scan); o != 10 {
		t.Fatalf("KEYBDINPUT.wScan offset %d, want 10", o)
	}
	if o := unsafe.Offsetof(mouseInput{}.flags); o != 20 {
		t.Fatalf("MOUSEINPUT.dwFlags offset %d, want 20", o)
	}
	if s := unsafe.Sizeof(xinputStateForTest{}); s != 16 {
		t.Fatalf("XINPUT_STATE = %d, want 16", s)
	}
}

type xinputStateForTest struct {
	packet uint32
	pad    Pad
}

func TestSteamScan(t *testing.T) {
	root := t.TempDir()
	lib2 := t.TempDir()
	os.MkdirAll(filepath.Join(root, "steamapps"), 0o755)
	os.MkdirAll(filepath.Join(lib2, "steamapps"), 0o755)
	esc := func(p string) string { return strings.ReplaceAll(p, `\`, `\\`) } // as Steam writes Windows paths
	vdf := `"libraryfolders"
{
	"0" { "path" "` + esc(root) + `" "apps" { "228980" "1" } }
	"1" { "path"		"` + esc(lib2) + `" // comment
	}
}`
	os.WriteFile(filepath.Join(root, "steamapps", "libraryfolders.vdf"), []byte(vdf), 0o644)
	os.WriteFile(filepath.Join(root, "steamapps", "appmanifest_228980.acf"), []byte(`"AppState" { "appid" "228980" "name" "Steamworks Common Redistributables" }`), 0o644)
	os.WriteFile(filepath.Join(lib2, "steamapps", "appmanifest_1245620.acf"), []byte(`"AppState"
{
	"appid"		"1245620"
	"name"		"ELDEN RING \"Test\""
	"UserConfig" { "language" "brazilian" }
}`), 0o644)
	g, err := ScanSteam(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(g) != 1 || g[0].Name != `ELDEN RING "Test"` || g[0].Detached[0] != "steam://rungameid/1245620" {
		t.Fatalf("got %+v", g)
	}
}

func TestVDFErrors(t *testing.T) {
	for _, bad := range []string{`"a" "b`, `"a"`, `{ "a" "b" }`} {
		if _, err := parseVDF(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestEpicScan(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "a.item"), []byte(`{"DisplayName":"Fortnite","AppName":"Fortnite","CatalogNamespace":"fn","CatalogItemId":"4fe7"}`), 0o644)
	os.WriteFile(filepath.Join(d, "b.item"), []byte(`{"DisplayName":"Half","AppName":"H","bIsIncompleteInstall":true}`), 0o644)
	os.WriteFile(filepath.Join(d, "c.item"), []byte(`not json`), 0o644)
	g, _ := ScanEpic(d)
	if len(g) != 1 || g[0].Detached[0] != "com.epicgames.launcher://apps/fn%3A4fe7%3AFortnite?action=launch&silent=true" {
		t.Fatalf("got %+v", g)
	}
}

func TestMapperWASDAndTransitions(t *testing.T) {
	m := NewMapper()
	p := DefaultProfile()
	// stick up-right diagonal + A + RT
	o := m.Step(Pad{LX: 25000, LY: 25000, Buttons: buttonBits["A"], RT: 200}, p)
	if want := []string{"D", "LMB", "SPACE", "W"}; !reflect.DeepEqual(o.Down, want) {
		t.Fatalf("down %v want %v", o.Down, want)
	}
	// same state: no repeats
	if o := m.Step(Pad{LX: 25000, LY: 25000, Buttons: buttonBits["A"], RT: 200}, p); len(o.Down)+len(o.Up) != 0 {
		t.Fatalf("expected no transitions, got %+v", o)
	}
	// inside deadzone -> everything released
	o = m.Step(Pad{LX: 3000, LY: -3000}, p)
	if want := []string{"D", "LMB", "SPACE", "W"}; !reflect.DeepEqual(o.Up, want) {
		t.Fatalf("up %v want %v", o.Up, want)
	}
	// trigger below threshold does nothing
	if o := m.Step(Pad{RT: 50}, p); len(o.Down) != 0 {
		t.Fatalf("RT below threshold pressed: %+v", o)
	}
}

func TestMapperMouse(t *testing.T) {
	m := NewMapper()
	p := DefaultProfile()
	if o := m.Step(Pad{RX: 32767}, p); o.DX != 22 || o.DY != 0 {
		t.Fatalf("full right: got %d,%d", o.DX, o.DY)
	}
	if o := m.Step(Pad{RY: 32767}, p); o.DX != 0 || o.DY != -22 { // stick up -> mouse up (screen y grows down)
		t.Fatalf("full up: got %d,%d", o.DX, o.DY)
	}
	// tiny deflections accumulate instead of being lost
	total := 0
	for i := 0; i < 100; i++ {
		total += m.Step(Pad{RX: 9500}, p).DX
	}
	if total == 0 {
		t.Fatal("sub-pixel movement lost")
	}
	if up := m.ReleaseAll(); len(up) != 0 {
		t.Fatalf("nothing held, got %v", up)
	}
}

func TestBuildInputs(t *testing.T) {
	recs := buildInputs(Output{Down: []string{"W", "UP", "LMB", "WHEELUP", "NOPE"}, Up: []string{"WHEELUP"}, DX: 3})
	if len(recs) != 5 { // W, UP, LMB, wheel, move ; wheel release & unknown key skipped
		t.Fatalf("got %d records", len(recs))
	}
	kb := (*keyboardInput)(unsafe.Pointer(&recs[1]))
	if kb.typ != inputKeyboard || kb.scan != 0x48 || kb.flags != keyeventfScancode|keyeventfExtended {
		t.Fatalf("UP record wrong: %+v", *kb)
	}
	ms := (*mouseInput)(unsafe.Pointer(&recs[3]))
	if ms.flags != mouseeventfWheel || int32(ms.mouseData) != 120 {
		t.Fatalf("wheel wrong: %+v", *ms)
	}
}

func TestSunshineSyncAgainstFakeServer(t *testing.T) {
	var posted []map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !fakeHostAuth(w, r, "admin", "pw") {
			return
		}
		switch r.Method {
		case "GET":
			w.Write([]byte(`{"apps":[{"name":"Desktop"},{"name":"Steam Game"}]}`))
		case "POST":
			if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Origin") != "" {
				w.WriteHeader(400)
				return
			}
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			posted = append(posted, b)
			w.Write([]byte(`{"status":true}`))
		}
	}))
	defer srv.Close()
	url := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	s, err := NewSunshine(url, "admin", "pw")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Sync([]Game{{Name: "Steam Game"}, {Name: "Vodka", Cmd: `"C:\v.exe"`, WorkDir: `C:\`}}, nil)
	if err != nil || len(r.Added) != 1 || r.Added[0] != "Vodka" {
		t.Fatalf("res=%+v err=%v", r, err)
	}
	if posted[0]["uuid"] != nil || posted[0]["cmd"] != `"C:\v.exe"` {
		t.Fatalf("bad body %+v", posted[0])
	}
	bad, _ := NewSunshine(url, "admin", "wrong")
	if err := bad.Ping(); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("want 401 error, got %v", err)
	}
	if _, err := NewSunshine("https://192.168.0.5:47990", "a", "b"); err == nil {
		t.Fatal("non-local Sunshine must be rejected")
	}
}

func TestConfigRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "GameBridge", "config.json")
	c, err := LoadConfig(p)
	if err != nil || len(c.Profiles) != 1 {
		t.Fatalf("default config: %v %+v", err, c)
	}
	if _, ok := c.ProfileFor("EXEMPLO.EXE"); !ok {
		t.Fatal("profile match should be case-insensitive")
	}
	c.MappingEnabled = true
	c.CustomGames = []CustomGame{{Name: "Jogo", Exe: `D:\j.exe`}, {Name: "Exemplo - Vodka", Exe: `C:\Caminho\Para\Vodka.exe`}}
	SaveConfig(p, c)
	c2, _ := LoadConfig(p)
	if !c2.MappingEnabled || len(c2.CustomGames) != 1 || c2.CustomGames[0].Name != "Jogo" { // old placeholder dropped
		t.Fatalf("round trip lost data: %+v", c2)
	}
}

func TestPairLinkAndApproval(t *testing.T) {
	link := pairLink("192.168.0.10", "0427", "tok123")
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "gamebridge" || u.Host != "pair" || u.Query().Get("pin") != "0427" || u.Query().Get("host") != "192.168.0.10" || u.Query().Get("mtok") != "tok123" || u.Query().Get("mport") != metricsPort {
		t.Fatalf("bad link %q", link)
	}
	if p := newPIN(); len(p) != 4 || strings.Trim(p, "0123456789") != "" {
		t.Fatalf("bad pin %q", p)
	}
	page, err := writePairingPage(link, "0427", "192.168.0.10")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(page)
	os.Remove(page)
	if !strings.Contains(string(b), "data:image/png;base64,") || !strings.Contains(string(b), "0427") {
		t.Fatal("pairing page missing QR or PIN")
	}

	var gotPin string
	polls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !fakeHostAuth(w, r, "a", "b") {
			return
		}
		if r.URL.Path != "/api/pin" || r.Method != "POST" {
			w.WriteHeader(404)
			return
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		polls++
		if polls < 3 { // phone has not scanned yet: nobody waiting for a PIN
			w.Write([]byte(`{"status":false}`))
			return
		}
		gotPin = body["pin"]
		w.Write([]byte(`{"status":true}`))
	}))
	defer srv.Close()
	s, _ := NewSunshine(strings.Replace(srv.URL, "127.0.0.1", "localhost", 1), "a", "b")
	got, err := s.ApprovePairings("0427", "PRO2SIR", time.Now().Add(2*time.Second), 10*time.Millisecond, func() bool { return true })
	if err != nil || len(got) != 1 || gotPin != "0427" || polls != 3 {
		t.Fatalf("got=%v err=%v pin=%q polls=%d", got, err, gotPin, polls)
	}
	// nobody scans -> returns empty at deadline
	polls = -1000 // stays "nobody waiting"
	if got, _ := s.ApprovePairings("1111", "PRO2SIR", time.Now().Add(50*time.Millisecond), 10*time.Millisecond, func() bool { return true }); len(got) != 0 {
		t.Fatalf("expected no approvals, got %v", got)
	}
}

func TestWin32Filter(t *testing.T) {
	f := win32Filter("Jogos (*.exe)\x00*.exe\x00")
	n := len(f)
	if f[n-1] != 0 || f[n-2] != 0 || f[n-3] != 0 { // spec's own trailing NUL + double terminator
		t.Fatalf("filter not double-NUL terminated: %v", f[n-4:])
	}
	if string(utf16.Decode(f[:13])) != "Jogos (*.exe)" || f[13] != 0 {
		t.Fatal("label not encoded")
	}
}

// fakeHostAuth mimics the host's session login (POST /api/login sets the "auth" cookie, everything
// else needs it); it reports whether the request may go on.
func fakeHostAuth(w http.ResponseWriter, r *http.Request, user, pass string) bool {
	if r.URL.Path == "/api/login" {
		var b map[string]string
		json.NewDecoder(r.Body).Decode(&b)
		if b["username"] != user || b["password"] != pass {
			w.WriteHeader(401)
			return false
		}
		http.SetCookie(w, &http.Cookie{Name: "auth", Value: "ok", Path: "/", Secure: true})
		return false
	}
	if c, err := r.Cookie("auth"); err != nil || c.Value != "ok" {
		w.WriteHeader(401)
		return false
	}
	return true
}

func TestRandomSecret(t *testing.T) {
	a, b := randomSecret(), randomSecret()
	if len(a) != 24 || a == b {
		t.Fatalf("weak secrets %q %q", a, b)
	}
}
