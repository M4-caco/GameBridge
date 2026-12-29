package main

import (
	"errors"
	"log"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	setDisplayConfig            = user32.NewProc("SetDisplayConfig")
	queryDisplayConfig          = user32.NewProc("QueryDisplayConfig")
	getDisplayConfigBufferSizes = user32.NewProc("GetDisplayConfigBufferSizes")
	displayConfigGetDeviceInfo  = user32.NewProc("DisplayConfigGetDeviceInfo")
)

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
	if err := onlyScreen(virtual); err != nil {
		log.Printf("desligar o monitor: %v", err)
	}
}

// onlyScreen turns off every screen but name, until Windows arranges them again: nothing is saved.
func onlyScreen(name string) error {
	const onlyActive = 2 // QDC_ONLY_ACTIVE_PATHS
	var np, nm uint32
	if r, _, _ := getDisplayConfigBufferSizes.Call(onlyActive, uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&nm))); r != 0 {
		return windows.Errno(r)
	}
	if np == 0 || nm == 0 {
		return errors.New("nenhuma tela ligada")
	}
	paths, modes := make([]displayPath, np), make([][64]byte, nm)
	if r, _, _ := queryDisplayConfig.Call(onlyActive, uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&paths[0])), uintptr(unsafe.Pointer(&nm)), uintptr(unsafe.Pointer(&modes[0])), 0); r != 0 {
		return windows.Errno(r)
	}
	paths = paths[:np]
	kept := false
	for i := range paths {
		p := &paths[i]
		q := sourceName{kind: 1, size: uint32(unsafe.Sizeof(sourceName{})), adapter: p.sourceAdapter, id: p.sourceID}
		displayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&q)))
		if windows.UTF16ToString(q.name[:]) == name {
			kept = true
			continue
		}
		p.flags &^= 1 // DISPLAYCONFIG_PATH_ACTIVE
		p.sourceMode, p.targetMode = 0xffffffff, 0xffffffff
	}
	if !kept {
		return errors.New("a tela do jogo não está ligada")
	}
	// SDC_APPLY | SDC_USE_SUPPLIED_DISPLAY_CONFIG | SDC_ALLOW_CHANGES
	if r, _, _ := setDisplayConfig.Call(uintptr(np), uintptr(unsafe.Pointer(&paths[0])), uintptr(nm), uintptr(unsafe.Pointer(&modes[0])), 0x80|0x20|0x400); r != 0 {
		return windows.Errno(r)
	}
	return nil
}

// displayPath is DISPLAYCONFIG_PATH_INFO and sourceName is DISPLAYCONFIG_SOURCE_DEVICE_NAME.
type displayPath struct {
	sourceAdapter                      windows.LUID
	sourceID, sourceMode, sourceStatus uint32
	targetAdapter                      windows.LUID
	targetID, targetMode               uint32
	_                                  [32]byte
	flags                              uint32
}

type sourceName struct {
	kind, size uint32
	adapter    windows.LUID
	id         uint32
	name       [32]uint16
}
