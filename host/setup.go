package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The installer is PRO2SIR.exe itself: a copy named PRO2SIR-Setup.exe (or run with --install) installs
// itself per user (no admin) into %LOCALAPPDATA%\Programs\PRO2SIR. With /VERYSILENT (used by the
// automatic update) it installs without a window and reopens PRO2SIR in the tray.

//go:embed ui/setup.html
var setupHTML string

func isSetupMode(exe string, args []string) bool {
	for _, a := range args {
		if a == "--install" {
			return true
		}
	}
	return strings.Contains(strings.ToLower(filepath.Base(exe)), "setup")
}

func isSilent(args []string) bool {
	for _, a := range args {
		switch strings.ToUpper(a) {
		case "/VERYSILENT", "/SILENT", "--SILENT":
			return true
		}
	}
	return false
}

// installOptions are the choices on the installer's options page.
type installOptions struct {
	Autostart bool `json:"autostart"`
	Desktop   bool `json:"desktop"`
	Guest     bool `json:"guest"` // this PC will only play the games of another PC
}

// saveRole records what this PC is for, keeping every other setting of a previous install.
func saveRole(cfgPath string, guest bool) error {
	c, err := LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	c.GuestOnly = guest
	return SaveConfig(cfgPath, c)
}

// runSetup shows the PRO2SIR-styled installer window (or installs silently).
func runSetup(args []string) error {
	if isSilent(args) {
		// update: keep the user's autostart choice; never add a desktop icon they removed
		if err := installSelf(installOptions{Autostart: isAutostart()}); err != nil {
			startDetached(installedExe(), "--minimized", noUpdate) // the version that was there goes on working
			return err
		}
		return startDetached(installedExe(), "--minimized")
	}
	tok := make([]byte, 16)
	rand.Read(tok)
	token := hex.EncodeToString(tok)
	closed := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.URL.Query().Get("t") != token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		role := "host" // reinstalling: start on what this PC already was
		if cfg, err := configPath(); err == nil {
			if _, err := os.Stat(cfg); err == nil {
				if c, err := LoadConfig(cfg); err == nil && c.GuestOnly {
					role = "guest"
				}
			}
		}
		go brandWindow("Instalar o PRO2SIR")
		w.Write([]byte(strings.NewReplacer("{{TOKEN}}", token, "{{VERSION}}", version, "{{ROLE}}", role).Replace(setupHTML)))
	})
	post := func(path string, h func(*http.Request) (any, error)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.Header.Get("X-Setup-Token") != token {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			out, err := h(r)
			writeJSON(w, out, err)
		})
	}
	post("/install", func(r *http.Request) (any, error) {
		var o installOptions
		json.NewDecoder(r.Body).Decode(&o)
		setStep("Copiando o PRO2SIR…")
		if err := installSelf(o); err != nil {
			return nil, err
		}
		cfg, err := configPath()
		if err == nil {
			err = saveRole(cfg, o.Guest)
		}
		if err != nil {
			return nil, err
		}
		if err := installNeeds(o.Guest); err != nil { // PRO2SIR itself is installed: it can finish this later
			return map[string]string{"warning": err.Error()}, nil
		}
		return done, nil
	})
	post("/step", func(r *http.Request) (any, error) { return map[string]string{"step": step()}, nil })
	post("/open", func(r *http.Request) (any, error) {
		err := startDetached(installedExe())
		go func() { time.Sleep(300 * time.Millisecond); close(closed) }()
		return done, err
	})
	post("/close", func(r *http.Request) (any, error) {
		go func() { time.Sleep(300 * time.Millisecond); close(closed) }()
		return done, nil
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	go (&http.Server{Handler: mux, ReadTimeout: 10 * time.Second}).Serve(ln)
	openSetupWindow("http://" + ln.Addr().String() + "/?t=" + token)
	select {
	case <-closed:
	case <-time.After(30 * time.Minute): // window closed without finishing
	}
	return nil
}

func installDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "PRO2SIR")
}

func installedExe() string { return filepath.Join(installDir(), "PRO2SIR.exe") }

// copyWithRetry copies src to dst, retrying while the old PRO2SIR is still closing.
func copyWithRetry(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, b, 0o755); err != nil {
		return err
	}
	for i := 0; ; i++ {
		os.Rename(dst, dst+".old") // a running exe can be renamed on Windows, not overwritten
		if err = os.Rename(tmp, dst); err == nil || i == 40 {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if fileExists(dst + ".old") {
		if time.Sleep(2 * time.Second); !fileExists(dst) { // an antivirus takes the new file away moments later
			os.Remove(tmp)
			os.Rename(dst+".old", dst)
			return errors.New("a versão nova foi barrada (costuma ser o antivírus); a anterior continua instalada")
		}
		os.Remove(dst + ".old")
	}
	return err
}
