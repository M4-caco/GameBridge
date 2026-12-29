package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var setDisplayConfig = user32.NewProc("SetDisplayConfig")

// liveMonitors turns the PC's own monitors on or off in the middle of a game, which stays on the phone's screen. Does
// nothing when there is no such screen (nobody is playing).
func liveMonitors(on bool) {
	virtual := ""
	for _, d := range displays() {
		if d.Virtual {
			virtual = d.Name
		}
	}
	if virtual == "" {
		return
	}
	apply := func(name string, m devMode) {
		changeDisplay.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))), uintptr(unsafe.Pointer(&m)), 0, 0x10000001, 0) // CDS_NORESET | CDS_UPDATEREGISTRY
	}
	if on {
		was, ok := currentMode(virtual)
		setDisplayConfig.Call(0, 0, 0, 0, 0x84) // SDC_APPLY | SDC_TOPOLOGY_EXTEND: the monitors as Windows remembers them
		time.Sleep(500 * time.Millisecond)
		if now, _ := currentMode(virtual); ok && (now.w != was.w || now.h != was.h) { // the game's screen keeps its size
			was.fields = 0x180000 // DM_PELSWIDTH | DM_PELSHEIGHT
			apply(virtual, was)
			changeDisplay.Call(0, 0, 0, 0, 0)
		}
		makePrimary(virtual)
		return
	}
	makePrimary(virtual)
	for _, d := range displays() {
		if !d.Virtual {
			m := devMode{size: uint16(unsafe.Sizeof(devMode{})), fields: 0x180020} // with DM_POSITION, a screen of size 0 is one that is off
			apply(d.Name, m)
		}
	}
	changeDisplay.Call(0, 0, 0, 0, 0)
}
