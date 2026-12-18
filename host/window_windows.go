package main

import (
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// openAppWindow opens the UI as a standalone app window (Edge app mode, built into Windows 10/11).
func openAppWindow(url string) {
	cmd := exec.Command("cmd", "/c", "start", "", "msedge", "--app="+url, "--window-size=1180,760")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if cmd.Run() != nil {
		openURL(url) // no Edge: default browser
	}
}

type openFileName struct {
	structSize    uint32
	owner         uintptr
	instance      uintptr
	filter        *uint16
	customFilter  *uint16
	maxCustFilter uint32
	filterIndex   uint32
	file          *uint16
	maxFile       uint32
	fileTitle     *uint16
	maxFileTitle  uint32
	initialDir    *uint16
	title         *uint16
	flags         uint32
	fileOffset    uint16
	fileExtension uint16
	defExt        *uint16
	custData      uintptr
	hook          uintptr
	templateName  *uint16
	reserved      uintptr
	reserved2     uint32
	flagsEx       uint32
}

var getOpenFileName = windows.NewLazySystemDLL("comdlg32.dll").NewProc("GetOpenFileNameW")

func pickExe() (string, bool) {
	return pickFile("Jogos e launchers (*.exe)\x00*.exe\x00", "Escolha o executável do jogo ou launcher")
}

func pickEmulator() (string, bool) {
	return pickFile("Emulador (*.exe)\x00*.exe\x00", "1/2 · Escolha o executável do emulador de Switch")
}

func pickROM() (string, bool) {
	return pickFile("Jogos de Switch (*.nup;*.nsp;*.xci;*.nro)\x00*.nup;*.nsp;*.xci;*.nro\x00", "2/2 · Escolha qualquer jogo da pasta de jogos do emulador")
}

func pickImage() (string, bool) {
	return pickFile("Imagens (*.png;*.jpg;*.jpeg)\x00*.png;*.jpg;*.jpeg\x00", "Escolha a capa do jogo (de preferência em pé, 600x900)")
}

// pickFile shows the native "open file" dialog. filter uses the Win32 "label\0pattern\0" form.
func pickFile(filterSpec, titleText string) (string, bool) {
	runtime.LockOSThread() // the dialog runs its own message loop on this thread
	defer runtime.UnlockOSThread()
	// The Explorer-style dialog needs COM in single-threaded mode on its thread.
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED) == nil {
		defer windows.CoUninitialize()
	}
	buf := make([]uint16, 1024)
	filter := win32Filter(filterSpec)
	title, _ := windows.UTF16PtrFromString(titleText)
	owner, _, _ := getFgWindow.Call()
	ofn := openFileName{owner: owner, filter: &filter[0], file: &buf[0], maxFile: uint32(len(buf)), title: title,
		flags: 0x00001000 | 0x00000800 | 0x00080000 | 0x00000008} // FILEMUSTEXIST|PATHMUSTEXIST|EXPLORER|NOCHANGEDIR
	ofn.structSize = uint32(unsafe.Sizeof(ofn))
	if r, _, _ := getOpenFileName.Call(uintptr(unsafe.Pointer(&ofn))); r == 0 {
		return "", false
	}
	return windows.UTF16ToString(buf), true
}

type browseInfo struct {
	owner       uintptr
	root        uintptr
	displayName *uint16
	title       *uint16
	flags       uint32
	callback    uintptr
	lParam      uintptr
	image       int32
}

var (
	shBrowse     = windows.NewLazySystemDLL("shell32.dll").NewProc("SHBrowseForFolderW")
	shPathFromID = windows.NewLazySystemDLL("shell32.dll").NewProc("SHGetPathFromIDListW")
	coTaskFree   = windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree")
)

// pickFolder shows the Windows "choose a folder" dialog.
func pickFolder(title string) (string, bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED) == nil {
		defer windows.CoUninitialize()
	}
	name := make([]uint16, windows.MAX_PATH)
	t, _ := windows.UTF16PtrFromString(title)
	owner, _, _ := getFgWindow.Call()
	bi := browseInfo{owner: owner, displayName: &name[0], title: t, flags: 0x0001 | 0x0040} // RETURNONLYFSDIRS | NEWDIALOGSTYLE
	pidl, _, _ := shBrowse.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return "", false
	}
	defer coTaskFree.Call(pidl)
	buf := make([]uint16, 32768)
	if r, _, _ := shPathFromID.Call(pidl, uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		return "", false
	}
	return windows.UTF16ToString(buf), true
}
