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

// Sync adds games missing from Sunshine (matched by name). It never edits or deletes existing apps.
func (s *Sunshine) Sync(games []Game) (added []string, err error) {
	var r struct {
		Apps []struct{ Name string } `json:"apps"`
	}
	if err := s.do("GET", "/api/apps", nil, &r); err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, a := range r.Apps {
		have[a.Name] = true
	}
	for _, g := range games {
		if have[g.Name] {
			continue
		}
		body := map[string]any{"name": g.Name, "index": -1, "cmd": g.Cmd, "working-dir": g.WorkDir, "detached": g.Detached, "auto-detach": true, "wait-all": true}
		if g.Detached == nil {
			body["detached"] = []string{}
		}
		if err := s.do("POST", "/api/apps", body, nil); err != nil {
			return added, fmt.Errorf("%s: %w", g.Name, err)
		}
		have[g.Name] = true
		added = append(added, g.Name)
	}
	return added, nil
}
