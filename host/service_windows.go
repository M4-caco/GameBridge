package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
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

// installSunshine installs the streaming host: switches off the old Sunshine service if present
// (it uses the same ports; it stays installed, just disabled), downloads the latest Apollo
// release from its official GitHub page and runs its installer silently (it also installs the
// virtual display driver, firewall rules and the service). One UAC prompt, progress in a window.
func installSunshine() error {
	script := `$ErrorActionPreference = 'Stop'
$Host.UI.RawUI.WindowTitle = 'PRO2SIR - instalando o serviço de transmissão'
try {
  Write-Host 'PRO2SIR: instalando o serviço de transmissão...' -ForegroundColor DarkYellow
  if (Get-Service SunshineService -ErrorAction SilentlyContinue) {
    Stop-Service SunshineService -Force -ErrorAction SilentlyContinue
    Set-Service SunshineService -StartupType Disabled
  }
  [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
  $rel = Invoke-RestMethod 'https://api.github.com/repos/ClassicOldSong/Apollo/releases/latest' -Headers @{ 'User-Agent' = 'PRO2SIR' }
  $asset = $rel.assets | Where-Object { $_.name -like '*.exe' -and $_.name -notlike '*debug*' } | Select-Object -First 1
  if (-not $asset) { throw 'instalador não encontrado na página oficial' }
  $file = Join-Path $env:TEMP $asset.name
  Write-Host 'Baixando...'
  Invoke-WebRequest $asset.browser_download_url -OutFile $file -UseBasicParsing
  Write-Host 'Instalando (inclui a tela virtual)...'
  Start-Process $file -ArgumentList '/S' -Wait
  Remove-Item $file -ErrorAction SilentlyContinue
  Write-Host ''
  Write-Host 'Pronto! Pode fechar esta janela e voltar ao PRO2SIR.' -ForegroundColor Green
} catch {
  Write-Host ('Não deu certo: ' + $_.Exception.Message) -ForegroundColor Red
}
Read-Host 'Aperte Enter para fechar'
`
	p := filepath.Join(os.TempDir(), "pro2sir-instalar-servico.ps1")
	if err := os.WriteFile(p, append([]byte{0xEF, 0xBB, 0xBF}, script...), 0o600); err != nil { // BOM: PowerShell 5 reads UTF-8 accents
		return err
	}
	return shellExec("runas", "powershell.exe", `-NoProfile -ExecutionPolicy Bypass -File "`+p+`"`, windows.SW_SHOWNORMAL)
}

// allowSunshineInFirewall adds an inbound allow rule for the host's sunshine.exe (all its ports), with the UAC prompt.
func allowSunshineInFirewall() error {
	exe := filepath.Join(sunshineDir(), "sunshine.exe")
	ps := `Remove-NetFirewallRule -DisplayName 'PRO2SIR transmissão' -ErrorAction SilentlyContinue; ` +
		`New-NetFirewallRule -DisplayName 'PRO2SIR transmissão' -Direction Inbound -Action Allow -Profile Any -Program '` + exe + `' | Out-Null`
	return shellExec("runas", "powershell.exe", `-NoProfile -WindowStyle Hidden -Command "`+ps+`"`, windows.SW_HIDE)
}

// installVirtualSpeaker installs VB-Cable (free virtual audio device) from its official site, silently,
// so the game's sound goes only to the phone. Windows needs a restart afterwards to use it.
func installVirtualSpeaker() error {
	script := `$ErrorActionPreference = 'Stop'
$Host.UI.RawUI.WindowTitle = 'PRO2SIR - som só no celular'
try {
  Write-Host 'PRO2SIR: instalando o alto-falante virtual (som só no celular)...' -ForegroundColor DarkYellow
  [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
  $dir = Join-Path $env:TEMP 'pro2sir-vbcable'
  Remove-Item $dir -Recurse -Force -ErrorAction SilentlyContinue
  New-Item $dir -ItemType Directory | Out-Null
  $zip = Join-Path $dir 'vbcable.zip'
  Invoke-WebRequest 'https://download.vb-audio.com/Download_CABLE/VBCABLE_Driver_Pack45.zip' -OutFile $zip -UseBasicParsing
  Expand-Archive $zip -DestinationPath $dir
  Start-Process (Join-Path $dir 'VBCABLE_Setup_x64.exe') -ArgumentList '-i','-h' -Wait
  Write-Host ''
  Write-Host 'Pronto! Reinicie o PC para o som sair só no celular.' -ForegroundColor Green
} catch {
  Write-Host ('Não deu certo: ' + $_.Exception.Message) -ForegroundColor Red
}
Read-Host 'Aperte Enter para fechar'
`
	p := filepath.Join(os.TempDir(), "pro2sir-som-celular.ps1")
	if err := os.WriteFile(p, append([]byte{0xEF, 0xBB, 0xBF}, script...), 0o600); err != nil {
		return err
	}
	return shellExec("runas", "powershell.exe", `-NoProfile -ExecutionPolicy Bypass -File "`+p+`"`, windows.SW_SHOWNORMAL)
}
