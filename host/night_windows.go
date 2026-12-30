package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// applyNight turns the PC's lights off (on) or back (off), through OpenRGB. The monitors are the streaming settings' job.
func applyNight(n Night, on bool) error {
	profile := n.Restore
	if on {
		profile = n.Profile
	}
	if profile == "" {
		return nil
	}
	return openRGBProfile(n.OpenRGBExe, profile)
}

// openRGBProfile loads an OpenRGB profile. The OpenRGB CLI uses the running OpenRGB server when there is one.
func openRGBProfile(exe, profile string) error {
	if exe == "" {
		exe = findOpenRGB()
	}
	if exe == "" {
		return errors.New("OpenRGB não encontrado; escolha o OpenRGB.exe em Configurações › Monitor e luzes")
	}
	cmd := hiddenCmd(exe, "--profile", profile)
	cmd.Dir = filepath.Dir(exe)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("OpenRGB --profile %s: %v %s", profile, err, out)
	}
	return nil
}

func findOpenRGB() string {
	for _, dir := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")} {
		if p := filepath.Join(dir, "OpenRGB", "OpenRGB.exe"); fileExists(p) {
			return p
		}
	}
	for _, a := range installedApps() {
		if a.InstallLocation != "" && fileExists(filepath.Join(a.InstallLocation, "OpenRGB.exe")) {
			return filepath.Join(a.InstallLocation, "OpenRGB.exe")
		}
	}
	return ""
}
