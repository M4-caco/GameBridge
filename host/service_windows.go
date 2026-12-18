package main

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

const sunshineServiceName = "SunshineService" // name used by Sunshine's Windows installer

// sunshineService reports whether the Sunshine Windows service exists and is running.
func sunshineService() (installed, running bool) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, false
	}
	defer windows.CloseServiceHandle(m)
	name, _ := windows.UTF16PtrFromString(sunshineServiceName)
	s, err := windows.OpenService(m, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false, false
	}
	defer windows.CloseServiceHandle(s)
	var st windows.SERVICE_STATUS
	if windows.QueryServiceStatus(s, &st) != nil {
		return true, false
	}
	return true, st.CurrentState == windows.SERVICE_RUNNING || st.CurrentState == windows.SERVICE_START_PENDING
}

func shellExec(verb, file, args string, show int32) error {
	v, _ := windows.UTF16PtrFromString(verb)
	f, _ := windows.UTF16PtrFromString(file)
	a, _ := windows.UTF16PtrFromString(args)
	return windows.ShellExecute(0, v, f, a, nil, show)
}

// startSunshine starts the service; Windows shows its admin (UAC) prompt.
func startSunshine() error {
	return shellExec("runas", "sc.exe", "start "+sunshineServiceName, windows.SW_HIDE)
}

// installSunshine installs the official Sunshine package with winget in a visible window so progress is shown.
func installSunshine() error {
	return shellExec("open", "cmd.exe",
		`/c title Instalando o Sunshine & winget install --id LizardByte.Sunshine -e --accept-source-agreements --accept-package-agreements & echo. & echo Pronto. Pode fechar esta janela e voltar ao GameBridge. & pause`,
		windows.SW_SHOWNORMAL)
}

// allowSunshineInFirewall adds an inbound allow rule for sunshine.exe (all its ports), with the UAC prompt.
func allowSunshineInFirewall() error {
	exe := filepath.Join(sunshineDir(), "sunshine.exe")
	ps := `Remove-NetFirewallRule -DisplayName 'Sunshine (PRO2SIR)' -ErrorAction SilentlyContinue; ` +
		`New-NetFirewallRule -DisplayName 'Sunshine (PRO2SIR)' -Direction Inbound -Action Allow -Profile Any -Program '` + exe + `' | Out-Null`
	return shellExec("runas", "powershell.exe", `-NoProfile -WindowStyle Hidden -Command "`+ps+`"`, windows.SW_HIDE)
}
