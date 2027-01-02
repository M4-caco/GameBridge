package main

import (
	"context"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Every file below runs with full rights, so each one is this exact version.
var (
	// The newest stable Apollo: brings the service, the virtual display driver and its firewall rules.
	serviceSetup = pinned{"https://github.com/ClassicOldSong/Apollo/releases/download/v0.4.6/Apollo-0.4.6.exe", "42b2aefaacb3474511517a56b96ee9f0517f30ac38b5dd2fda9fd5b478f5021a"}
	// ViGEmBus, the last one there is: the same file Apollo's installer carries.
	gamepadSetup = pinned{"https://github.com/nefarius/ViGEmBus/releases/download/v1.21.442.0/ViGEmBus_1.21.442_x64_x86_arm64.exe", "155c50f1eec07bdc28d2f61a3e3c2c6c132fee7328412de224695f89143316bc"}
	// VB-Cable, from its official site.
	audioSetup = pinned{"https://download.vb-audio.com/Download_CABLE/VBCABLE_Driver_Pack45.zip", "b950e39f01af1d04ea623c8f6d8eb9b6ea5c477c637295fabf20631c85116bfb"}
	// LibreHardwareMonitor reads the CPU's temperature, which Windows doesn't tell, through PawnIO, its signed driver.
	sensorDriver = pinned{"https://github.com/namazso/PawnIO.Setup/releases/download/2.2.0/PawnIO_setup.exe", "1f519a22e47187f70a1379a48ca604981c4fcf694f4e65b734aaa74a9fba3032"}
	sensorReader = pinned{"https://github.com/LibreHardwareMonitor/LibreHardwareMonitor/releases/download/v0.9.6/LibreHardwareMonitor.zip", "086d9f1b5a99e643edc2cfaaac16051685b551e4c5ac0b32a57c58c0e529c001"}
)

const sensorTask = "PRO2SIR Sensores" // also the folder in Program Files where older versions put the reader

// programFiles asks Windows, not the environment, which a normal user can change for programs started as administrator.
func programFiles() string {
	d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return `C:\Program Files`
	}
	return d
}

// partsDir is PRO2SIR's own place for what runs with full rights: a normal user can read it and not change it.
func partsDir() string      { return filepath.Join(programFiles(), "PRO2SIR") }
func ownServiceDir() string { return filepath.Join(partsDir(), "Transmissao") }

// ownParts is the record of what PRO2SIR installed, without what the person took over since: with a service of their own
// in another folder, the drivers it uses are theirs too.
func ownParts() brought {
	rec := readBrought(partsDir())
	if here, _ := sunshineService(); here && !strings.EqualFold(serviceDir(), ownServiceDir()) {
		delete(rec, "service")
		delete(rec, "display")
		delete(rec, "gamepad")
	}
	return rec
}

type shellExecuteInfo struct {
	size, mask           uint32
	hwnd                 uintptr
	verb, file, args, in *uint16
	show                 int32
	inst, idList         uintptr
	class                *uint16
	classKey             uintptr
	hotKey               uint32
	icon                 uintptr
	process              windows.Handle
}

var (
	shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	adminBusy      sync.Mutex
	errNoAdmin     = errors.New("sem a permissão do Windows não dá para continuar; tente de novo e clique em Sim")
)

