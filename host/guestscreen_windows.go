package main

import (
	"log"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	enumDisplayDevices  = user32.NewProc("EnumDisplayDevicesW")
	enumDisplaySettings = user32.NewProc("EnumDisplaySettingsW")
	changeDisplay       = user32.NewProc("ChangeDisplaySettingsExW")
	getWindowLong       = user32.NewProc("GetWindowLongPtrW")
	getLayered          = user32.NewProc("GetLayeredWindowAttributes")
	getWindowRect       = user32.NewProc("GetWindowRect")
	setWindowPos        = user32.NewProc("SetWindowPos")
	isIconic            = user32.NewProc("IsIconic")
	isZoomed            = user32.NewProc("IsZoomed")
	showWindowAsync     = user32.NewProc("ShowWindowAsync")
	setWindowPlacement  = user32.NewProc("SetWindowPlacement")
	setThreadDpi        = user32.NewProc("SetThreadDpiAwarenessContext")
	perMonitorV2        = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	enumCurrent         = uintptr(0xFFFFFFFF)
	enumWindows         = user32.NewProc("EnumWindows")
	postMessage         = user32.NewProc("PostMessageW")
	setForeground       = user32.NewProc("SetForegroundWindow")
	bringToTop          = user32.NewProc("BringWindowToTop")
	attachInput         = user32.NewProc("AttachThreadInput")
	isHungApp           = user32.NewProc("IsHungAppWindow")
	getLastInput        = user32.NewProc("GetLastInputInfo")

	// The list is a global on purpose: Windows calls back while Go may be moving this goroutine's stack, so a pointer
	// to a local list would go stale and the windows would be lost.
	listMu       sync.Mutex
	listed       []uintptr
	windowListed = syscall.NewCallback(func(h, _ uintptr) uintptr { listed = append(listed, h); return 1 })
)

// physicalPixels makes this goroutine see every screen in its own real pixels, until the returned function is called.
func physicalPixels() func() {
	runtime.LockOSThread()
	old, _, _ := setThreadDpi.Call(perMonitorV2)
	return func() { setThreadDpi.Call(old); runtime.UnlockOSThread() }
}

type displayDevice struct {
	size    uint32
	name    [32]uint16
	text    [128]uint16
	flags   uint32
	id, key [128]uint16
}

type devMode struct { // DEVMODEW, the display half
	device             [32]uint16
	spec, driver, size uint16
	extra              uint16
	fields             uint32
	x, y               int32
	_                  [2]uint32
	_                  [5]int16
	_                  [32]uint16
	_                  uint16
	bits, w, h         uint32
	_                  [10]uint32
}

func currentMode(name string) (m devMode, ok bool) {
	m.size = uint16(unsafe.Sizeof(m))
	r, _, _ := enumDisplaySettings.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))), enumCurrent, uintptr(unsafe.Pointer(&m)))
	return m, r != 0
}

// displays are the screens that are on. The virtual one is the streaming service's.
func displays() (out []display) {
	for i := uintptr(0); ; i++ {
		d := displayDevice{}
		d.size = uint32(unsafe.Sizeof(d))
		if r, _, _ := enumDisplayDevices.Call(0, i, uintptr(unsafe.Pointer(&d)), 0); r == 0 {
			return out
		}
		if d.flags&1 == 0 { // not part of the desktop
			continue
		}
		name := windows.UTF16ToString(d.name[:])
		if m, ok := currentMode(name); ok {
			out = append(out, display{Name: name, Rect: rect{m.x, m.y, m.x + int32(m.w), m.y + int32(m.h)},
				Virtual: strings.Contains(windows.UTF16ToString(d.text[:]), "SudoMaker"), Primary: d.flags&4 != 0})
		}
	}
}

// makePrimary makes name the main screen. The main one is at 0,0: all of them move together.
func makePrimary(name string) {
	home, ok := currentMode(name)
	if !ok {
		return
	}
	for _, d := range displays() {
		m, ok := currentMode(d.Name)
		if !ok {
			return
		}
		m.fields, m.x, m.y = 0x20, m.x-home.x, m.y-home.y // DM_POSITION
		how := uintptr(0x10000001)                        // CDS_NORESET | CDS_UPDATEREGISTRY: applied together, below
		if d.Name == name {
			how |= 0x10 // CDS_SET_PRIMARY
		}
		changeDisplay.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(d.Name))), uintptr(unsafe.Pointer(&m)), 0, how, 0)
	}
	changeDisplay.Call(0, 0, 0, 0, 0)
}

