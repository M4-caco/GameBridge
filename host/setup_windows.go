package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\PRO2SIR`
	innoKey      = `Software\Microsoft\Windows\CurrentVersion\Uninstall\{6F3B2C1A-8D47-4E8B-9A1F-2C5D7E9B0A13}_is1` // old Inno Setup installer
)

// installSelf copies this exe into the install folder and registers PRO2SIR for the current user.
func installSelf(o installOptions) error {
	if cfg, err := configPath(); err == nil {
		if url, _, ok := runningInstance(cfg); ok {
			askToQuit(url) // the running PRO2SIR closes itself; copyWithRetry waits for it
		}
	}
	dir := installDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Clean(self), filepath.Clean(installedExe())) {
		if err := copyWithRetry(self, installedExe()); err != nil {
			return fmt.Errorf("não consegui copiar o PRO2SIR (feche-o e tente de novo): %w", err)
		}
	}
	// leftovers of the old Inno Setup installer
	os.Remove(filepath.Join(dir, "unins000.exe"))
	os.Remove(filepath.Join(dir, "unins000.dat"))
	registry.DeleteKey(registry.CURRENT_USER, innoKey)

	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	exe := installedExe()
	k.SetStringValue("DisplayName", "PRO2SIR")
	k.SetStringValue("DisplayVersion", version)
	k.SetStringValue("Publisher", "PRO2SIR")
	k.SetStringValue("DisplayIcon", exe)
	k.SetStringValue("InstallLocation", dir)
	k.SetStringValue("UninstallString", `"`+exe+`" --uninstall`)
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	if st, err := os.Stat(exe); err == nil {
		k.SetDWordValue("EstimatedSize", uint32(st.Size()/1024))
	}
	k.Close()

	if err := shortcuts(exe, o.Desktop); err != nil {
		return err
	}
	return setAutostart(o.Autostart)
}

// shortcuts creates the Start menu entry (always) and the desktop icon (optional) with Windows' own COM object.
func shortcuts(exe string, desktop bool) error {
	ps := `$s=New-Object -ComObject WScript.Shell;` +
		`function L($p){$l=$s.CreateShortcut($p);$l.TargetPath='` + exe + `';$l.WorkingDirectory='` + filepath.Dir(exe) + `';$l.IconLocation='` + exe + `,0';$l.Save()};` +
		`L((Join-Path ([Environment]::GetFolderPath('Programs')) 'PRO2SIR.lnk'));`
	if desktop {
		ps += `L((Join-Path ([Environment]::GetFolderPath('Desktop')) 'PRO2SIR.lnk'));`
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("atalhos: %v %s", err, out)
	}
	return nil
}

// uninstall removes PRO2SIR (keeps the settings and covers in %AppData%\GameBridge).
func uninstall() error {
	if !messageBoxYesNo("Desinstalar o PRO2SIR?", "O PRO2SIR sai deste PC. Suas configurações ficam guardadas caso você instale de novo.") {
		return nil
	}
	if cfg, err := configPath(); err == nil {
		if url, _, ok := runningInstance(cfg); ok {
			askToQuit(url)
		}
	}
	setAutostart(false)
	registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
	for _, f := range []string{"Programs", "Desktop"} {
		out, _ := exec.Command("powershell.exe", "-NoProfile", "-Command", "[Environment]::GetFolderPath('"+f+"')").Output()
		os.Remove(filepath.Join(strings.TrimSpace(string(out)), "PRO2SIR.lnk"))
	}
	// this exe can't delete itself: a hidden cmd removes the folder a moment after we exit
	cmd := exec.Command("cmd.exe", "/c", "ping -n 3 127.0.0.1 >nul & rmdir /s /q \""+installDir()+"\"")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00000008}
	err := cmd.Start()
	time.Sleep(200 * time.Millisecond)
	return err
}

func messageBoxYesNo(title, text string) bool {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	r, _, _ := user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x04|0x20) // MB_YESNO|MB_ICONQUESTION
	return r == 6                                                                                                       // IDYES
}

// openSetupWindow shows the installer page in a small Edge app window (no tabs, no address bar).
func openSetupWindow(url string) {
	cmd := exec.Command("cmd", "/c", "start", "", "msedge", "--app="+url, "--window-size=860,600")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if cmd.Run() != nil {
		openURL(url)
	}
}
