package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestUI(t *testing.T) (*UI, *App) {
	t.Helper()
	app, err := NewApp(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	u, ln, err := NewUI(app)
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	return u, app
}

func call(u *UI, method, path, token, host, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = host
	if token != "" {
		r.Header.Set("X-GB-Token", token)
	}
	w := httptest.NewRecorder()
	u.Handler().ServeHTTP(w, r)
	return w
}

func TestUISecurity(t *testing.T) {
	u, _ := newTestUI(t)
	if w := call(u, "GET", "/api/status", "", u.addr, ""); w.Code != 403 {
		t.Fatalf("no token: %d", w.Code)
	}
	if w := call(u, "GET", "/api/status", "wrong", u.addr, ""); w.Code != 403 {
		t.Fatalf("bad token: %d", w.Code)
	}
	if w := call(u, "GET", "/api/status", u.token, "evil.example:80", ""); w.Code != 403 {
		t.Fatalf("DNS rebinding host accepted: %d", w.Code)
	}
	if w := call(u, "GET", "/?t=nope", "", u.addr, ""); w.Code != 403 {
		t.Fatalf("page without token: %d", w.Code)
	}
	w := call(u, "GET", "/?t="+u.token, "", u.addr, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `const TOKEN = "`+u.token+`"`) || strings.Contains(w.Body.String(), "{{TOKEN}}") {
		t.Fatalf("page not served with token: %d", w.Code)
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("the logo's font is inside the page, so the policy must allow it: %s", csp)
	}
}

func TestUIStatusAndGames(t *testing.T) {
	u, app := newTestUI(t)
	w := call(u, "GET", "/api/status", u.token, u.addr, "")
	var st map[string]any
	json.Unmarshal(w.Body.Bytes(), &st)
	if w.Code != 200 || st["sunshine"] != "missing" { // nothing listening on 47990 in tests
		t.Fatalf("status %d %v", w.Code, st)
	}
	exe := filepath.Join(t.TempDir(), "Vodka.exe")
	os.WriteFile(exe, []byte("MZ"), 0o644)
	if w := call(u, "POST", "/api/games/add", u.token, u.addr, `{"Exe":"`+filepath.ToSlash(exe)+`"}`); w.Code != 200 {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	if w := call(u, "POST", "/api/games/add", u.token, u.addr, `{"Exe":"/tmp/x.txt"}`); w.Code != 400 {
		t.Fatalf("non-exe accepted: %d", w.Code)
	}
	call(u, "POST", "/api/games/add", u.token, u.addr, `{"Exe":"`+filepath.ToSlash(exe)+`"}`) // duplicate ignored
	w = call(u, "GET", "/api/games", u.token, u.addr, "")
	if !strings.Contains(w.Body.String(), `"Name":"Vodka"`) || strings.Count(w.Body.String(), `"Name":"Vodka"`) != 1 {
		t.Fatalf("games: %s", w.Body)
	}
	call(u, "POST", "/api/games/remove", u.token, u.addr, `{"Exe":"`+filepath.ToSlash(exe)+`"}`)
	for _, g := range app.Cfg().CustomGames {
		if g.Name == "Vodka" {
			t.Fatal("remove did not remove")
		}
	}
	if w := call(u, "POST", "/api/pair", u.token, u.addr, `{}`); w.Code != 400 || !strings.Contains(w.Body.String(), "serviço de transmissão") {
		t.Fatalf("pair without login should ask for login: %d %s", w.Code, w.Body)
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !fakeHostAuth(w, r, "admin", "certa") {
			return
		}
		w.Write([]byte(`{"apps":[]}`))
	}))
	defer srv.Close()
	_, app := newTestUI(t)
	app.update(func(c *Config) { c.SunshineURL = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) })
	if err := app.Login("admin", "errada"); err == nil || !strings.Contains(err.Error(), "incorretos") {
		t.Fatalf("got %v", err)
	}
	if err := app.Login("", ""); err == nil {
		t.Fatal("empty login accepted")
	}
	// correct password reaches DPAPI, which only exists on Windows
	if err := app.Login("admin", "certa"); err != nil && strings.Contains(err.Error(), "incorretos") {
		t.Fatalf("got %v", err)
	}
}

