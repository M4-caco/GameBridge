package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\PRO2SIR`
	innoKey      = `Software\Microsoft\Windows\CurrentVersion\Uninstall\{6F3B2C1A-8D47-4E8B-9A1F-2C5D7E9B0A13}_is1` // old Inno Setup installer
)

// closeRunning asks the PRO2SIR that is open, if any, to close itself.
func closeRunning() {
	if cfg, err := configPath(); err == nil {
		if url, _, ok := runningInstance(cfg); ok {
			askToQuit(url)
		}
	}
}

// installSelf copies this exe into the install folder and registers PRO2SIR for the current user.
func installSelf(o installOptions) error {
	closeRunning() // copyWithRetry waits for it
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

// shortcuts creates the Start menu entry (always) and the desktop icon (optional).
func shortcuts(exe string, desktop bool) error {
	places := []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs}
	if desktop {
		places = append(places, windows.FOLDERID_Desktop)
	}
	for _, id := range places {
		dir, err := windows.KnownFolderPath(id, 0)
		if err == nil {
			err = makeShortcut(filepath.Join(dir, "PRO2SIR.lnk"), exe)
		}
		if err != nil {
			return fmt.Errorf("atalhos: %w", err)
		}
	}
	return nil
}

// uninstall removes PRO2SIR (keeps the settings and covers in %AppData%\GameBridge).
func uninstall() error {
	if !messageBoxYesNo("Desinstalar o PRO2SIR?", "O PRO2SIR sai deste PC. Suas configurações ficam guardadas caso você instale de novo.") {
		return nil
	}
	closeRunning()
	setAutostart(false)
	registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs, windows.FOLDERID_Desktop} {
		if dir, err := windows.KnownFolderPath(id, 0); err == nil {
			os.Remove(filepath.Join(dir, "PRO2SIR.lnk"))
		}
	}
	return removeInstall(installDir(), selfExe())
}

// removeInstall deletes the install folder. Windows doesn't delete a running exe but lets it be moved, so self goes
// to the temp folder first.
func removeInstall(dir, self string) (err error) {
	os.Chdir(os.TempDir())
	os.Rename(self, filepath.Join(os.TempDir(), "PRO2SIR-desinstalado.exe"))
	for i := 0; i < 40; i++ { // the PRO2SIR in the tray may still be closing
		if err = os.RemoveAll(dir); err == nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

func messageBoxYesNo(title, text string) bool {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	r, _, _ := user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x04|0x20|0x10000|0x40000) // MB_YESNO|MB_ICONQUESTION|MB_SETFOREGROUND|MB_TOPMOST: a tray click must not open it behind the game
	return r == 6                                                                                                       // IDYES
}

// openSetupWindow shows the installer page in a small Edge app window (no tabs, no address bar).
func openSetupWindow(url string) {
	openEdge(url, "860,600")
}
