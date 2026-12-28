//go:build cgo

// Package gamestream receives a game's picture and sound from the streaming service, with the same library the Android
// app uses (moonlight-common-c, GPL-3, the app's own submodule). One c_*.c file here builds one of its sources.
package gamestream

/*
#cgo CFLAGS: -O2 -DNDEBUG -DHAS_SOCKLEN_T=1 -w
#cgo CFLAGS: -I${SRCDIR}/../../app/src/main/jni/moonlight-core/moonlight-common-c
#cgo CFLAGS: -I${SRCDIR}/../../app/src/main/jni/moonlight-core/moonlight-common-c/src
#cgo CFLAGS: -I${SRCDIR}/../../app/src/main/jni/moonlight-core/moonlight-common-c/enet/include
#cgo CFLAGS: -I${SRCDIR}/../../app/src/main/jni/moonlight-core/moonlight-common-c/nanors
#cgo CFLAGS: -I${SRCDIR}/../../app/src/main/jni/moonlight-core/moonlight-common-c/nanors/deps/obl
#cgo windows LDFLAGS: -lws2_32 -lwinmm -static
#include <stdlib.h>
#include "Limelight.h"

int gsStart(const char* address, const char* version, const char* gfe, const char* rtsp, int codecs, PSTREAM_CONFIGURATION config);
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"
)

// Config is what the service answered to the launch, and what to ask from it.
type Config struct {
	Address, Version, GfeVersion, RTSP string
	Codecs                             int
	Width, Height, FPS, Kbps           int
	Key, IV                            [16]byte
	Video                              func(picture []byte, timestamp uint32) // H.264, one whole picture
	Audio                              func(opus []byte, length time.Duration)
	Ended                              func(code int) // the service closed it; not called by Stop
}

// The library keeps its state in globals: one game at a time.
var (
	mu      sync.Mutex // held while starting or stopping
	stateMu sync.RWMutex
	current *Config
	failure string
	length  time.Duration
)

var ErrBusy = errors.New("outro celular já está jogando pelo site neste PC")

// Start connects and returns once the game's picture is on its way.
func Start(c Config) error {
	mu.Lock()
	defer mu.Unlock()
	stateMu.Lock()
	if current != nil {
		stateMu.Unlock()
		return ErrBusy
	}
	current, failure = &c, ""
	stateMu.Unlock()
	var s []unsafe.Pointer
	str := func(v string) *C.char { p := C.CString(v); s = append(s, unsafe.Pointer(p)); return p }
	defer func() {
		for _, p := range s {
			C.free(p)
		}
	}()
	var sc C.STREAM_CONFIGURATION
	C.LiInitializeStreamConfiguration(&sc)
	sc.width, sc.height, sc.fps, sc.bitrate = C.int(c.Width), C.int(c.Height), C.int(c.FPS), C.int(c.Kbps)
	sc.packetSize, sc.streamingRemotely = 1392, C.STREAM_CFG_LOCAL
	sc.audioConfiguration = C.AUDIO_CONFIGURATION_STEREO
	sc.supportedVideoFormats = C.VIDEO_FORMAT_H264
	sc.encryptionFlags = C.ENCFLG_NONE // it never leaves this PC like this: the phone's connection has its own
	for i := range c.Key {
		sc.remoteInputAesKey[i], sc.remoteInputAesIv[i] = C.char(c.Key[i]), C.char(c.IV[i])
	}
	if r := C.gsStart(str(c.Address), str(c.Version), str(c.GfeVersion), str(c.RTSP), C.int(c.Codecs), &sc); r != 0 {
		stateMu.Lock()
		defer stateMu.Unlock()
		current = nil
		return fmt.Errorf("a transmissão não começou (%s, %d)", failure, int(r))
	}
	return nil
}

// Stop leaves the game running on the PC, like closing the app on a phone.
func Stop() {
	mu.Lock()
	defer mu.Unlock()
	stateMu.Lock()
	on := current != nil
	current = nil
	stateMu.Unlock()
	if on {
		C.LiStopConnection()
	}
}

func active() *Config { stateMu.RLock(); defer stateMu.RUnlock(); return current }

// Busy: a game is being sent to some phone.
func Busy() bool { return active() != nil }

// NeedKeyframe asks for a whole picture.
func NeedKeyframe() {
	if active() != nil {
		C.LiRequestIdrFrame()
	}
}

// Pad sends one controller's state. mask has a bit for every controller connected.
func Pad(index int, mask uint16, buttons uint32, lt, rt uint8, lx, ly, rx, ry int16) {
	if active() != nil {
		C.LiSendMultiControllerEvent(C.uint8_t(index), C.uint16_t(mask), C.int(buttons), C.uint8_t(lt), C.uint8_t(rt), C.short(lx), C.short(ly), C.short(rx), C.short(ry))
	}
}

//export gsVideo
func gsVideo(du C.PDECODE_UNIT) C.int {
	if c := active(); c != nil {
		b := make([]byte, 0, int(du.fullLength))
		for e := du.bufferList; e != nil; e = e.next {
			b = append(b, unsafe.Slice((*byte)(unsafe.Pointer(e.data)), int(e.length))...)
		}
		c.Video(b, uint32(du.rtpTimestamp))
	}
	return C.DR_OK
}

//export gsAudioInit
func gsAudioInit(rate, samples C.int) {
	if rate > 0 {
		length = time.Duration(samples) * time.Second / time.Duration(rate)
	}
}

//export gsAudio
func gsAudio(data *C.char, n C.int) {
	if c := active(); c != nil && data != nil && n > 0 { // data == nil: lost on the way
		c.Audio(C.GoBytes(unsafe.Pointer(data), n), length)
	}
}

//export gsStageFailed
func gsStageFailed(stage, code C.int) {
	stateMu.Lock()
	failure = fmt.Sprintf("%s: %d", C.GoString(C.LiGetStageName(stage)), int(code))
	stateMu.Unlock()
}

//export gsEnded
func gsEnded(code C.int) {
	if c := active(); c != nil {
		go c.Ended(int(code)) // it will call Stop, which can't run inside this callback
	}
}