// asAdmin runs "PRO2SIR --parts args" with the administrator's permission (Windows asks once) and follows it to the end.
func asAdmin(args string) error {
	if !adminBusy.TryLock() {
		return errors.New("já tem uma instalação em andamento; espere ela terminar")
	}
	defer adminBusy.Unlock()
	defer setStep("")
	setStep("O Windows vai pedir sua permissão: clique em Sim.")
	exe := selfExe()
	if isSetupMode(exe, nil) { // the installed copy: the downloaded one would bring Windows' warning about files from the internet
		exe = installedExe()
	}
	info := shellExecuteInfo{mask: 0x40 | 0x100, show: windows.SW_HIDE} // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC
	info.size = uint32(unsafe.Sizeof(info))
	info.verb, _ = windows.UTF16PtrFromString("runas")
	info.file, _ = windows.UTF16PtrFromString(exe)
	info.args, _ = windows.UTF16PtrFromString("--parts " + args)
	if r, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		if err == windows.ERROR_CANCELLED {
			return errNoAdmin
		}
		return err
	}
	defer windows.CloseHandle(info.process)
	pid, _ := windows.GetProcessId(info.process)
	for {
		ended, _ := windows.WaitForSingleObject(info.process, 400)
		st := readState(partsDir(), pid)
		if ended == uint32(windows.WAIT_TIMEOUT) {
			if st.Step != "" {
				setStep(st.Step)
			}
			continue
		}
		var code uint32
		windows.GetExitCodeProcess(info.process, &code)
		if st.Error != "" {
			return errors.New(st.Error)
		}
		if code != 0 {
			return fmt.Errorf("a instalação parou no meio (código %d); tente de novo", code)
		}
		return nil
	}
}

// installHostParts installs the chosen parts: Need IDs, "cpu" (temperature, optional) or "firewall".
func installHostParts(parts map[string]bool) error {
	var names []string
	for p, on := range parts {
		if on {
			names = append(names, p)
		}
	}
	slices.Sort(names)
	return asAdmin("install " + strings.Join(names, ","))
}

// allowSunshineInFirewall lets the service receive on all its ports.
func allowSunshineInFirewall() error { return installHostParts(map[string]bool{"firewall": true}) }

// runParts is the copy with the administrator's permission: it has no window and tells its steps through a file.
func runParts(args []string) error {
	if !windows.GetCurrentProcessToken().IsElevated() || len(args) == 0 {
		return errNoAdmin
	}
	dir := partsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join(dir, "instalacao.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	log.SetOutput(logFile)
	log.Printf("PRO2SIR %s: %v", version, args)
	st := partsState{PID: uint32(os.Getpid())}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			if s := step(); s != st.Step {
				st.Step = s
				st.save(dir)
			}
			select {
			case <-stop:
				return
			case <-time.After(300 * time.Millisecond):
			}
		}
	}()
	switch args[0] {
	case "install":
		err = installParts(dir, strings.Split(args[len(args)-1], ","))
	case "remove":
		err = removeParts(dir)
	case "show":
		showParts(dir)
	}
	close(stop)
	<-stopped
	log.Printf("fim: %v", err)
	log.SetOutput(io.Discard)
	logFile.Close()
	if args[0] == "remove" && err == nil {
		if err = removeAll(dir); err == nil {
			return nil
		}
	}
	if err != nil {
		st.Error = err.Error()
	}
	st.save(dir)
	return err
}

// runHidden runs a program to the end, without a window, and keeps what it said in the log. Installers' exit codes say
// little: whoever calls checks the result itself.
func runHidden(exe, args string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW, CmdLine: `"` + exe + `" ` + args}
	cmd.Dir = filepath.Dir(exe)
	cmd.WaitDelay = 5 * time.Second // what it leaves running may hold its output open
	out, err := cmd.CombinedOutput()
	log.Printf("%s %s: %v\n%s", exe, args, err, out)
	return err
}

func system32(exe, args string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	return runHidden(filepath.Join(dir, exe), args)
}

// runBat runs one of the service's own scripts. /d: no startup commands of the user's.
func runBat(path, args string) error { return system32("cmd.exe", `/d /c ""`+path+`" `+args+`"`) }

// setupFile downloads an installer into dir, ready to run.
func setupFile(dir, name string, p pinned) (string, error) {
	data, err := p.get()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	return path, os.WriteFile(path, data, 0o755)
}

