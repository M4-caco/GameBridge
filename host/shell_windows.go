package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// appUserModelID is PRO2SIR's identity for the taskbar and docks: the window belongs to Edge, so without it the
// window shows up as Edge, with Edge's icon.
const appUserModelID = "PRO2SIR"

func selfExe() string { p, _ := os.Executable(); return p }

type comObject struct{ vtbl *[32]uintptr }

//go:uintptrescapes
func (o *comObject) call(method int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.vtbl[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return syscall.Errno(uint32(r))
	}
	return nil
}

func (o *comObject) release() { o.call(2) }

func (o *comObject) query(iid *windows.GUID) (out *comObject, err error) {
	err = o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, err
}

var (
	clsidShellLink   = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLink     = windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile   = windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPropertyStore = windows.GUID{Data1: 0x886D8EEB, Data2: 0x8CF2, Data3: 0x4446, Data4: [8]byte{0x8D, 0x02, 0xCD, 0xBA, 0x1D, 0xBD, 0xCF, 0x99}}
	fmtidAppModel    = windows.GUID{Data1: 0x9F4C2855, Data2: 0x9F79, Data3: 0x4B39, Data4: [8]byte{0xA8, 0xD0, 0xE1, 0xD4, 0x2D, 0xE1, 0xD5, 0xF3}}

	coCreateInstance      = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	propertyStoreOfWindow = windows.NewLazySystemDLL("shell32.dll").NewProc("SHGetPropertyStoreForWindow")
	findWindow            = user32.NewProc("FindWindowW")
	sendMessage           = user32.NewProc("SendMessageW")
	setWindowText         = user32.NewProc("SetWindowTextW")
	extractIcons          = user32.NewProc("PrivateExtractIconsW")
)

// Properties of System.AppUserModel (propkey.h).
const (
	pidRelaunchCommand = 2
	pidRelaunchIcon    = 3
	pidRelaunchName    = 4
	pidAppID           = 5
)

type propertyKey struct {
	fmtid windows.GUID
	pid   uint32
}

type propVariant struct {
	vt    uint16
	_     [3]uint16
	text  *uint16
	_pad8 uintptr
}

func setAppProperty(store *comObject, pid uint32, text string) error {
	t, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return err
	}
	return store.call(6, uintptr(unsafe.Pointer(&propertyKey{fmtidAppModel, pid})), uintptr(unsafe.Pointer(&propVariant{vt: 31, text: t}))) // VT_LPWSTR
}

// inCOM runs f on a thread ready for COM.
func inCOM(f func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED) == nil {
		defer windows.CoUninitialize()
	}
	return f()
}

// makeShortcut writes a .lnk to exe that belongs to PRO2SIR's window.
func makeShortcut(lnk, exe string) error {
	return inCOM(func() error {
		var link *comObject
		if r, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1, uintptr(unsafe.Pointer(&iidShellLink)), uintptr(unsafe.Pointer(&link))); int32(r) < 0 {
			return syscall.Errno(uint32(r))
		}
		defer link.release()
		target, _ := windows.UTF16PtrFromString(exe)
		dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
		file, err := windows.UTF16PtrFromString(lnk)
		if err != nil {
			return err
		}
		if err := link.call(20, uintptr(unsafe.Pointer(target))); err != nil { // SetPath
			return err
		}
		link.call(9, uintptr(unsafe.Pointer(dir)))        // SetWorkingDirectory
		link.call(17, uintptr(unsafe.Pointer(target)), 0) // SetIconLocation
		if store, err := link.query(&iidPropertyStore); err == nil {
			setAppProperty(store, pidAppID, appUserModelID)
			store.call(7) // Commit
			store.release()
		}
		disk, err := link.query(&iidPersistFile)
		if err != nil {
			return err
		}
		defer disk.release()
		return disk.call(6, uintptr(unsafe.Pointer(file)), 1) // Save
	})
}

// brandWindow gives the Edge window with this title PRO2SIR's own icon and identity. The page was just requested,
// so the window may still be opening. The icon lives as long as this process.
func brandWindow(title string) {
	name, _ := windows.UTF16PtrFromString(title)
	class, _ := windows.UTF16PtrFromString("Chrome_WidgetWin_1")
	for i := 0; i < 60; i++ {
		if hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name))); hwnd != 0 {
			setWindowIdentity(hwnd, installedExe())
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// brandProcess makes every window of the program that shows another PC's game look like PRO2SIR, with the game's name.
// That program opens more than one while it connects, so this goes on until it closes.
func brandProcess(pid uint32, title string, done <-chan struct{}) {
	name, _ := windows.UTF16PtrFromString(title)
	branded := map[windows.HWND]bool{}
	each := syscall.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var owner uint32
		if windows.GetWindowThreadProcessId(hwnd, &owner); owner == pid && windows.IsWindowVisible(hwnd) {
			if !branded[hwnd] {
				branded[hwnd] = true
				setWindowIdentity(uintptr(hwnd), installedExe())
			}
			setWindowText.Call(uintptr(hwnd), uintptr(unsafe.Pointer(name)))
		}
		return 1
	})
	for {
		windows.EnumWindows(each, nil)
		select {
		case <-done:
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func setWindowIdentity(hwnd uintptr, exe string) {
	self, _ := windows.UTF16PtrFromString(selfExe())
	for kind, size := range []uintptr{32, 256} { // ICON_SMALL, ICON_BIG (docks ask for a large one)
		var icon uintptr
		extractIcons.Call(uintptr(unsafe.Pointer(self)), 0, size, size, uintptr(unsafe.Pointer(&icon)), 0, 1, 0)
		if icon != 0 {
			sendMessage.Call(hwnd, 0x80, uintptr(kind), icon) // WM_SETICON
		}
	}
	inCOM(func() error {
		var store *comObject
		if r, _, _ := propertyStoreOfWindow.Call(hwnd, uintptr(unsafe.Pointer(&iidPropertyStore)), uintptr(unsafe.Pointer(&store))); int32(r) < 0 {
			return syscall.Errno(uint32(r))
		}
		defer store.release()
		setAppProperty(store, pidRelaunchCommand, `"`+exe+`"`) // pinning the window pins PRO2SIR, not Edge
		setAppProperty(store, pidRelaunchName, "PRO2SIR")
		setAppProperty(store, pidRelaunchIcon, exe+",0")
		return setAppProperty(store, pidAppID, appUserModelID) // last: this one makes the taskbar look again
	})
}
