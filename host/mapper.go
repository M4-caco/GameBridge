package main

import (
	"math"
	"sort"
	"strings"
)

// Pad mirrors XINPUT_GAMEPAD.
type Pad struct {
	Buttons        uint16
	LT, RT         uint8
	LX, LY, RX, RY int16
}

var buttonBits = map[string]uint16{
	"DPAD_UP": 0x0001, "DPAD_DOWN": 0x0002, "DPAD_LEFT": 0x0004, "DPAD_RIGHT": 0x0008,
	"START": 0x0010, "BACK": 0x0020, "LS": 0x0040, "RS": 0x0080,
	"LB": 0x0100, "RB": 0x0200, "A": 0x1000, "B": 0x2000, "X": 0x4000, "Y": 0x8000,
}

// pressed names what is being pressed, for someone testing the controller.
func (p Pad) pressed() []string {
	names := map[string]string{"DPAD_UP": "↑", "DPAD_DOWN": "↓", "DPAD_LEFT": "←", "DPAD_RIGHT": "→", "LB": "L1", "RB": "R1", "LS": "L3", "RS": "R3", "START": "Start", "BACK": "Select"}
	on := []string{}
	for k, bit := range buttonBits {
		if p.Buttons&bit != 0 {
			if n := names[k]; n != "" {
				k = n
			}
			on = append(on, k)
		}
	}
	sort.Strings(on)
	for _, x := range []struct {
		n  string
		on bool
	}{{"L2", p.LT > 30}, {"R2", p.RT > 30}, {"Analógico esquerdo", max(abs(p.LX), abs(p.LY)) > 12000}, {"Analógico direito", max(abs(p.RX), abs(p.RY)) > 12000}} {
		if x.on {
			on = append(on, x.n)
		}
	}
	return on
}

func abs(v int16) int { return max(int(v), -int(v)) }

// Profile maps gamepad input to keyboard/mouse for games without controller support.
type Profile struct {
	Name             string            `json:"name"`
	Process          string            `json:"process"`           // e.g. "game.exe"; matched case-insensitively against the foreground window
	LeftStick        string            `json:"left_stick"`        // "wasd", "arrows" or ""
	RightStickMouse  float64           `json:"right_stick_mouse"` // pixels per tick at full deflection; 0 = off
	Deadzone         float64           `json:"deadzone"`          // 0..1
	TriggerThreshold float64           `json:"trigger_threshold"` // 0..1
	Buttons          map[string]string `json:"buttons"`           // pad button (A, LB, LT, ...) -> key name (SPACE, LMB, ...)
}

// Output is what one mapper step wants injected.
type Output struct {
	Down, Up []string
	DX, DY   int
}

// Mapper keeps press state between polls so it only emits transitions.
type Mapper struct {
	pressed    map[string]bool
	accX, accY float64
}

func NewMapper() *Mapper { return &Mapper{pressed: map[string]bool{}} }

// stick applies a radial deadzone and rescales to 0..1 outside it.
func stick(x, y int16, dz float64) (float64, float64) {
	fx, fy := float64(x)/32767, float64(y)/32767
	mag := math.Hypot(fx, fy)
	if mag <= dz || mag == 0 {
		return 0, 0
	}
	scaled := math.Min(1, (mag-dz)/(1-dz))
	return fx / mag * scaled, fy / mag * scaled
}

func (m *Mapper) Step(p Pad, prof Profile) Output {
	want := map[string]bool{}
	for btn, key := range prof.Buttons {
		btn = strings.ToUpper(btn)
		on := false
		switch btn {
		case "LT":
			on = float64(p.LT)/255 > prof.TriggerThreshold
		case "RT":
			on = float64(p.RT)/255 > prof.TriggerThreshold
		default:
			on = p.Buttons&buttonBits[btn] != 0
		}
		if on && key != "" {
			want[strings.ToUpper(key)] = true
		}
	}
	if keys, ok := map[string][4]string{"wasd": {"W", "S", "A", "D"}, "arrows": {"UP", "DOWN", "LEFT", "RIGHT"}}[prof.LeftStick]; ok {
		x, y := stick(p.LX, p.LY, prof.Deadzone)
		const t = 0.35 // per-axis threshold; allows diagonals
		if y > t {
			want[keys[0]] = true
		}
		if y < -t {
			want[keys[1]] = true
		}
		if x < -t {
			want[keys[2]] = true
		}
		if x > t {
			want[keys[3]] = true
		}
	}

	var out Output
	for k := range want {
		if !m.pressed[k] {
			out.Down = append(out.Down, k)
		}
	}
	for k := range m.pressed {
		if !want[k] {
			out.Up = append(out.Up, k)
		}
	}
	m.pressed = want
	sort.Strings(out.Down)
	sort.Strings(out.Up)

	if prof.RightStickMouse > 0 {
		x, y := stick(p.RX, p.RY, prof.Deadzone)
		// squared response curve: fine aim near center, fast turns at the edge
		m.accX += x * math.Abs(x) * prof.RightStickMouse
		m.accY += -y * math.Abs(y) * prof.RightStickMouse
		out.DX, out.DY = int(m.accX), int(m.accY)
		m.accX -= float64(out.DX)
		m.accY -= float64(out.DY)
	}
	return out
}

// ReleaseAll returns every held key so nothing stays stuck on profile switch or disable.
func (m *Mapper) ReleaseAll() []string {
	var up []string
	for k := range m.pressed {
		up = append(up, k)
	}
	m.pressed = map[string]bool{}
	m.accX, m.accY = 0, 0
	sort.Strings(up)
	return up
}

// DefaultProfile is a generic FPS/third-person layout used as a starting template.
func DefaultProfile() Profile {
	return Profile{
		Name: "Exemplo FPS", Process: "exemplo.exe", LeftStick: "wasd", RightStickMouse: 22,
		Deadzone: 0.20, TriggerThreshold: 0.30,
		Buttons: map[string]string{
			"A": "SPACE", "B": "C", "X": "R", "Y": "E", "LB": "Q", "RB": "G",
			"LT": "RMB", "RT": "LMB", "LS": "LSHIFT", "RS": "V",
			"START": "ESC", "BACK": "TAB", "DPAD_UP": "1", "DPAD_DOWN": "2", "DPAD_LEFT": "3", "DPAD_RIGHT": "4",
		},
	}
}