// frame is what is seen of a window, without the invisible border around it.
func frame(h uintptr) (r rect) {
	if windows.DwmGetWindowAttribute(windows.HWND(h), 9, unsafe.Pointer(&r), 16) != nil { // DWMWA_EXTENDED_FRAME_BOUNDS
		getWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	}
	return r
}

func allWindows() []uintptr {
	listMu.Lock()
	defer listMu.Unlock()
	listed = nil
	enumWindows.Call(windowListed, 0)
	return listed
}

// windowsOpen lists the windows someone looking at the screens would see, topmost first.
func windowsOpen() (out []window) {
	known := map[uint32]process{}
	for _, h := range allWindows() {
		if !windows.IsWindowVisible(windows.HWND(h)) {
			continue
		}
		if r, _, _ := isIconic.Call(h); r != 0 {
			continue
		}
		style, _, _ := getWindowLong.Call(h, ^uintptr(19)) // GWL_EXSTYLE (-20)
		if style&(0x20|0x80|0x8000000) != 0 {              // click-through, tool window (taskbar, tips), never focused (overlays)
			continue
		}
		if style&0x80000 != 0 { // layered: drawn by itself (an overlay), or fully transparent
			alpha, flags := byte(0), uint32(0)
			if r, _, _ := getLayered.Call(h, 0, uintptr(unsafe.Pointer(&alpha)), uintptr(unsafe.Pointer(&flags))); r == 0 || flags&2 != 0 && alpha == 0 {
				continue
			}
		}
		cloaked := uint32(0)
		windows.DwmGetWindowAttribute(windows.HWND(h), 14, unsafe.Pointer(&cloaked), 4) // hidden by Windows itself
		class := make([]uint16, 64)
		windows.GetClassName(windows.HWND(h), &class[0], 64)
		if cloaked != 0 || slices.Contains([]string{"Progman", "WorkerW"}, windows.UTF16ToString(class)) { // the desktop
			continue
		}
		w := window{ID: h, Rect: frame(h)}
		if w.Rect.area() == 0 {
			continue
		}
		windows.GetWindowThreadProcessId(windows.HWND(h), &w.PID)
		p, ok := known[w.PID]
		if !ok {
			p = lookProcess(w.PID)
			known[w.PID] = p
		}
		w.Exe, w.Started, w.Clicked = p.exe, p.started, p.clicked
		out = append(out, w)
	}
	return out
}

func lookProcess(pid uint32) (p process) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return p
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
		p.exe = windows.UTF16ToString(buf[:n])
	}
	var born, a, b, c windows.Filetime
	if windows.GetProcessTimes(h, &born, &a, &b, &c) == nil {
		p.started = time.Unix(0, born.Nanoseconds())
	}
	var info windows.PROCESS_BASIC_INFORMATION
	if windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil) == nil {
		switch strings.ToLower(exeName(exeOf(uint32(info.InheritedFromUniqueProcessId)))) {
		case "explorer.exe", "svchost.exe", "sihost.exe": // the last two: apps from the Microsoft Store
			p.clicked = true
		}
	}
	return p
}

func exeOf(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// finish closes what is still running of the game: asks its windows first, as the X does, and ends it if it stays.
func (g *openGame) finish() error {
	for try := 0; ; try++ {
		left := g.running()
		if len(left) == 0 {
			return nil
		}
		if try == 0 {
			for _, h := range allWindows() {
				pid := uint32(0)
				windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
				if slices.Contains(left, pid) && windows.IsWindowVisible(windows.HWND(h)) {
					postMessage.Call(h, 0x10, 0, 0) // WM_CLOSE
				}
			}
		} else if try >= 5 {
			for _, pid := range left {
				if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid); err == nil {
					windows.TerminateProcess(h, 1)
					windows.CloseHandle(h)
				}
			}
		}
		if try == 8 {
			return errWontClose
		}
		time.Sleep(time.Second)
	}
}

