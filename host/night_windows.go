package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dxva2                   = windows.NewLazySystemDLL("dxva2.dll")
	numPhysicalMonitors     = dxva2.NewProc("GetNumberOfPhysicalMonitorsFromHMONITOR")
	getPhysicalMonitors     = dxva2.NewProc("GetPhysicalMonitorsFromHMONITOR")
	destroyPhysicalMonitors = dxva2.NewProc("DestroyPhysicalMonitors")
	setVCP                  = dxva2.NewProc("SetVCPFeature")
	getVCP                  = dxva2.NewProc("GetVCPFeatureAndVCPFeatureReply")
	enumDisplayMonitors     = user32.NewProc("EnumDisplayMonitors")
)

type physicalMonitor struct {
	h    windows.Handle
	desc [128]uint16
}

const (
	vcpBrightness = 0x10
	vcpPower      = 0xD6 // 1 = on, 4 = off (DPM)
)

// withMonitors calls f for every physical monitor reachable over DDC/CI.
func withMonitors(f func(i int, h windows.Handle)) int {
	var hmons []uintptr
	cb := syscall.NewCallback(func(hmon, hdc, rect, data uintptr) uintptr { hmons = append(hmons, hmon); return 1 })
	enumDisplayMonitors.Call(0, 0, cb, 0)
	n := 0
	for _, hm := range hmons {
		var count uint32
		if r, _, _ := numPhysicalMonitors.Call(hm, uintptr(unsafe.Pointer(&count))); r == 0 || count == 0 {
			continue
		}
		mons := make([]physicalMonitor, count)
		if r, _, _ := getPhysicalMonitors.Call(hm, uintptr(count), uintptr(unsafe.Pointer(&mons[0]))); r == 0 {
			continue
		}
		for _, m := range mons {
			f(n, m.h)
			n++
		}
		destroyPhysicalMonitors.Call(uintptr(count), uintptr(unsafe.Pointer(&mons[0])))
	}
	return n
}

// applyNight turns the PC "dark" (on) or back to normal (off): OpenRGB profile + monitor via DDC/CI.
// Brightness is also lowered first, so even a monitor that ignores the power-off command goes dim.
func applyNight(cfgPath string, n Night, on bool) error {
	var errs []error
	profile := n.Restore
	if on {
		profile = n.Profile
	}
	if profile != "" {
		if err := openRGBProfile(n.OpenRGBExe, profile); err != nil {
			errs = append(errs, err)
		}
	}

	saved := filepath.Join(filepath.Dir(cfgPath), "night-brightness.json")
	var levels []int
	if on {
		withMonitors(func(i int, h windows.Handle) {
			var kind, cur, max uint32
			if r, _, _ := getVCP.Call(uintptr(h), vcpBrightness, uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&cur)), uintptr(unsafe.Pointer(&max))); r == 0 {
				cur = 50 // no reply: restore to a sane middle value later
			}
			levels = append(levels, int(cur))
			setVCP.Call(uintptr(h), vcpBrightness, 0)
			setVCP.Call(uintptr(h), vcpPower, 4)
		})
		if b, err := json.Marshal(levels); err == nil {
			_ = os.WriteFile(saved, b, 0o600)
		}
	} else {
		if b, err := os.ReadFile(saved); err == nil {
			_ = json.Unmarshal(b, &levels)
		}
		withMonitors(func(i int, h windows.Handle) {
			setVCP.Call(uintptr(h), vcpPower, 1)
			lvl := 50
			if i < len(levels) {
				lvl = levels[i]
			}
			setVCP.Call(uintptr(h), vcpBrightness, uintptr(lvl))
		})
	}
	return errors.Join(errs...)
}

// openRGBProfile loads an OpenRGB profile. The OpenRGB CLI uses the running OpenRGB server when there is one.
func openRGBProfile(exe, profile string) error {
	if exe == "" {
		exe = findOpenRGB()
	}
	if exe == "" {
		return errors.New("OpenRGB não encontrado; escolha o OpenRGB.exe em Configurações › Modo noite")
	}
	cmd := exec.Command(exe, "--profile", profile)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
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
