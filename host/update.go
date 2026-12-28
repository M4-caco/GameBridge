package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gamebridge/host/gamestream"
)

// Auto-update: CI publishes every build to the release tagged "latest" (a prerelease, so not
// releases/latest) with version.txt (the build number).
var updateBase = "https://github.com/M4-caco/GameBridge/releases/download/latest/"

// buildOf returns the build number in "1.0.<build>"; 0 for local builds, which never auto-update.
func buildOf(v string) int {
	n, _ := strconv.Atoi(v[strings.LastIndex(v, ".")+1:])
	if strings.Count(v, ".") != 2 {
		return 0
	}
	return n
}

// latestBuild asks GitHub which build is the newest one.
func latestBuild() (int, error) {
	c := &http.Client{Timeout: 20 * time.Second}
	resp, err := c.Get(updateBase + "version.txt")
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("version.txt: HTTP %d", resp.StatusCode)
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	return strconv.Atoi(strings.TrimSpace(string(b)))
}

// downloadSetup saves the newest installer in the temp folder.
func downloadSetup() (string, error) {
	c := &http.Client{Timeout: 10 * time.Minute}
	resp, err := c.Get(updateBase + "PRO2SIR-Setup.exe")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("PRO2SIR-Setup.exe: HTTP %d", resp.StatusCode)
	}
	p := filepath.Join(os.TempDir(), "PRO2SIR-Setup-update.exe")
	f, err := os.Create(p)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return "", err
	}
	return p, f.Close()
}

// updateNow installs the newest build if there is one: downloads the installer, starts it silently
// (per-user install, no admin prompt) and calls quit; the installer reopens PRO2SIR in the tray.
// started=false with no error means this is already the newest build.
func updateNow(quit func()) (started bool, latest int, err error) {
	cur := buildOf(version)
	if cur == 0 {
		return false, 0, fmt.Errorf("versão de desenvolvimento: atualize pelo instalador")
	}
	if latest, err = latestBuild(); err != nil || latest <= cur {
		return false, latest, err
	}
	p, err := downloadSetup()
	if err != nil {
		return false, latest, err
	}
	if err := startDetached(p, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/AUTOUPDATE"); err != nil {
		return false, latest, err
	}
	go func() { time.Sleep(time.Second); quit() }() // let the UI answer first
	return true, latest, nil
}

// noUpdate reopens PRO2SIR after an update that failed, so it doesn't try the same one again in a loop.
const noUpdate = "--no-update"

// autoUpdate checks 15 s after start and then every 10 minutes (a tiny version.txt request).
func autoUpdate(quit func()) {
	if buildOf(version) == 0 || slices.Contains(os.Args, noUpdate) {
		return
	}
	time.Sleep(15 * time.Second)
	for {
		for gamestream.Busy() { // someone is playing from the page: it would drop them
			time.Sleep(time.Minute)
		}
		if started, latest, err := updateNow(quit); err != nil {
			log.Printf("atualização: %v", err)
			if errors.Is(err, syscall.Errno(225)) { // ERROR_VIRUS_INFECTED: insisting only makes the antivirus act again
				return
			}
		} else if started {
			log.Printf("atualização: instalando o build %d", latest)
			return
		}
		time.Sleep(10 * time.Minute)
	}
}
