package main

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The streaming host is Apollo (a Sunshine fork with a per-stream virtual display); its installer
// creates this service. Never named in the UI.
const sunshineServiceName = "ApolloService"

// sunshineService reports whether the host's Windows service exists and is running.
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

// serviceDir is where the service lives on this PC (older PRO2SIRs and the person's own copy use other folders), or
// where PRO2SIR puts it.
func serviceDir() string {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+sunshineServiceName, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		path, _, _ := k.GetStringValue("ImagePath")
		if dir := serviceFolder(path); dir != "" {
			return dir
		}
	}
	return ownServiceDir()
}
