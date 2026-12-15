// GameBridge Host: companion for Sunshine on Windows.
// Sunshine does capture/NVENC/streaming/virtual Xbox pad; this adds game-library sync and
// gamepad -> keyboard/mouse profiles for games without controller support.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const version = "0.4.0"

// scanAll merges every enabled source; a failing source is reported, not fatal.
func scanAll(c Config) ([]Game, []error) {
	var games []Game
	var errs []error
	if c.ScanSteam {
		if root := steamRoot(); root != "" {
			g, err := ScanSteam(root)
			games = append(games, g...)
			if err != nil {
				errs = append(errs, fmt.Errorf("Steam: %w", err))
			}
		}
	}
	if c.ScanEpic {
		g, err := ScanEpic(epicManifestDir())
		games = append(games, g...)
		if err != nil {
			errs = append(errs, fmt.Errorf("Epic: %w", err))
		}
	}
	for _, cg := range c.CustomGames {
		if _, err := os.Stat(cg.Exe); err != nil {
			errs = append(errs, fmt.Errorf("%s: executável não encontrado (%s)", cg.Name, cg.Exe))
			continue
		}
		games = append(games, CustomToGame(cg))
	}
	sortGames(games)
	return games, errs
}

func syncNow(c Config) (string, error) {
	pass, err := unprotect(c.SunshinePassword)
	if err != nil {
		return "", err
	}
	s, err := NewSunshine(c.SunshineURL, c.SunshineUser, pass)
	if err != nil {
		return "", err
	}
	games, errs := scanAll(c)
	added, err := s.Sync(games)
	msg := fmt.Sprintf("%d jogos encontrados, %d adicionados ao Sunshine", len(games), len(added))
	for _, e := range errs {
		msg += "\n  aviso: " + e.Error()
	}
	return msg, err
}

func main() {
	path, err := configPath()
	if err != nil {
		fail(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		fail(fmt.Errorf("config %s: %w", path, err))
	}
	cmd := "tray"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "tray":
		fail(runTray(path))
	case "scan":
		games, errs := scanAll(cfg)
		for _, g := range games {
			fmt.Printf("[%s] %s\n", g.Source, g.Name)
		}
		for _, e := range errs {
			fmt.Println("aviso:", e)
		}
	case "sync":
		msg, err := syncNow(cfg)
		fmt.Println(msg)
		if err != nil {
			fail(err)
		}
	case "set-password":
		fmt.Print("Senha da interface web do Sunshine: ")
		// shortcut: input is echoed; switch to golang.org/x/term if that matters on your machine.
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		enc, err := protect(strings.TrimRight(line, "\r\n"))
		if err != nil {
			fail(err)
		}
		cfg.SunshinePassword = enc
		if err := SaveConfig(path, cfg); err != nil {
			fail(err)
		}
		fmt.Println("Senha salva (criptografada com DPAPI, só este usuário do Windows consegue ler).")
	case "pair":
		fail(startPairing(cfg, func(s string) { fmt.Println(s) }))
	case "pad":
		testPad()
	case "config":
		b, _ := json.MarshalIndent(cfg, "", "  ")
		fmt.Println(path)
		fmt.Println(string(b))
	default:
		fmt.Printf("GameBridge Host %s\nuso: gamebridge-cli [tray|pair|scan|sync|set-password|pad|config]\n", version)
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}