func TestSunshineStates(t *testing.T) {
	hasAccount := false
	var created map[string]string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/password" && r.Method == "POST" {
			if hasAccount {
				w.WriteHeader(400)
				w.Write([]byte(`{"status":false,"error":"Invalid Current Credentials"}`))
				return
			}
			json.NewDecoder(r.Body).Decode(&created)
			hasAccount = true
			w.Write([]byte(`{"status":true}`))
			return
		}
		if !hasAccount {
			http.Redirect(w, r, "/welcome", http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(401)
	}))
	defer srv.Close()
	_, app := newTestUI(t)
	app.update(func(c *Config) { c.SunshineURL = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) })

	// no account: PRO2SIR creates one itself with a random password (saving it needs DPAPI, Windows only,
	// so here it falls back to the manual form)
	app.SunshineState()
	if created["newUsername"] != "pro2sir" || len(created["newPassword"]) != 24 || created["confirmNewPassword"] != created["newPassword"] {
		t.Fatalf("automatic account wrong: %v", created)
	}
	hasAccount, created = false, nil // back to a fresh host for the manual path
	if err := app.CreateAccount("admin", "123", "123"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := app.CreateAccount("admin", "segredo1", "segredo2"); err == nil {
		t.Fatal("mismatched passwords accepted")
	}
	app.CreateAccount("admin", "segredo1", "segredo1") // reaches DPAPI save (Windows only) after creating
	if created["newUsername"] != "admin" || created["newPassword"] != "segredo1" || created["confirmNewPassword"] != "segredo1" {
		t.Fatalf("account request wrong: %v", created)
	}
	if st, _ := app.SunshineState(); st != "login" {
		t.Fatalf("account exists, no saved password: got %q", st)
	}
	if err := app.CreateAccount("admin", "outra123", "outra123"); err == nil || !strings.Contains(err.Error(), "já tem um usuário") {
		t.Fatalf("second setup: %v", err)
	}

	srv.Close()
	// Sunshine down (port 1: nothing ever listens there); stub reports service not installed
	app.update(func(c *Config) { c.SunshineURL = "https://localhost:1" })
	if st, _ := app.SunshineState(); st != "missing" {
		t.Fatalf("down: got %q", st)
	}
}

func TestUITokenSurvivesRestart(t *testing.T) {
	u1, app := newTestUI(t)
	u2, ln, err := NewUI(app) // same config dir = same GameBridge install, restarted
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if u1.token != u2.token || len(u1.token) != 32 {
		t.Fatalf("token changed across restarts: %q vs %q", u1.token, u2.token)
	}
}

// Every action answers {"ok":true} or {"error":"..."} (with the raw text in "detail" when it was rewritten), and one with an unreadable body does nothing.
func TestUIActionAnswers(t *testing.T) {
	u, app := newTestUI(t)
	for _, c := range []struct {
		path, body, want string
		code             int
	}{
		{"/api/role", `{"Guest":true}`, `{"ok":true}`, 200},
		{"/api/role", `{"Guest":`, `{"detail":"unexpected EOF","error":"A conexão caiu no meio. Tente de novo."}`, 400},
		{"/api/games/rename", `{"Key":"Steam:1","Title":"Novo"}`, `{"ok":true}`, 200},
		{"/api/games/hide", `{"Key":"Steam:1","Hidden":true}`, `{"ok":true}`, 200},
		{"/api/emulators/update", `{"I":0,"Args":"-f"}`, `{"error":"o comando precisa ter {rom}, que vira o caminho do jogo"}`, 400},
		{"/api/web/link", `{}`, `{"error":"` + errNeedLogin.Error() + `"}`, 400},
		{"/api/open", `{"What":"x"}`, `{"error":"destino desconhecido"}`, 400},
		{"/api/role", `{"Guest":true,"x":"` + strings.Repeat("a", 65<<10) + `"}`, `{"detail":"http: request body too large","error":"O pedido é grande demais. Se for uma imagem, use uma menor."}`, 400},
	} {
		w := call(u, "POST", c.path, u.token, u.addr, c.body)
		if got := strings.TrimSpace(w.Body.String()); w.Code != c.code || got != c.want || w.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d %s", c.path, w.Code, got)
		}
	}
	if c := app.Cfg(); !c.GuestOnly || c.Games["Steam:1"] != (GameMeta{Hidden: true, Title: "Novo"}) {
		t.Fatalf("not saved: %+v", c.Games)
	}
}

// A second launch finds the first one and can ask it to close.
func TestRunningInstance(t *testing.T) {
	u, app := newTestUI(t)
	quit := make(chan bool, 1)
	u.onQuit = func() { quit <- true }
	srv := httptest.NewServer(nil)
	defer srv.Close()
	u.addr = srv.Listener.Addr().String()
	srv.Config.Handler = u.Handler()
	os.WriteFile(instanceFile(app.path), []byte(u.URL()), 0o600)
	url, ver, ok := runningInstance(app.path)
	if !ok || url != u.URL() || ver != version {
		t.Fatalf("%q %q %v", url, ver, ok)
	}
	askToQuit(url)
	<-quit
	os.WriteFile(instanceFile(app.path), []byte("lixo"), 0o600)
	if _, _, ok := runningInstance(app.path); ok {
		t.Fatal("garbage accepted")
	}
}

// "Quem acessa este PC" still lists the browsers when the streaming service doesn't answer, and says why.
func TestDevicesWithoutService(t *testing.T) {
	u, app := newTestUI(t)
	app.update(func(c *Config) {
		c.WebDevices = []WebDevice{{ID: "d1", Name: "iPhone", UUID: "u1"}, {ID: "d2", Name: "Ana", Guest: true}}
	})
	w := call(u, "GET", "/api/devices", u.token, u.addr, "")
	var r struct {
		Devices []Device
		Error   string
	}
	json.Unmarshal(w.Body.Bytes(), &r)
	if w.Code != 200 || len(r.Devices) != 2 || r.Devices[0].Kind != "web" || !r.Devices[1].Guest || r.Error == "" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
