package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	SunshineURL  string `json:"sunshine_url"`
	SunshineUser string `json:"sunshine_user"`
	// SunshinePassword holds the Sunshine web UI password encrypted with Windows DPAPI
	// (only this Windows user can decrypt it). Set it with `PRO2SIR-cli set-password`.
	SunshinePassword string              `json:"sunshine_password_dpapi,omitempty"`
	ScanSteam        bool                `json:"scan_steam"`
	ScanEpic         bool                `json:"scan_epic"`
	CustomGames      []CustomGame        `json:"custom_games"`
	MappingEnabled   bool                `json:"mapping_enabled"`
	Profiles         []Profile           `json:"profiles"`
	Games            map[string]GameMeta `json:"games,omitempty"` // by Game.Key()
	Emulators        []Emulator          `json:"emulators,omitempty"`
	Night            Night               `json:"night"`
	MetricsToken     string              `json:"metrics_token,omitempty"` // shared with the phone via the pairing QR
	KeepMonitors     bool                `json:"keep_monitors,omitempty"` // monitors stay on while streaming (default: only the phone's screen)
	GuestOnly        bool                `json:"guest_only,omitempty"`    // this PC only plays on another one: no streaming service needed
	GuestAddrs       []string            `json:"guest_addrs,omitempty"`   // library sharing: where the PC with the games is
	GuestHostName    string              `json:"guest_host_name,omitempty"`
	WebLinks         []WebLink           `json:"web_links,omitempty"` // playing from a web page: open invitations
	WebDevices       []WebDevice         `json:"web_devices,omitempty"`
	WebHomeOnly      bool                `json:"web_home_only,omitempty"`  // no rendezvous: only direct connections
	WebCert          string              `json:"web_cert_dpapi,omitempty"` // this PC's identity for the page (certificate and key)
	AwayCloseMin     int                 `json:"away_close_min,omitempty"` // a game nobody plays closes after this many minutes (0 = 10, -1 = never)
}

// Night mode: while playing on the phone, switch the PC's RGB to a dark OpenRGB profile and turn the monitor off.
type Night struct {
	Auto       bool   `json:"auto"`        // apply automatically when a stream starts, undo when it ends
	Profile    string `json:"rgb_profile"` // OpenRGB profile that turns the lights off
	Restore    string `json:"rgb_restore"` // OpenRGB profile to load afterwards ("" = leave as is)
	OpenRGBExe string `json:"openrgb_exe,omitempty"`
}

// Emulator turns every ROM in Folder into a library entry launched as: "Exe" Args (with {rom} = the file).
type Emulator struct {
	Name   string `json:"name"`
	Exe    string `json:"exe"`
	Folder string `json:"folder"`
	Args   string `json:"args"`
}

// GameMeta holds per-game choices made in the library.
type GameMeta struct {
	Hidden bool   `json:"hidden,omitempty"`
	Title  string `json:"title,omitempty"` // name chosen by the user
}

func defaultConfig() Config {
	return Config{
		SunshineURL: "https://localhost:47990", SunshineUser: "admin",
		ScanSteam: true, ScanEpic: true,
		Profiles: []Profile{DefaultProfile()},
		Night:    Night{Profile: "Black"},
	}
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir() // %AppData% on Windows
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "GameBridge", "config.json"), nil
}

// LoadConfig reads the config, creating a commented default on first run.
func LoadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		c := defaultConfig()
		return c, SaveConfig(path, c)
	}
	if err != nil {
		return Config{}, err
	}
	c := defaultConfig()
	c.CustomGames, c.Profiles = nil, nil
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	// v0.1-v0.4 shipped a placeholder entry with a fake path; drop it
	out := c.CustomGames[:0]
	for _, g := range c.CustomGames {
		if g.Exe != `C:\Caminho\Para\Vodka.exe` {
			out = append(out, g)
		}
	}
	c.CustomGames = out
	return c, nil
}

// SaveConfig writes atomically so a crash never leaves a half-written file.
func SaveConfig(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(path, b)
}

// replaceFile never leaves half a file behind.
func replaceFile(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ProfileFor picks the profile whose process matches the foreground executable name.
func (c Config) ProfileFor(exe string) (Profile, bool) {
	for _, p := range c.Profiles {
		if p.Process != "" && strings.EqualFold(p.Process, exe) {
			return p, true
		}
	}
	return Profile{}, false
}
