package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Sunshine talks to the local Sunshine web API (Basic auth; no Origin header, so no CSRF token needed).
type Sunshine struct {
	base       string
	user, pass string
	http       *http.Client
}

func NewSunshine(rawURL, user, pass string) (*Sunshine, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	h := u.Hostname()
	if h != "localhost" && h != "127.0.0.1" && h != "::1" {
		return nil, fmt.Errorf("por segurança, só é permitido Sunshine local (localhost), recebido %q", h)
	}
	// shortcut: Sunshine uses a self-signed cert, so verification is skipped; safe only because the host is pinned to loopback above.
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, Proxy: nil}
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // Sunshine redirects to /welcome when no account exists
	return &Sunshine{base: u.String(), user: user, pass: pass, http: &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: noRedirect}}, nil
}

func (s *Sunshine) do(method, path string, body any, out any) error {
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
	req.SetBasicAuth(s.user, s.pass)
	if body != nil {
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
		return fmt.Errorf("Sunshine recusou usuário/senha (401)")
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("Sunshine %s %s: HTTP %d: %s", method, path, resp.StatusCode, bytes.TrimSpace(b))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

var errNoAccount = fmt.Errorf("o Sunshine ainda não tem usuário criado")

// CreateAccount sets the first Sunshine login. Sunshine only allows this while no account exists.
func (s *Sunshine) CreateAccount(user, pass string) error {
	err := s.do("POST", "/api/password", map[string]string{"newUsername": user, "newPassword": pass, "confirmNewPassword": pass}, nil)
	if err != nil && strings.Contains(err.Error(), "Invalid Current Credentials") {
		return fmt.Errorf("o Sunshine já tem um usuário; entre com ele")
	}
	return err
}

// Ping reports whether the Sunshine API answers and accepts our credentials.
func (s *Sunshine) Ping() error {
	var r struct {
		Apps []struct{ Name string } `json:"apps"`
	}
	return s.do("GET", "/api/apps", nil, &r)
}

// SyncResult says what Sync changed in Sunshine (and so on the phone).
type SyncResult struct{ Added, Updated, Removed []string }

func (s *Sunshine) apps() ([]map[string]any, error) {
	var r struct {
		Apps []map[string]any `json:"apps"`
	}
	return r.Apps, s.do("GET", "/api/apps", nil, &r)
}

// Sync makes Sunshine match the library: adds missing games, sets their cover image, and removes
// games the user hid. It only touches apps whose names belong to scanned games (never "Desktop" etc.).
// Sunshine re-sorts apps on every save, so the list is re-read after each change.
func (s *Sunshine) Sync(games []Game, hide []string) (res SyncResult, err error) {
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
			if err := s.do("DELETE", fmt.Sprintf("/api/apps/%d", i), nil, nil); err != nil {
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
			body = map[string]any{"name": g.Name, "index": -1, "cmd": g.Cmd, "working-dir": g.WorkDir, "detached": g.Detached, "auto-detach": true, "wait-all": true}
			if g.Detached == nil {
				body["detached"] = []string{}
			}
			if g.Image != "" {
				body["image-path"] = g.Image
			}
		case g.Image != "" && apps[i]["image-path"] != g.Image:
			body = apps[i] // keep everything the user may have set in Sunshine, only change the cover
			body["image-path"] = g.Image
			body["index"] = i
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
	return res, nil
}
