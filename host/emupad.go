package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The Switch emulators that come from yuzu (Eden, Fritchii, Citron…) keep player 1's buttons in the same file. This
// points them at the Xbox controller the streaming service creates, which is what every phone's controller becomes.

const (
	emuPadXbox     = "xbox"     // the letters printed on the controller: A is A
	emuPadNintendo = "nintendo" // the places on a Switch: A is the one on the right
	emuPadOther    = "other"
)

// virtualPadGUID is how SDL calls that controller; port 0 is the first one.
const virtualPadGUID = "port:0,guid:030000005e0400008e02000014017801"

// emuPadFile is where the emulator keeps it, or "" when this isn't one of them or it never ran.
func emuPadFile(exe string) string {
	name := strings.TrimSuffix(filepath.Base(strings.ReplaceAll(exe, `\`, "/")), filepath.Ext(exe))
	for _, dir := range []string{filepath.Join(filepath.Dir(exe), "user"), filepath.Join(os.Getenv("APPDATA"), name)} {
		if p := filepath.Join(dir, "config", "qt-config.ini"); fileExists(p) {
			return p
		}
	}
	return ""
}

func emuPadKeys(layout string) map[string]string {
	button := func(n int) string { return fmt.Sprintf(`"engine:sdl,button:%d,%s"`, n, virtualPadGUID) }
	trigger := func(axis int) string {
		return fmt.Sprintf(`"engine:sdl,invert:+,axis:%d,threshold:0.5,%s"`, axis, virtualPadGUID)
	}
	hat := func(d string) string { return fmt.Sprintf(`"engine:sdl,direction:%s,hat:0,%s"`, d, virtualPadGUID) }
	stick := func(x, y int) string {
		return fmt.Sprintf(`"engine:sdl,axis_x:%d,axis_y:%d,offset_x:0,offset_y:0,invert_x:+,invert_y:+,%s"`, x, y, virtualPadGUID)
	}
	a, b, x, y := 0, 1, 2, 3
	if layout == emuPadNintendo {
		a, b, x, y = 1, 0, 3, 2
	}
	return map[string]string{"type": "0", "connected": "true", // 0: Pro Controller
		"button_a": button(a), "button_b": button(b), "button_x": button(x), "button_y": button(y),
		"button_l": button(4), "button_r": button(5), "button_minus": button(6), "button_plus": button(7),
		"button_lstick": button(8), "button_rstick": button(9), "button_home": button(10),
		"button_zl": trigger(2), "button_zr": trigger(5),
		"button_dup": hat("up"), "button_ddown": hat("down"), "button_dleft": hat("left"), "button_dright": hat("right"),
		"lstick": stick(0, 1), "rstick": stick(3, 4)}
}

// setEmuPad returns the file's text with player 1 set to layout. Everything else stays as it was.
func setEmuPad(text, layout string) (string, error) {
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	keys := map[string]string{}
	for k, v := range emuPadKeys(layout) {
		keys["player_0_"+k+`\default`], keys["player_0_"+k] = "false", v
	}
	lines, at, in := strings.Split(text, eol), -1, false
	for i, l := range lines {
		if strings.HasPrefix(l, "[") {
			if in = l == "[Controls]"; in {
				at = i
			}
			continue
		}
		if k, _, ok := strings.Cut(l, "="); ok && in {
			if v, mine := keys[k]; mine {
				lines[i] = k + "=" + v
				delete(keys, k)
			}
		}
	}
	if at < 0 {
		return "", errors.New("o emulador ainda não guardou os controles dele. Abra e feche o emulador uma vez")
	}
	for k, v := range keys { // never set before
		lines = append(lines[:at+1], append([]string{k + "=" + v}, lines[at+1:]...)...)
	}
	return strings.Join(lines, eol), nil
}

func emuPads(list []Emulator) (out []string) {
	for _, e := range list {
		out = append(out, emuPadOf(e.Exe))
	}
	return out
}

// emuPadOf says how player 1 is set now; "" when the emulator isn't one of these.
func emuPadOf(exe string) string {
	b, err := os.ReadFile(emuPadFile(exe))
	if err != nil {
		return ""
	}
	return readEmuPad(string(b))
}

func readEmuPad(text string) string {
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if v, ok := strings.CutPrefix(l, "player_0_button_a="); ok && strings.Contains(v, "guid:030000005e0400008e02000014017801") && strings.Contains(v, "port:0") {
			if strings.Contains(v, "button:0,") {
				return emuPadXbox
			} else if strings.Contains(v, "button:1,") {
				return emuPadNintendo
			}
		}
	}
	return emuPadOther
}

// SetEmulatorPad sets the emulator's player 1, keeping a copy of the file as the emulator left it.
func (a *App) SetEmulatorPad(i int, layout string) error {
	list := a.Cfg().Emulators
	if i < 0 || i >= len(list) || layout != emuPadXbox && layout != emuPadNintendo {
		return errors.New("emulador desconhecido")
	}
	exe := list[i].Exe
	p := emuPadFile(exe)
	if p == "" {
		return errors.New("não achei as configurações deste emulador. Abra e feche ele uma vez")
	}
	if len((&openGame{own: []string{strings.ToLower(exe)}}).running()) > 0 { // it writes its own over them when it closes
		return errors.New("feche o " + list[i].Name + " primeiro")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	text, err := setEmuPad(string(b), layout)
	if err != nil {
		return err
	}
	if old := p + ".antes-do-pro2sir"; !fileExists(old) {
		if err := os.WriteFile(old, b, 0o600); err != nil {
			return err
		}
	}
	return replaceFile(p, []byte(text))
}
