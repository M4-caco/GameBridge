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
}

func TestUIStatusAndGames(t *testing.T) {
	u, app := newTestUI(t)
	w := call(u, "GET", "/api/status", u.token, u.addr, "")
	var st map[string]any
	json.Unmarshal(w.Body.Bytes(), &st)
	if w.Code != 200 || st["sunshine"] != "login" {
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
	if w := call(u, "POST", "/api/pair", u.token, u.addr, `{}`); w.Code != 400 || !strings.Contains(w.Body.String(), "Sunshine") {
		t.Fatalf("pair without login should ask for login: %d %s", w.Code, w.Body)
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "admin" || p != "certa" {
			w.WriteHeader(401)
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
