//go:build windows

package main

import (
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Muting the PC's speakers through Core Audio (mmdeviceapi.h, endpointvolume.h). The numbers are the methods'
// places in IMMDeviceEnumerator, IMMDevice and IAudioEndpointVolume.

var (
	clsidDeviceEnum = windows.GUID{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidDeviceEnum   = windows.GUID{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidEndpointVol  = windows.GUID{Data1: 0x5CDF2C82, Data2: 0x841E, Data3: 0x4546, Data4: [8]byte{0x97, 0x22, 0x0C, 0xF7, 0x40, 0x78, 0x22, 0x9A}}

	sinkMu     sync.Mutex
	streamSink string // the default device while a phone streams: the virtual one, never muted
)

// mutedFile remembers which device PRO2SIR muted, so a crash or an update in between still gives the sound back.
func mutedFile() string {
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "GameBridge", "muted-device.txt")
}

// speakers runs f on the default playback device (or the one with this id) and its volume control.
func speakers(id string, f func(devID string, vol *comObject) error) error {
	return inCOM(func() error {
		en, err := newCOM(&clsidDeviceEnum, &iidDeviceEnum)
		if err != nil {
			return err
		}
		defer en.release()
		var dev *comObject
		if id == "" {
			const render, console = 0, 0
			err = en.call(4, render, console, uintptr(unsafe.Pointer(&dev)))
		} else {
			p, perr := windows.UTF16PtrFromString(id)
			if perr != nil {
				return perr
			}
			err = en.call(5, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&dev)))
		}
		if err != nil {
			return err
		}
		defer dev.release()
		var raw *uint16
		if err := dev.call(5, uintptr(unsafe.Pointer(&raw))); err != nil {
			return err
		}
		devID := windows.UTF16PtrToString(raw)
		windows.CoTaskMemFree(unsafe.Pointer(raw))
		var vol *comObject
		const clsctxAll = 23
		if err := dev.call(3, uintptr(unsafe.Pointer(&iidEndpointVol)), clsctxAll, 0, uintptr(unsafe.Pointer(&vol))); err != nil {
			return err
		}
		defer vol.release()
		return f(devID, vol)
	})
}

// noteStreamSink remembers the default device while someone streams.
func noteStreamSink() {
	speakers("", func(id string, _ *comObject) error {
		sinkMu.Lock()
		streamSink = id
		sinkMu.Unlock()
		return nil
	})
}

func muteSpeakers() error {
	return speakers("", func(id string, vol *comObject) error {
		sinkMu.Lock()
		still := id == streamSink
		sinkMu.Unlock()
		if still {
			return errStillStreamSink
		}
		var muted int32
		if err := vol.call(15, uintptr(unsafe.Pointer(&muted))); err != nil {
			return err
		}
		if muted != 0 {
			return nil // muted by the owner: not ours to give back
		}
		// written first: if it can't be, the sound is never muted, rather than muted for good
		if err := os.WriteFile(mutedFile(), []byte(id), 0o600); err != nil {
			return err
		}
		if err := vol.call(14, 1, 0); err != nil {
			os.Remove(mutedFile())
			return err
		}
		return nil
	})
}

func unmuteSpeakers() error {
	b, err := os.ReadFile(mutedFile())
	if err != nil {
		return nil // nothing muted by us
	}
	err = speakers(string(b), func(_ string, vol *comObject) error { return vol.call(14, 0, 0) })
	os.Remove(mutedFile()) // a device that is gone can't be given back: don't keep trying
	return err
}
