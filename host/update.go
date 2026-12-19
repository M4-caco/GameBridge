package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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

// autoUpdate checks 15 s after start and then every 30 minutes. When a newer build exists it runs
// the installer silently (per-user install, no admin prompt) and exits; the installer reopens PRO2SIR.
func autoUpdate(quit func()) {
	cur := buildOf(version)
	if cur == 0 {
		return
	}
	time.Sleep(15 * time.Second)
	for {
		if n, err := latestBuild(); err != nil {
			log.Printf("atualização: %v", err)
		} else if n > cur {
			log.Printf("atualização: build %d disponível (atual %d)", n, cur)
			if p, err := downloadSetup(); err != nil {
				log.Printf("atualização: %v", err)
			} else if err := startDetached(p, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/AUTOUPDATE"); err != nil {
				log.Printf("atualização: %v", err)
			} else {
				quit()
				return
			}
		}
		time.Sleep(30 * time.Minute)
	}
}
