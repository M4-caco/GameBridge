package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Sunshine talks to the local streaming host's web API. The host is Apollo (a Sunshine fork that creates a
// virtual display per stream); it logs in with POST /api/login and a session cookie. The type keeps its old
// name to avoid churn. Never named in the UI: users see "serviço de transmissão".
type Sunshine struct {
	base       string
	user, pass string
	http       *http.Client
	acceptWait time.Duration // how long a device takes to show up in the list after its PIN is accepted
	loginMu    sync.Mutex
	logins     atomic.Int32
	pinMu      sync.Mutex // one device pairing at a time: the service can't tell whose request a PIN is for
	changeMu   sync.Mutex // one change of games or settings at a time: two syncs at once would add a game twice
}

func NewSunshine(rawURL, user, pass string) (*Sunshine, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	h := u.Hostname()
	if h != "localhost" && h != "127.0.0.1" && h != "::1" {
		return nil, fmt.Errorf("por segurança, só é permitido o serviço de transmissão local (localhost), recebido %q", h)
	}
	// shortcut: Sunshine uses a self-signed cert, so verification is skipped; safe only because the host is pinned to loopback above.
	// Idle connections are dropped early so we never write to one the service has already timed out.
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, Proxy: nil, IdleConnTimeout: 3 * time.Second}
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // the host redirects to /welcome when no account exists
	jar, _ := cookiejar.New(nil)
	return &Sunshine{base: u.String(), user: user, pass: pass, http: &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: noRedirect, Jar: jar}, acceptWait: 5 * time.Second}, nil
}

// do calls the API; on 401 it logs in (the host keeps one session at a time, so the web panel
// or another PRO2SIR window can invalidate ours) and retries once.
func (s *Sunshine) do(method, path string, body any, out any) error {
	seen := s.logins.Load()
	err := s.once(method, path, body, out)
	if err == errUnauthorized {
		if err = s.login(seen); err == nil {
			err = s.once(method, path, body, out)
		}
	}
	if err == errUnauthorized {
		return fmt.Errorf("o serviço de transmissão recusou usuário/senha (401)")
	}
	return err
}

var errUnauthorized = errors.New("401")

// login opens a new session unless another call already did since the caller saw seen logins: a second one would
// end the session that call is about to use.
func (s *Sunshine) login(seen int32) error {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	if s.logins.Load() != seen {
		return nil
	}
	if err := s.once("POST", "/api/login", map[string]string{"username": s.user, "password": s.pass}, nil); err != nil {
		return err
	}
	s.logins.Add(1)
	return nil
}

func (s *Sunshine) once(method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, s.base+path, rd)
	if err != nil {
		return err
	}
	if body != nil || method == "POST" {
		// the service refuses POSTs without it, even with no body (/api/restart silently did nothing before)
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 == 3 && strings.Contains(resp.Header.Get("Location"), "welcome") {
		return errNoAccount
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return errUnauthorized
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("serviço de transmissão %s %s: HTTP %d: %s", method, path, resp.StatusCode, bytes.TrimSpace(b))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

var errNoAccount = fmt.Errorf("o serviço de transmissão ainda não tem usuário criado")

// CreateAccount sets the first host login. The host only allows this while no account exists.
func (s *Sunshine) CreateAccount(user, pass string) error {
	err := s.do("POST", "/api/password", map[string]string{"newUsername": user, "newPassword": pass, "confirmNewPassword": pass}, nil)
	if err != nil && strings.Contains(err.Error(), "Invalid Current Credentials") {
		return fmt.Errorf("o serviço de transmissão já tem um usuário; entre com ele")
	}
	return err
}

// Ping reports whether the host API answers and accepts our credentials.
func (s *Sunshine) Ping() error {
	var r struct {
		Apps []struct{ Name string } `json:"apps"`
	}
	return s.do("GET", "/api/apps", nil, &r)
}

// SyncResult says what Sync changed in the host (and so on the phone).
type SyncResult struct{ Added, Updated, Removed []string }

func (s *Sunshine) apps() ([]map[string]any, error) {
	var r struct {
		Apps []map[string]any `json:"apps"`
	}
	return r.Apps, s.do("GET", "/api/apps", nil, &r)
}

// Sync makes the host match the library: adds missing games, sets their cover image, and removes
// games the user hid. It only touches apps whose names belong to scanned games (never "Desktop" etc.).
// Apps are addressed by uuid; the list is re-read after each change.
func (s *Sunshine) Sync(games []Game, hide []string) (res SyncResult, err error) {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	find := func(apps []map[string]any, name string) int {
		for i, a := range apps {
			if a["name"] == name {
				return i
			}
		}
		return -1
	}
	apps, err := s.apps()
	if err != nil {
		return res, err
	}
	for _, name := range hide {
		if i := find(apps, name); i >= 0 {
			if err := s.do("POST", "/api/apps/delete", map[string]any{"uuid": apps[i]["uuid"]}, nil); err != nil {
				return res, fmt.Errorf("%s: %w", name, err)
			}
			res.Removed = append(res.Removed, name)
			if apps, err = s.apps(); err != nil {
				return res, err
			}
		}
	}
	for _, g := range games {
		i := find(apps, g.Name)
		var body map[string]any
		switch {
		case i < 0:
			body = map[string]any{"name": g.Name, "cmd": g.Cmd, "working-dir": g.WorkDir, "detached": g.Detached, "auto-detach": true, "wait-all": true, "virtual-display": true}
			if g.Detached == nil {
				body["detached"] = []string{}
			}
			if g.Image != "" {
				body["image-path"] = g.Image
			}
		case g.Image != "" && apps[i]["image-path"] != g.Image:
			body = apps[i] // keep everything else (uuid included, so the host replaces it), only change the cover
			body["image-path"] = g.Image
			body["virtual-display"] = true
		default:
			continue
		}
		if err := s.do("POST", "/api/apps", body, nil); err != nil {
			return res, fmt.Errorf("%s: %w", g.Name, err)
		}
		if i < 0 {
			res.Added = append(res.Added, g.Name)
		} else {
			res.Updated = append(res.Updated, g.Name)
		}
		if apps, err = s.apps(); err != nil {
			return res, err
		}
	}
	// Every app (Desktop and the user's own too) streams on its own virtual display, never on the PC's monitor.
	for _, a := range apps {
		if a["virtual-display"] != true {
			a["virtual-display"] = true
			if err := s.do("POST", "/api/apps", a, nil); err != nil {
				return res, fmt.Errorf("%v: %w", a["name"], err)
			}
		}
	}
	return res, nil
}
