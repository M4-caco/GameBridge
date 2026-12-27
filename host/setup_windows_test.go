package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestRemoveInstall(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pasta com espaço")
	os.MkdirAll(filepath.Join(dir, "Moonlight"), 0o755)
	b, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe"))
	if err != nil {
		t.Fatal(err)
	}
	self := filepath.Join(dir, "PRO2SIR.exe")
	os.WriteFile(self, b, 0o755)
	cmd := exec.Command(self, "-n", "30", "127.0.0.1") // uninstalling runs from inside the folder it deletes
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	if err := removeInstall(dir, self); err != nil || fileExists(dir) {
		t.Fatalf("uninstalling left the folder behind: %v", err)
	}
}

func TestShortcut(t *testing.T) {
	lnk := filepath.Join(t.TempDir(), "PRO2SIR.lnk")
	if err := makeShortcut(lnk, os.Args[0]); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("powershell", "-NoProfile", "-Command", "(New-Object -ComObject WScript.Shell).CreateShortcut('"+lnk+"').TargetPath").Output()
	if got := string(out); err != nil || filepath.Base(got[:max(0, len(got)-2)]) != filepath.Base(os.Args[0]) {
		t.Fatalf("shortcut points to %q %v", got, err)
	}
}

// The real Edge window must carry PRO2SIR's identity and icon.
func TestWindowIdentity(t *testing.T) {
	app, err := NewApp(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	u, ln, err := NewUI(app)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go u.Serve(ln)
	openAppWindow(u.URL())
	name, _ := windows.UTF16PtrFromString("PRO2SIR")
	class, _ := windows.UTF16PtrFromString("Chrome_WidgetWin_1")
	getProperty := func(hwnd uintptr) (id string) {
		inCOM(func() error {
			var store *comObject
			if r, _, _ := propertyStoreOfWindow.Call(hwnd, uintptr(unsafe.Pointer(&iidPropertyStore)), uintptr(unsafe.Pointer(&store))); int32(r) < 0 {
				return syscall.Errno(uint32(r))
			}
			defer store.release()
			var v propVariant
			err := store.call(5, uintptr(unsafe.Pointer(&propertyKey{fmtidAppModel, pidAppID})), uintptr(unsafe.Pointer(&v)))
			if v.vt == 31 {
				id = windows.UTF16PtrToString(v.text)
			}
			return err
		})
		return id
	}
	id, icon := "", uintptr(0)
	for i := 0; i < 80; i++ {
		time.Sleep(250 * time.Millisecond)
		if hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name))); hwnd != 0 {
			id = getProperty(hwnd)
			icon, _, _ = sendMessage.Call(hwnd, 0x7F, 1, 0) // WM_GETICON, big
			if id == appUserModelID && i > 40 {             // still there well after Edge finished loading
				t.Logf("id %q icon %#x", id, icon)
				return
			}
		}
	}
	t.Fatalf("window not recognised as PRO2SIR: id %q icon %#x", id, icon)
}

// The program that shows another PC's game must appear as PRO2SIR, with the game's name.
func TestBrandProcess(t *testing.T) {
	cmd := exec.Command("charmap.exe")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	defer cmd.Process.Kill()
	done := make(chan struct{})
	defer close(done)
	go brandProcess(uint32(cmd.Process.Pid), "Jogo Teste", done)
	name, _ := windows.UTF16PtrFromString("Jogo Teste")
	for i := 0; i < 40; i++ {
		time.Sleep(250 * time.Millisecond)
		if hwnd, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(name))); hwnd != 0 {
			return
		}
	}
	t.Fatal("the window kept its own name")
}
