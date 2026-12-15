package main

import (
	"unicode/utf16"
	"unsafe"
)

// Win32 SendInput structures, kept platform-neutral so their amd64 layout is unit-tested on any OS.
type keyboardInput struct {
	typ   uint32
	_     uint32
	vk    uint16
	scan  uint16
	flags uint32
	time  uint32
	extra uintptr
	_     [8]byte // pad to sizeof(INPUT) = 40 on amd64
}

type mouseInput struct {
	typ       uint32
	_         uint32
	dx, dy    int32
	mouseData uint32
	flags     uint32
	time      uint32
	extra     uintptr
}

const (
	inputMouse    = 0
	inputKeyboard = 1

	keyeventfExtended = 0x0001
	keyeventfKeyUp    = 0x0002
	keyeventfScancode = 0x0008

	mouseeventfMove       = 0x0001
	mouseeventfLeftDown   = 0x0002
	mouseeventfLeftUp     = 0x0004
	mouseeventfRightDown  = 0x0008
	mouseeventfRightUp    = 0x0010
	mouseeventfMiddleDown = 0x0020
	mouseeventfMiddleUp   = 0x0040
	mouseeventfWheel      = 0x0800
)

// Set-1 scan codes. Games using DirectInput/Raw Input read scan codes, not virtual keys.
// Values >= 0xE000 are extended keys (E0 prefix).
var scanCodes = map[string]uint16{
	"ESC": 0x01, "1": 0x02, "2": 0x03, "3": 0x04, "4": 0x05, "5": 0x06, "6": 0x07, "7": 0x08, "8": 0x09, "9": 0x0A, "0": 0x0B,
	"TAB": 0x0F, "Q": 0x10, "W": 0x11, "E": 0x12, "R": 0x13, "T": 0x14, "Y": 0x15, "U": 0x16, "I": 0x17, "O": 0x18, "P": 0x19,
	"ENTER": 0x1C, "LCTRL": 0x1D, "A": 0x1E, "S": 0x1F, "D": 0x20, "F": 0x21, "G": 0x22, "H": 0x23, "J": 0x24, "K": 0x25, "L": 0x26,
	"LSHIFT": 0x2A, "Z": 0x2C, "X": 0x2D, "C": 0x2E, "V": 0x2F, "B": 0x30, "N": 0x31, "M": 0x32,
	"LALT": 0x38, "SPACE": 0x39, "F1": 0x3B, "F2": 0x3C, "F3": 0x3D, "F4": 0x3E, "F5": 0x3F, "F6": 0x40,
	"F7": 0x41, "F8": 0x42, "F9": 0x43, "F10": 0x44, "F11": 0x57, "F12": 0x58, "BACKSPACE": 0x0E,
	"UP": 0xE048, "DOWN": 0xE050, "LEFT": 0xE04B, "RIGHT": 0xE04D, "RCTRL": 0xE01D, "RALT": 0xE038,
}

// mouseFlags returns (downFlags, upFlags, wheelDelta) for mouse "keys".
func mouseFlags(k string) (down, up uint32, wheel int32, ok bool) {
	switch k {
	case "LMB":
		return mouseeventfLeftDown, mouseeventfLeftUp, 0, true
	case "RMB":
		return mouseeventfRightDown, mouseeventfRightUp, 0, true
	case "MMB":
		return mouseeventfMiddleDown, mouseeventfMiddleUp, 0, true
	case "WHEELUP":
		return mouseeventfWheel, 0, 120, true
	case "WHEELDOWN":
		return mouseeventfWheel, 0, -120, true
	}
	return 0, 0, 0, false
}

// buildInputs converts a mapper Output into SendInput records (40 bytes each).
func buildInputs(o Output) [][40]byte {
	var recs [][40]byte
	put := func(v any) {
		var r [40]byte
		switch x := v.(type) {
		case keyboardInput:
			r = *(*[40]byte)(unsafe.Pointer(&x))
		case mouseInput:
			r = *(*[40]byte)(unsafe.Pointer(&x))
		}
		recs = append(recs, r)
	}
	key := func(k string, release bool) {
		if d, u, w, ok := mouseFlags(k); ok {
			if release && u == 0 {
				return // wheel has no release
			}
			f := d
			if release {
				f = u
			}
			put(mouseInput{typ: inputMouse, flags: f, mouseData: uint32(w)})
			return
		}
		sc, ok := scanCodes[k]
		if !ok {
			return
		}
		f := uint32(keyeventfScancode)
		if sc >= 0xE000 {
			f |= keyeventfExtended
		}
		if release {
			f |= keyeventfKeyUp
		}
		put(keyboardInput{typ: inputKeyboard, scan: sc & 0xFF, flags: f})
	}
	for _, k := range o.Up {
		key(k, true)
	}
	for _, k := range o.Down {
		key(k, false)
	}
	if o.DX != 0 || o.DY != 0 {
		put(mouseInput{typ: inputMouse, dx: int32(o.DX), dy: int32(o.DY), flags: mouseeventfMove})
	}
	return recs
}

// win32Filter encodes an OPENFILENAME filter ("label\x00pattern\x00..."). It contains NULs on purpose,
// which windows.StringToUTF16 rejects, and must end with a double NUL.
func win32Filter(spec string) []uint16 {
	return append(utf16.Encode([]rune(spec)), 0, 0)
}
