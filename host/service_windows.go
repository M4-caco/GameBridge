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

// serviceSteps installs the streaming host: switches off the old Sunshine service if present (it uses the same
// ports; it stays installed, just disabled), downloads the latest Apollo release from its official GitHub page
// (not its API, which has an hourly limit per address) and runs its installer silently (it also installs the virtual display driver, firewall rules and the service).
const serviceSteps = `
  Write-Host 'Serviço de transmissão: baixando...'
  if (Get-Service SunshineService -ErrorAction SilentlyContinue) {
    Stop-Service SunshineService -Force -ErrorAction SilentlyContinue
    Set-Service SunshineService -StartupType Disabled
  }
  $rel = 'https://github.com/ClassicOldSong/Apollo/releases/'
  $tag = Split-Path (Invoke-WebRequest ($rel + 'latest') -UseBasicParsing).BaseResponse.ResponseUri.AbsolutePath -Leaf
  $page = (Invoke-WebRequest ($rel + 'expanded_assets/' + $tag) -UseBasicParsing).Content
  $asset = [regex]::Matches($page, 'href="([^"]+/releases/download/[^"]+\.exe)"') | ForEach-Object { $_.Groups[1].Value } | Where-Object { $_ -notlike '*debug*' } | Select-Object -First 1
  if (-not $asset) { throw 'instalador não encontrado na página oficial' }
  $file = Join-Path $env:TEMP (Split-Path $asset -Leaf)
  Invoke-WebRequest ('https://github.com' + $asset) -OutFile $file -UseBasicParsing
  Write-Host 'Serviço de transmissão: instalando (inclui a tela virtual)...'
  Start-Process $file -ArgumentList '/S' -Wait
  if (-not (Get-Service ApolloService -ErrorAction SilentlyContinue)) { # 1 in 10 in the real test: it copies the files and skips its own last steps
    Write-Host 'Serviço de transmissão: terminando a instalação...'
    foreach ($bat in 'drivers\sudovda\install', 'scripts\migrate-config', 'scripts\add-firewall-rule', 'scripts\install-service', 'scripts\autostart-service') {
      & cmd.exe /c ('"' + (Join-Path $env:ProgramFiles "Apollo\$bat.bat") + '"') | Out-Host
    }
    if (-not (Get-Service ApolloService -ErrorAction SilentlyContinue)) { throw 'o serviço não foi criado; tente de novo' }
  }
  Remove-Item $file -ErrorAction SilentlyContinue
`

// displaySteps and gamepadSteps repair the two drivers from the installed service's own folder. gamepadSteps also
// runs after serviceSteps: that installer starts the driver's setup without waiting for it.
const displaySteps = `
  Write-Host 'Tela virtual: instalando...'
  & cmd.exe /c ('"' + (Join-Path $env:ProgramFiles 'Apollo\drivers\sudovda\install.bat') + '"') | Out-Null
`

const gamepadSteps = `
  Write-Host 'Controle virtual: instalando...'
  $pad = 'HKLM:\SYSTEM\CurrentControlSet\Services\ViGEmBus'
  for ($i = 0; $i -lt 30 -and -not (Test-Path $pad) -and (Get-Process vigembus_installer -ErrorAction SilentlyContinue); $i++) { Start-Sleep 2 }
  if (-not (Test-Path $pad)) {
    Start-Process (Join-Path $env:ProgramFiles 'Apollo\scripts\vigembus_installer.exe') -ArgumentList '/passive','/norestart' -Wait
  }
`

// audioSteps installs VB-Cable (free virtual audio device) from its official site, silently, so the game's
// sound goes only to whoever is playing. Windows needs a restart afterwards to use it.
const audioSteps = `
  Write-Host 'Alto-falante virtual: baixando...'
  $dir = Join-Path $env:TEMP 'pro2sir-vbcable'
  Remove-Item $dir -Recurse -Force -ErrorAction SilentlyContinue
  New-Item $dir -ItemType Directory | Out-Null
  $zip = Join-Path $dir 'vbcable.zip'
  Invoke-WebRequest 'https://download.vb-audio.com/Download_CABLE/VBCABLE_Driver_Pack45.zip' -OutFile $zip -UseBasicParsing
  Expand-Archive $zip -DestinationPath $dir
  Write-Host 'Alto-falante virtual: instalando...'
  Start-Process (Join-Path $dir 'VBCABLE_Setup_x64.exe') -ArgumentList '-i','-h' -Wait
  Write-Host 'O som só no celular começa a valer depois de reiniciar o PC.' -ForegroundColor DarkYellow
`

// installHostParts runs the chosen steps in one elevated window (one UAC prompt) that closes itself when done.
// parts are Need IDs.
func installHostParts(parts map[string]bool) error {
	steps := ""
	if parts["service"] {
		steps += serviceSteps // brings the virtual display driver too
	} else if parts["display"] {
		steps += displaySteps
	}
	if parts["service"] || parts["gamepad"] {
		steps += gamepadSteps
	}
	if parts["audio"] {
		steps += audioSteps
	}
	script := `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$Host.UI.RawUI.WindowTitle = 'PRO2SIR - instalando o que falta'
Start-Transcript ($PSCommandPath + '.log') | Out-Null
try {
  Write-Host 'PRO2SIR: instalando o que falta neste PC. Não feche esta janela.' -ForegroundColor DarkYellow
  [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
` + steps + `
  Write-Host 'Pronto! Esta janela fecha sozinha.' -ForegroundColor Green
  Start-Sleep 5
} catch {
  Write-Host ('Não deu certo: ' + $_.Exception.Message) -ForegroundColor Red
  Read-Host 'Aperte Enter para fechar'
}
`
	p := filepath.Join(os.TempDir(), "pro2sir-instalar.ps1")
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
