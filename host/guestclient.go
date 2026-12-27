package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The other PC's side of library sharing: Moonlight (portable, in PRO2SIR's own folder) does the streaming.

func moonlightDir() string { return filepath.Join(installDir(), "Moonlight") }
func moonlightExe() string { return filepath.Join(moonlightDir(), "Moonlight.exe") }

// ensureMoonlight downloads the latest portable Moonlight from its GitHub releases when it isn't there yet.
func ensureMoonlight() error {
	if _, err := os.Stat(moonlightExe()); err == nil {
		return nil
	}
	cl := &http.Client{Timeout: 10 * time.Minute}
	resp, err := cl.Get("https://api.github.com/repos/moonlight-stream/moonlight-qt/releases/latest")
	if err != nil {
		return fmt.Errorf("não consegui falar com o GitHub para baixar o Moonlight: %w", err)
	}
	var rel struct {
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	err = json.NewDecoder(resp.Body).Decode(&rel)
	resp.Body.Close()
	if err != nil {
		return err
	}
	url := ""
	for _, a := range rel.Assets {
		if strings.HasPrefix(a.Name, "MoonlightPortable-x64-") && strings.HasSuffix(a.Name, ".zip") {
			url = a.URL
		}
	}
	if url == "" {
		return errors.New("não achei o Moonlight portátil no GitHub")
	}
	resp, err = cl.Get(url)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return err
	}
	return unzipTo(data, moonlightDir())
}

func unzipTo(data []byte, dir string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		dst := filepath.Join(dir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(dst, filepath.Clean(dir)+string(os.PathSeparator)) {
			continue // no paths escaping the folder
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(dst, 0o755)
			continue
		}
		os.MkdirAll(filepath.Dir(dst), 0o755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(dst)
		if err == nil {
			_, err = io.Copy(out, rc)
			out.Close()
		}
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// moonlight runs a Moonlight command from its folder (portable.dat there keeps its pairing data in that folder).
func moonlight(timeout time.Duration, args ...string) (out, errOut string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, moonlightExe(), args...)
	cmd.Dir = moonlightDir()
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err = cmd.Run()
	return o.String(), e.String(), err
}

// GuestConnect pairs this PC with the one that made the invite and remembers the address that worked.
// Moonlight shows a small window while pairing; it ends with an OK to click.
func (a *App) GuestConnect(code string) (string, error) {
	inv, err := decodeInvite(code)
	if err != nil {
		return "", err
	}
	if err := ensureMoonlight(); err != nil {
		return "", err
	}
	tried := []string{}
	for _, addr := range inv.Addrs {
		h := moonlightHost(addr)
		_, e, err := moonlight(25*time.Second, "list", h)
		if err == nil {
			return a.saveGuestHost(h, inv.Name)
		}
		if strings.Contains(e, "Failed to connect") || errors.Is(err, context.DeadlineExceeded) {
			tried = append(tried, addr)
			continue
		}
		// reachable but not paired yet
		moonlight(5*time.Minute, "pair", h, "--pin", inv.Pin)
		if _, _, err := moonlight(25*time.Second, "list", h); err == nil {
			return a.saveGuestHost(h, inv.Name)
		}
		return "", errors.New("o pareamento não terminou: peça um convite novo (vale 10 minutos) e tente de novo")
	}
	return "", fmt.Errorf("não consegui chegar ao PC %s (tentei %s). Ele precisa estar ligado com o PRO2SIR aberto; de outra casa, veja a página Celular → Jogar fora de casa no PC dele", inv.Name, strings.Join(tried, ", "))
}

func (a *App) saveGuestHost(h, name string) (string, error) {
	return name, a.update(func(c *Config) { c.GuestHost, c.GuestHostName = h, name })
}

func (a *App) GuestGames() ([]string, error) {
	h := a.Cfg().GuestHost
	if h == "" {
		return nil, errors.New("ainda não conectado a nenhum PC")
	}
	out, e, err := moonlight(30*time.Second, "list", h, "--csv")
	if err != nil {
		return nil, fmt.Errorf("o PC %s não respondeu agora (%s)", a.Cfg().GuestHostName, strings.TrimSpace(e))
	}
	return parseMoonlightList(out), nil
}

// GuestPlay opens the game full screen in Moonlight; it runs on the other PC's graphics card.
func (a *App) GuestPlay(game string) error {
	h := a.Cfg().GuestHost
	if h == "" {
		return errors.New("ainda não conectado a nenhum PC")
	}
	cmd := exec.Command(moonlightExe(), "stream", h, game, "--display-mode", "fullscreen")
	cmd.Dir = moonlightDir()
	return cmd.Start()
}