// removeAll is os.RemoveAll for what may take a moment to close.
func removeAll(dir string) (err error) {
	for i := 0; i < 60; i++ {
		if err = os.RemoveAll(dir); err == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return err
}

// installParts goes on after a part that fails, so that one doesn't take the others away.
func installParts(dir string, names []string) error {
	had, rec, failed := checkParts(), ownParts(), []string(nil)
	want := func(id string) bool { return slices.Contains(names, id) }
	part := func(name string, f func() error) {
		if err := f(); err != nil {
			log.Printf("%s: %v", name, err)
			failed = append(failed, name+": "+err.Error())
		}
		if err := rec.save(dir); err != nil {
			log.Printf("registro: %v", err)
		}
	}
	if (want("gamepad") || want("service")) && !had.Gamepad { // before the service, whose installer would open a window for it
		part("Controle virtual", func() error {
			err := installGamepad(dir, rec)
			if err == nil && (!had.Service || rec["service"]) { // for the person's own service, the driver stays with it
				setListed(gamepadName, false)
			}
			return err
		})
	}
	if want("service") && !had.Service {
		part("Serviço de transmissão", func() error { return installService(dir, rec, had.VirtualDisplay) })
	} else if want("display") && !had.VirtualDisplay {
		part("Tela virtual", func() error {
			setStep("Tela virtual: instalando…")
			runBat(filepath.Join(serviceDir(), "drivers", "sudovda", "install.bat"), "")
			if !checkParts().VirtualDisplay {
				return errors.New("o Windows não aceitou o driver")
			}
			rec["display"] = rec["service"] // for the person's own service, the driver stays with it
			return nil
		})
	}
	if want("audio") && !had.Audio {
		part("Alto-falante virtual", func() error { return installAudio(dir, rec) })
	}
	if want("cpu") {
		part("Leitor de temperatura", func() error { return installSensors(dir, rec) })
	}
	if want("firewall") {
		part("Firewall", func() error {
			system32("netsh.exe", `advfirewall firewall delete rule name="`+serviceRule+`"`)
			return system32("netsh.exe", `advfirewall firewall add rule name="`+serviceRule+`" dir=in action=allow program="`+filepath.Join(serviceDir(), "sunshine.exe")+`" enable=yes`)
		})
	}
	if failed != nil {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}

const serviceRule = "PRO2SIR transmissão"

func installGamepad(dir string, rec brought) error {
	setStep("Controle virtual: baixando…")
	exe, err := setupFile(dir, "controle.exe", gamepadSetup)
	if err != nil {
		return err
	}
	defer os.Remove(exe)
	setStep("Controle virtual: instalando…")
	runHidden(exe, "/exenoui /quiet /norestart")
	if !checkParts().Gamepad {
		return errors.New("o driver não foi instalado; reinicie o PC e tente de novo")
	}
	rec["gamepad"] = true
	return nil
}

// installService puts the streaming service in PRO2SIR's folder and out of sight: to the person it is a part of PRO2SIR.
func installService(dir string, rec brought, hadDisplay bool) error {
	setStep("Serviço de transmissão: baixando…")
	exe, err := setupFile(dir, "transmissao.exe", serviceSetup)
	if err != nil {
		return err
	}
	defer os.Remove(exe)
	if disableOldService() { // it uses the same ports
		rec["old"] = true
	}
	setStep("Serviço de transmissão: instalando (inclui a tela virtual)…")
	to := ownServiceDir()
	runHidden(exe, "/S /D="+to)              // the folder goes last and without quotes: that is how this installer reads it
	if here, _ := sunshineService(); !here { // 1 in 10 in the real test: it copies the files and skips its own last steps
		log.Print("o instalador não criou o serviço: terminando")
		for _, bat := range []string{`drivers\sudovda\install`, `scripts\migrate-config`, `scripts\add-firewall-rule`, `scripts\install-service`, `scripts\autostart-service`} {
			runBat(filepath.Join(to, bat+".bat"), "")
		}
		if here, _ := sunshineService(); !here {
			return errors.New("o serviço não foi criado; tente de novo")
		}
	}
	rec["service"] = true
	rec["display"] = rec["display"] || !hadDisplay
	setListed(serviceName, false)
	if menu, err := windows.KnownFolderPath(windows.FOLDERID_CommonPrograms, 0); err == nil {
		os.RemoveAll(filepath.Join(menu, serviceName))
	}
	cleanPath(to)
	return nil
}

// disableOldService switches off the Sunshine service the person had, which stays installed.
func disableOldService() bool {
	done := false
	withService("SunshineService", func(s *mgr.Service) {
		c, err := s.Config()
		if err != nil || c.StartType == mgr.StartDisabled {
			return
		}
		stopService(s)
		c.StartType = mgr.StartDisabled
		done = s.UpdateConfig(c) == nil
	})
	return done
}

func withService(name string, f func(*mgr.Service)) {
	m, err := mgr.Connect()
	if err != nil {
		return
	}
	defer m.Disconnect()
	if s, err := m.OpenService(name); err == nil {
		defer s.Close()
		f(s)
	}
}

func stopService(s *mgr.Service) {
	s.Control(svc.Stop)
	for i := 0; i < 60; i++ {
		if st, err := s.Query(); err != nil || st.State == svc.Stopped {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// cleanPath takes the service's folder out of the system's PATH, where its installer puts it for nothing.
func cleanPath(dir string) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	old, kind, err := k.GetStringValue("Path")
	if next := withoutDir(old, dir); err == nil && next != old {
		if kind == registry.EXPAND_SZ {
			err = k.SetExpandStringValue("Path", next)
		} else {
			err = k.SetStringValue("Path", next)
		}
		log.Printf("PATH sem o serviço: %v", err)
	}
}

func installAudio(dir string, rec brought) error {
	setStep("Alto-falante virtual: baixando…")
	data, err := audioSetup.get()
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "alto-falante")
	defer os.RemoveAll(tmp)
	if err := unzipTo(data, tmp); err != nil {
		return err
	}
	setStep("Alto-falante virtual: instalando…")
	runHidden(filepath.Join(tmp, "VBCABLE_Setup_x64.exe"), "-i -h")
	if !fileExists(audioRemover()) {
		return errors.New("o driver não foi instalado")
	}
	rec["audio"] = true
	return nil
}

func audioRemover() string {
	return filepath.Join(programFiles(), "VB", "CABLE", "VBCABLE_Setup_x64.exe")
}

// installSensors puts the temperature reader to run as a system task from boot, with no window or icon, answering on
// this PC's port 8085, where lhmCPUTemp reads.
func installSensors(dir string, rec brought) error {
	setStep("Leitor de temperatura: baixando…")
	hasDriver := false
	eachInstalled(sensorDriverName, registry.QUERY_VALUE, func(_ string, k registry.Key) {
		v, _, _ := k.GetStringValue("DisplayVersion")
		hasDriver = v != "" && !strings.HasPrefix(v, "1.") && !strings.HasPrefix(v, "0.")
	})
	if !hasDriver {
		exe, err := setupFile(dir, "sensores.exe", sensorDriver)
		if err != nil {
			return err
		}
		defer os.Remove(exe)
		setStep("Leitor de temperatura: instalando…")
		runHidden(exe, "-install -silent")
		rec["pawnio"] = true
		setListed(sensorDriverName, false)
	}
	data, err := sensorReader.get()
	if err != nil {
		return err
	}
	setStep("Leitor de temperatura: instalando…")
	system32("schtasks.exe", `/End /TN "`+sensorTask+`"`)
	to := filepath.Join(dir, "Sensores")
	if err := removeAll(to); err != nil {
		return err
	}
	if err := unzipTo(data, to); err != nil {
		return err
	}
	conf := `<?xml version="1.0" encoding="utf-8"?><configuration><appSettings><add key="runWebServerMenuItem" value="true" /><add key="startMinMenuItem" value="true" />`
	for _, part := range []string{"mainboard", "ram", "gpu", "powerMonitor", "fanController", "hdd", "nic", "psu", "battery"} {
		conf += `<add key="` + part + `MenuItem" value="false" />`
	}
	if err := os.WriteFile(filepath.Join(to, "LibreHardwareMonitor.config"), []byte(conf+`</appSettings></configuration>`), 0o644); err != nil {
		return err
	}
	task := filepath.Join(to, "tarefa.xml")
	if err := os.WriteFile(task, utf16File(fmt.Sprintf(sensorTaskXML, filepath.Join(to, "LibreHardwareMonitor.exe"), to)), 0o644); err != nil {
		return err
	}
	if err := system32("schtasks.exe", `/Create /F /TN "`+sensorTask+`" /XML "`+task+`"`); err != nil {
		return errors.New("o Windows não aceitou a tarefa")
	}
	rec["cpu"] = true
	system32("schtasks.exe", `/Run /TN "`+sensorTask+`"`)
	for i := 0; i < 30; i++ {
		time.Sleep(time.Second)
		if resp, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://127.0.0.1:8085/data.json"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
	}
	return errors.New("não abriu; tente de novo")
}

// S-1-5-18 is Windows itself (SYSTEM); PT0S: no time limit.
const sensorTaskXML = `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
<Triggers><BootTrigger /></Triggers>
<Principals><Principal id="Author"><UserId>S-1-5-18</UserId><RunLevel>HighestAvailable</RunLevel></Principal></Principals>
<Settings><DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries><StopIfGoingOnBatteries>false</StopIfGoingOnBatteries><ExecutionTimeLimit>PT0S</ExecutionTimeLimit></Settings>
<Actions Context="Author"><Exec><Command>%s</Command><WorkingDirectory>%s</WorkingDirectory></Exec></Actions>
</Task>`

// utf16File is text as schtasks reads it: UTF-16 with its mark.
func utf16File(s string) []byte {
	b := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// The names the parts give themselves in Windows' list of installed apps. VB-Cable's line stays: its licence asks for
// its origin to be told.
const (
	serviceName      = "Apollo"
	gamepadName      = "ViGEm Bus Driver"
	sensorDriverName = "PawnIO"
)

// eachInstalled calls f for each program called name in Windows' list of installed apps.
func eachInstalled(name string, access uint32, f func(id string, k registry.Key)) {
	const list = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, list, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer root.Close()
	ids, _ := root.ReadSubKeyNames(-1)
	for _, id := range ids {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, list+`\`+id, access|registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if n, _, _ := k.GetStringValue("DisplayName"); n == name {
			f(id, k)
		}
		k.Close()
	}
}

func installedIDs(name string) (ids []string) {
	eachInstalled(name, 0, func(id string, _ registry.Key) { ids = append(ids, id) })
	return ids
}

// setListed shows or hides a part in that list, with Windows' own mark for what belongs to another program.
func setListed(name string, show bool) {
	eachInstalled(name, registry.SET_VALUE, func(id string, k registry.Key) {
		var err error
		if show {
			err = k.DeleteValue("SystemComponent")
		} else {
			err = k.SetDWordValue("SystemComponent", 1)
		}
		log.Printf("lista de aplicativos: %s visível=%v %v", id, show, err)
	})
}

// showParts puts the parts back in Windows' list, for someone who removes PRO2SIR and keeps them. Its firewall rules go.
func showParts(dir string) {
	rec := readBrought(dir)
	for id, name := range map[string]string{"service": serviceName, "gamepad": gamepadName, "pawnio": sensorDriverName} {
		if rec[id] {
			setListed(name, true)
		}
	}
	removeRules()
}

func removeRules() {
	for _, name := range []string{siteRule, serviceRule} {
		system32("netsh.exe", `advfirewall firewall delete rule name="`+name+`"`)
	}
}

// removeDisplay takes out the virtual display's driver, and the certificate its installer makes Windows trust.
func removeDisplay(dir string) {
	runHidden(filepath.Join(dir, "nefconc.exe"), `--remove-device-node --hardware-id root\sudomaker\sudovda --class-guid "4D36E968-E325-11CE-BFC1-08002BE10318"`)
	if cert, err := os.ReadFile(filepath.Join(dir, "sudovda.cer")); err == nil {
		for _, store := range []string{"root", "TrustedPublisher"} {
			system32("certutil.exe", fmt.Sprintf("-delstore %s %x", store, sha1.Sum(cert)))
		}
	}
}

// removeParts takes out what PRO2SIR brought, and nothing the PC already had.
func removeParts(dir string) error {
	rec, left := ownParts(), []string(nil)
	gone := func(id, name string, ok bool) {
		if ok {
			delete(rec, id)
			rec.save(dir)
		} else {
			left = append(left, name)
		}
	}
	setStep("Removendo…")
	showParts(dir) // what ends up staying must not stay hidden
	old := filepath.Join(programFiles(), sensorTask)
	if rec["cpu"] || fileExists(old) {
		system32("schtasks.exe", `/End /TN "`+sensorTask+`"`)
		system32("schtasks.exe", `/Delete /F /TN "`+sensorTask+`"`)
		gone("cpu", "leitor de temperatura", removeAll(filepath.Join(dir, "Sensores")) == nil && removeAll(old) == nil)
	}
	if exe := filepath.Join(programFiles(), "PawnIO", "uninstall.exe"); rec["pawnio"] {
		if fileExists(exe) {
			runHidden(exe, "-uninstall -silent")
		}
		out := len(installedIDs(sensorDriverName)) == 0
		if out { // its uninstaller can't delete the folder it runs from
			removeAll(filepath.Dir(exe))
		}
		gone("pawnio", "driver do leitor de temperatura", out)
	}
	if rec["audio"] {
		if fileExists(audioRemover()) {
			runHidden(audioRemover(), "-u -h")
		}
		gone("audio", "alto-falante virtual", len(installedIDs("VBCABLE, The Virtual Audio Cable")) == 0)
		removeAll(filepath.Dir(audioRemover()))
		os.Remove(filepath.Dir(filepath.Dir(audioRemover()))) // only if empty
	}
	if rec["service"] {
		withService(sunshineServiceName, stopService)
	}
	if rec["gamepad"] {
		for _, id := range installedIDs(gamepadName) {
			if strings.HasPrefix(id, "{") {
				system32("msiexec.exe", "/x "+id+" /qn /norestart")
			}
		}
		gone("gamepad", "controle virtual", len(installedIDs(gamepadName)) == 0)
	}
	if rec["display"] {
		removeDisplay(filepath.Join(serviceDir(), "drivers", "sudovda"))
		gone("display", "tela virtual", !checkParts().VirtualDisplay)
	}
	if to := ownServiceDir(); rec["service"] {
		if un := filepath.Join(to, "Uninstall.exe"); fileExists(un) {
			runHidden(un, "/S _?="+to) // _?= makes it run from there and be waited for
		}
		withService(sunshineServiceName, func(s *mgr.Service) { s.Delete() }) // if its own uninstaller skipped it
		err := removeAll(to)
		cleanPath(to)
		registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\SudoMaker\Apollo`)
		registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\SudoMaker`) // only if empty
		here, _ := sunshineService()
		gone("service", "serviço de transmissão", err == nil && !here)
	}
	if rec["old"] {
		withService("SunshineService", func(s *mgr.Service) {
			if c, err := s.Config(); err == nil {
				c.StartType = mgr.StartAutomatic
				s.UpdateConfig(c)
			}
		})
	}
	if left != nil {
		return errors.New("não saiu tudo (" + strings.Join(left, ", ") + "); reinicie o PC e tente de novo")
	}
	return nil
}
