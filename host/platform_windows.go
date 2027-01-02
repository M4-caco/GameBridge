package main

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	xinput         = windows.NewLazySystemDLL("xinput1_4.dll")
	xinputGetState = xinput.NewProc("XInputGetState")
	user32         = windows.NewLazySystemDLL("user32.dll")
	kernel32       = windows.NewLazySystemDLL("kernel32.dll")
	sendInput      = user32.NewProc("SendInput")
	getFgWindow    = user32.NewProc("GetForegroundWindow")
	getWindowText  = user32.NewProc("GetWindowTextW")
)

type xinputState struct {
	packet uint32
	pad    Pad
}

// readPad returns the first connected XInput pad (the virtual Xbox pad Sunshine creates).
// shortcut: first connected slot wins; add a slot setting if a physical pad is also plugged into the PC.
func readPad() (Pad, int, bool) {
	for i := 0; i < 4; i++ {
		var s xinputState
		if r, _, _ := xinputGetState.Call(uintptr(i), uintptr(unsafe.Pointer(&s))); r == 0 {
			return s.pad, i, true
		}
	}
	return Pad{}, -1, false
}

// readPads is the first controller, and how many there are.
func readPads() (p Pad, n int) {
	p, _, _ = readPad()
	for i := 0; i < 4; i++ {
		var s xinputState
		if r, _, _ := xinputGetState.Call(uintptr(i), uintptr(unsafe.Pointer(&s))); r == 0 {
			n++
		}
	}
	return p, n
}

func inject(o Output) {
	recs := buildInputs(o)
	if len(recs) > 0 {
		sendInput.Call(uintptr(len(recs)), uintptr(unsafe.Pointer(&recs[0])), 40)
	}
}

// foregroundDialog is the title of the focused window when it is a standard Windows message box or dialog
// (a game's "run this?" question, a launcher's warning); "" otherwise.
func foregroundDialog() string {
	h, _, _ := getFgWindow.Call()
	if h == 0 {
		return ""
	}
	class := make([]uint16, 64)
	windows.GetClassName(windows.HWND(h), &class[0], 64)
	if windows.UTF16ToString(class) != "#32770" {
		return ""
	}
	r, onGame := frame(h), false
	for _, d := range displays() { // only on the game screen: a window on the owner's own monitor is his
		onGame = onGame || d.Virtual && r.overlap(d.Rect)*2 > r.area()
	}
	if !onGame {
		return ""
	}
	title := make([]uint16, 256)
	n, _, _ := getWindowText.Call(h, uintptr(unsafe.Pointer(&title[0])), 256)
	if t := windows.UTF16ToString(title[:n]); t != "" {
		return t
	}
	return "janela sem título"
}

// runDialogPad answers a Windows window on the game screen with the controller (A Enter, B Esc, D-pad arrows), so a game
// that asks something before starting doesn't need a mouse or a finger.
func runDialogPad() {
	m := NewMapper()
	on, armed, checked := false, false, time.Time{}
	for {
		if on {
			time.Sleep(10 * time.Millisecond)
		} else { // nearly always: this runs the whole day, and 100 wake-ups a second keep the PC's processor from resting
			time.Sleep(300 * time.Millisecond)
		}
		if time.Since(checked) > 300*time.Millisecond {
			checked = time.Now()
			if now := foregroundDialog() != ""; now != on {
				inject(Output{Up: m.ReleaseAll()})
				on, armed = now, false
			}
		}
		if !on {
			continue
		}
		p, _, ok := readPad()
		if !ok {
			inject(Output{Up: m.ReleaseAll()})
			continue
		}
		if !armed { // a button already held when the window appeared must not answer it unread
			armed = p.Buttons == 0
			continue
		}
		inject(m.Step(p, dialogProfile))
	}
}

