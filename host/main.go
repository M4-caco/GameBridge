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

var version = "1.0.0" // CI sets 1.0.<build> with -ldflags -X main.version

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
	games = append(games, ScanEA(installedApps())...)
	for _, e := range c.Emulators {
		games = append(games, ScanEmulator(e)...)
	}
	for _, cg := range c.CustomGames {
		if _, err := os.Stat(cg.Exe); err != nil {
			errs = append(errs, fmt.Errorf("%s: executável não encontrado (%s)", cg.Name, cg.Exe))
			continue
		}
		games = append(games, CustomToGame(cg))
	}
	for i, g := range games { // user-chosen names
		games[i].orig = g.Name
		if t := c.Games[g.Key()].Title; t != "" {
			games[i].Name = t
		}
	}
	sortGames(games)
	return games, errs
}

// clientFor is the service's client for the login saved in c (command line only; the app uses App.client).
func clientFor(c Config) (*Sunshine, error) {
	pass, err := unprotect(c.SunshinePassword)
	if err != nil {
		return nil, err
	}
	return NewSunshine(c.SunshineURL, c.SunshineUser, pass)
}

// syncNow scans, fetches missing Steam covers and pushes the visible library to Sunshine.
func syncNow(cfgPath string, c Config, s *Sunshine) (string, error) {
	games, errs := scanAll(c)
	ensureCovers(cfgPath, steamRoot(), games)
	var show []Game
	var hide []string
	for _, g := range games {
		if m := c.Games[g.Key()]; m.Title != "" && m.Title != g.orig {
			hide = append(hide, g.orig) // renamed: remove the entry under the old name from the phone
		}
		if c.Games[g.Key()].Hidden {
			hide = append(hide, g.Name)
			continue
		}
		if p := coverPath(cfgPath, g.Key()); fileExists(p) {
			g.Image = p
		}
		show = append(show, g)
	}
	r, err := s.Sync(show, hide)
	if terr := s.TrustClients(); terr != nil {
		errs = append(errs, fmt.Errorf("permissões dos celulares: %w", terr))
	}
	if ok, _, terr := s.TuneStream(c.Night, c.KeepMonitors, appliedPath(cfgPath)); terr == nil {
		audioMissing.Store(!ok)
	} else {
		errs = append(errs, fmt.Errorf("ajuste da tela virtual/áudio: %w", terr))
	}
	msg := fmt.Sprintf("%d jogos visíveis · %d adicionados · %d capas atualizadas · %d ocultos removidos do celular",
		len(show), len(r.Added), len(r.Updated), len(r.Removed))
	for _, e := range errs {
		msg += "\n  aviso: " + e.Error()
	}
	return msg, err
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--parts" { // our own second start, with the administrator's permission; before the installer, which may be the one asking
		fail(runParts(os.Args[2:]))
		return
	}
	if exe, err := os.Executable(); err == nil && isSetupMode(exe, os.Args[1:]) {
		fail(runSetup(os.Args[1:]))
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--uninstall" {
		fail(uninstall())
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--allow-site" { // our own second start, with the administrator's permission
		fail(addSiteRule())
		return
	}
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
	case "tray", "--minimized": // --minimized: started with Windows, stays in the tray
		fail(runTray(path, cmd == "--minimized"))
	case "scan":
		games, errs := scanAll(cfg)
		for _, g := range games {
			fmt.Printf("[%s] %s\n", g.Source, g.Name)
		}
		for _, e := range errs {
			fmt.Println("aviso:", e)
		}
	case "sync":
		s, err := clientFor(cfg)
		fail(err)
		msg, err := syncNow(path, cfg, s)
		fmt.Println(msg)
		if err != nil {
			fail(err)
		}
	case "set-password":
		fmt.Print("Senha do serviço de transmissão: ")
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
	case "night": // night on|off — called by Sunshine when a stream starts/ends (Configurações › Durante o jogo)
		on := len(os.Args) > 2 && os.Args[2] == "on"
		// Always exit 0: Sunshine cancels the game launch when a start command fails,
		// and a missing OpenRGB must never stop the game from opening.
		if err := applyNight(cfg.Night, on); err != nil {
			fmt.Fprintln(os.Stderr, "modo noite:", err)
		}
	case "config":
		b, _ := json.MarshalIndent(cfg, "", "  ")
		fmt.Println(path)
		fmt.Println(string(b))
	default:
		fmt.Printf("PRO2SIR %s\nuso: PRO2SIR-cli [tray|pair|scan|sync|set-password|pad|config]\n", version)
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}
