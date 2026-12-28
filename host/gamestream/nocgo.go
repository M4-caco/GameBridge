//go:build !cgo

package gamestream

import (
	"errors"
	"time"
)

// Without a C compiler everything but playing on the page still builds. The builds we publish always have one.

type Config struct {
	Address, Version, GfeVersion, RTSP string
	Codecs                             int
	Width, Height, FPS, Kbps           int
	Key, IV                            [16]byte
	Video                              func([]byte, uint32)
	Audio                              func([]byte, time.Duration)
	Ended                              func(int)
}

var ErrBusy = errors.New("ocupado")

func Start(Config) error {
	return errors.New("esta versão foi montada sem a parte que joga pelo site")
}
func Stop()                                                             {}
func Busy() bool                                                        { return false }
func NeedKeyframe()                                                     {}
func Pad(int, uint16, uint32, uint8, uint8, int16, int16, int16, int16) {}