// foregroundExe returns the executable name of the focused window, e.g. "game.exe".
func foregroundExe() string {
	h, _, _ := getFgWindow.Call()
	if h == 0 {
		return ""
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(p)
	buf := make([]uint16, windows.MAX_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(p, 0, &buf[0], &n) != nil {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(buf[:n]))
}

// runMapper polls at 250 Hz and injects keyboard/mouse for the profile matching the focused game.
func runMapper(stop <-chan struct{}, cfg func() Config, status func(string)) {
	m := NewMapper()
	cur := ""
	t := time.NewTicker(4 * time.Millisecond)
	defer t.Stop()
	lastFg := time.Time{}
	var prof Profile
	var have bool
	for {
		select {
		case <-stop:
			inject(Output{Up: m.ReleaseAll()})
			return
		case <-t.C:
		}
		if time.Since(lastFg) > 500*time.Millisecond { // foreground lookup is comparatively slow
			lastFg = time.Now()
			exe := foregroundExe()
			if foregroundDialog() != "" { // runDialogPad answers it; a profile's keys would land in the window too
				exe = ""
			}
			if exe != cur {
				inject(Output{Up: m.ReleaseAll()})
				cur = exe
				prof, have = cfg().ProfileFor(exe)
				if have {
					status("Perfil ativo: " + prof.Name + " (" + exe + ")")
				} else {
					status("Sem perfil para " + exe)
				}
			}
		}
		if !have { // no profile for what is in front: nothing to do until the next look
			t.Reset(500 * time.Millisecond)
			continue
		}
		t.Reset(4 * time.Millisecond)
		p, _, ok := readPad()
		if !ok {
			inject(Output{Up: m.ReleaseAll()})
			continue
		}
		inject(m.Step(p, prof))
	}
}

func steamRoot() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	p, _, _ := k.GetStringValue("SteamPath")
	return filepath.FromSlash(p)
}

func epicManifestDir() string {
	return filepath.Join(os.Getenv("ProgramData"), `Epic\EpicGamesLauncher\Data\Manifests`)
}

// protect/unprotect wrap DPAPI: the secret is bound to the current Windows user account.
func protect(s string) (string, error) {
	in := windows.DataBlob{Size: uint32(len(s))}
	if len(s) > 0 {
		in.Data = &[]byte(s)[0]
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return base64.StdEncoding.EncodeToString(unsafe.Slice(out.Data, out.Size)), nil
}

func unprotect(b64 string) (string, error) {
	if b64 == "" {
		return "", errors.New("senha do serviço de transmissão não configurada: rode `PRO2SIR-cli set-password`")
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return "", errors.New("senha salva inválida; rode `PRO2SIR-cli set-password` de novo")
	}
	in := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size)), nil
}

func openURL(u string) {
	windows.ShellExecute(0, syscall.StringToUTF16Ptr("open"), syscall.StringToUTF16Ptr(u), nil, nil, windows.SW_SHOWNORMAL)
}

// installedApps reads Windows' installed-programs list (machine 64/32-bit and current user).
func installedApps() []InstalledApp {
	var out []InstalledApp
	roots := []struct {
		k    registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
	}
	seen := map[string]bool{}
	for _, r := range roots {
		k, err := registry.OpenKey(r.k, r.path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			sk, err := registry.OpenKey(r.k, r.path+`\`+n, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			get := func(v string) string { s, _, _ := sk.GetStringValue(v); return s }
			a := InstalledApp{Name: get("DisplayName"), Publisher: get("Publisher"), InstallLocation: get("InstallLocation"), DisplayIcon: get("DisplayIcon")}
			sk.Close()
			if a.Name != "" && !seen[a.Name] {
				seen[a.Name] = true
				out = append(out, a)
			}
		}
	}
	return out
}

// virtualAudioDevices looks for active playback devices Sunshine can use to mute the PC:
// Steam Streaming Speakers (adapter name) and VB-Cable ("CABLE Input" description).
func virtualAudioDevices() (steamSpeakers, cable bool) {
	const render = `SOFTWARE\Microsoft\Windows\CurrentVersion\MMDevices\Audio\Render`
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, render, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer root.Close()
	ids, _ := root.ReadSubKeyNames(-1)
	for _, id := range ids {
		dev, err := registry.OpenKey(registry.LOCAL_MACHINE, render+`\`+id, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		state, _, _ := dev.GetIntegerValue("DeviceState")
		dev.Close()
		if state != 1 { // DEVICE_STATE_ACTIVE
			continue
		}
		p, err := registry.OpenKey(registry.LOCAL_MACHINE, render+`\`+id+`\Properties`, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		desc, _, _ := p.GetStringValue("{a45c254e-df1c-4efd-8020-67d146a850e0},2")
		adapter, _, _ := p.GetStringValue("{b3f8fa53-0004-438e-9003-51a46e139bfc},6")
		p.Close()
		steamSpeakers = steamSpeakers || adapter == "Steam Streaming Speakers"
		cable = cable || desc == "CABLE Input"
	}
	return
}

// hiddenCmd is exec.Command without the console window that would flash on the screen.
func hiddenCmd(exe string, args ...string) *exec.Cmd {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

// startDetached starts a program that keeps running after PRO2SIR exits (used for the updater).
func startDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	return cmd.Start()
}
