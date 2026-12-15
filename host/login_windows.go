package main

import (
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var credPrompt = windows.NewLazySystemDLL("credui.dll").NewProc("CredUIPromptForCredentialsW")

type creduiInfo struct {
	cbSize  uint32
	parent  uintptr
	message *uint16
	caption *uint16
	banner  uintptr
}

// askLogin shows the standard Windows credentials dialog. ok=false means the user cancelled.
func askLogin(user, message string) (string, string, bool) {
	msg, _ := windows.UTF16PtrFromString(message)
	capt, _ := windows.UTF16PtrFromString("GameBridge - entrar no Sunshine")
	target, _ := windows.UTF16PtrFromString("GameBridge Sunshine")
	info := creduiInfo{message: msg, caption: capt}
	info.cbSize = uint32(unsafe.Sizeof(info))
	u := make([]uint16, 514)
	copy(u, windows.StringToUTF16(user))
	p := make([]uint16, 257)
	defer func() { clear(p) }() // don't leave the password in memory
	var save int32
	const flags = 0x40000 | 0x80 | 0x2 | 0x8 // GENERIC_CREDENTIALS | ALWAYS_SHOW_UI | DO_NOT_PERSIST | EXCLUDE_CERTIFICATES
	r, _, _ := credPrompt.Call(uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(target)), 0, 0,
		uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)),
		uintptr(unsafe.Pointer(&save)), flags)
	if r != 0 {
		return "", "", false
	}
	return windows.UTF16ToString(u), windows.UTF16ToString(p), true
}

// loginSunshine asks for the Sunshine web login until it works (or the user cancels),
// then stores it DPAPI-encrypted. Returns the updated config.
func loginSunshine(path string, c Config) (Config, error) {
	msg := "Digite o usuário e a senha que você criou no painel do Sunshine (https://localhost:47990)."
	for attempt := 0; attempt < 5; attempt++ {
		user, pass, ok := askLogin(c.SunshineUser, msg)
		if !ok {
			return c, errors.New("login cancelado")
		}
		s, err := NewSunshine(c.SunshineURL, user, pass)
		if err != nil {
			return c, err
		}
		if err := s.Ping(); err != nil {
			if strings.Contains(err.Error(), "401") {
				msg = "Usuário ou senha incorretos. Tente de novo."
			} else {
				msg = "Não consegui falar com o Sunshine. Ele está aberto? (" + err.Error() + ")"
			}
			continue
		}
		enc, err := protect(pass)
		if err != nil {
			return c, err
		}
		c.SunshineUser, c.SunshinePassword = user, enc
		return c, SaveConfig(path, c)
	}
	return c, errors.New("não foi possível entrar no Sunshine")
}