// running lists the game's programs that are open now.
func (g *openGame) running() (pids []uint32) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	g.mu.Lock()
	defer g.mu.Unlock()
	e := windows.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID != uint32(os.Getpid()) && g.ours(e.ProcessID, lookProcess(e.ProcessID)) {
			pids = append(pids, e.ProcessID)
		}
	}
	return pids
}

func running(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	code := uint32(0)
	return windows.GetExitCodeProcess(h, &code) == nil && code == 259 // STILL_ACTIVE
}

// moveWindow puts what is seen of the window exactly at r, without taking the focus. hard: a game that holds its screen
// for itself only lets go of it minimized, and takes the one it is over when it comes back.
// A window of a program running as administrator doesn't obey ("access denied").
func moveWindow(h uintptr, r rect, hard bool) error {
	if z, _, _ := isZoomed.Call(h); z != 0 {
		showWindowAsync.Call(h, 4) // SW_SHOWNOACTIVATE: out of maximized
	}
	var full rect
	getWindowRect.Call(h, uintptr(unsafe.Pointer(&full)))
	seen := frame(h)
	if hard {
		showWindowAsync.Call(h, 6) // SW_MINIMIZE
		time.Sleep(500 * time.Millisecond)
		p := windowPlacement{size: uint32(unsafe.Sizeof(windowPlacement{})), show: 6, normal: r}
		setWindowPlacement.Call(h, uintptr(unsafe.Pointer(&p)))
		showWindowAsync.Call(h, 9) // SW_RESTORE
		time.Sleep(500 * time.Millisecond)
	}
	r = rect{r.L + full.L - seen.L, r.T + full.T - seen.T, r.R + full.R - seen.R, r.B + full.B - seen.B}
	if ok, _, err := setWindowPos.Call(h, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), 0x4214); ok == 0 { // NOZORDER, NOACTIVATE, NOOWNERZORDER, ASYNC
		return err
	}
	return nil
}

type windowPlacement struct { // WINDOWPLACEMENT
	size, flags, show uint32
	_                 [4]int32
	normal            rect
}

// foregroundPID is the process of the focused window (0: none).
func foregroundPID() (pid uint32) {
	if h, _, _ := getFgWindow.Call(); h != 0 {
		windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
	}
	return pid
}

func minimized(h uintptr) bool { r, _, _ := isIconic.Call(h); return r != 0 }

// focusWindow brings the window to the front with the keyboard focus. Windows only lets the program that has the focus
// give it away, so this joins that program's input queue for the moment of the switch.
func focusWindow(h uintptr) error {
	if minimized(h) {
		showWindowAsync.Call(h, 9) // SW_RESTORE
	}
	runtime.LockOSThread() // the queue is joined by this thread: every call below must run on it
	defer runtime.UnlockOSThread()
	me := windows.GetCurrentThreadId()
	if fg, _, _ := getFgWindow.Call(); fg != 0 {
		if hung, _, _ := isHungApp.Call(fg); hung == 0 { // joining a frozen program's queue would freeze this one
			if from, _ := windows.GetWindowThreadProcessId(windows.HWND(fg), nil); from != 0 && from != me {
				if ok, _, err := attachInput.Call(uintptr(me), uintptr(from), 1); ok == 0 {
					log.Printf("jogo: não deu para juntar a fila de entrada: %v", err)
				} else {
					defer attachInput.Call(uintptr(me), uintptr(from), 0)
				}
			}
		}
	}
	bringToTop.Call(h)
	if ok, _, err := setForeground.Call(h); ok == 0 {
		return err
	}
	return nil
}

// userIdle is how long since someone last used the PC's own keyboard or mouse (the phone's touches count too).
func userIdle() time.Duration {
	info := struct{ size, time uint32 }{size: 8}
	if ok, _, _ := getLastInput.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 0
	}
	return time.Duration(uint32(windows.DurationSinceBoot()/time.Millisecond)-info.time) * time.Millisecond // 32-bit ticks wrap together
}
