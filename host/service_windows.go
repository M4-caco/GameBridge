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

// cpuSteps installs what reads the CPU's temperature, which Windows doesn't tell: LibreHardwareMonitor (open source) and
// its signed driver, PawnIO. It runs as a system task from boot, so there is no window or icon, with its own page on
// port 8085, where lhmCPUTemp reads. Both versions are pinned: they run with full rights.
const cpuSteps = `
  $get = {
    param($url, $hash, $file)
    Invoke-WebRequest $url -OutFile $file -UseBasicParsing
    if ((Get-FileHash $file).Hash -ne $hash) { Remove-Item $file; throw 'o arquivo baixado não é o esperado' }
  }
  $pawn = Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\PawnIO' -ErrorAction SilentlyContinue
  if (-not $pawn -or [version]$pawn.DisplayVersion -lt [version]'2.0') {
    Write-Host 'Temperatura da CPU: instalando o driver...'
    $file = Join-Path $env:TEMP 'PawnIO_setup.exe'
    & $get 'https://github.com/namazso/PawnIO.Setup/releases/download/2.2.0/PawnIO_setup.exe' '1F519A22E47187F70A1379A48CA604981C4FCF694F4E65B734AAA74A9FBA3032' $file
    Start-Process $file -ArgumentList '-install','-silent' -Wait
    Remove-Item $file -ErrorAction SilentlyContinue
  }
  Write-Host 'Temperatura da CPU: instalando o leitor...'
  $task = 'PRO2SIR Sensores'
  $dir = Join-Path $env:ProgramFiles $task
  Stop-ScheduledTask $task -ErrorAction SilentlyContinue
  Get-Process LibreHardwareMonitor -ErrorAction SilentlyContinue | Stop-Process -Force
  $zip = Join-Path $env:TEMP 'pro2sir-sensores.zip'
  & $get 'https://github.com/LibreHardwareMonitor/LibreHardwareMonitor/releases/download/v0.9.6/LibreHardwareMonitor.zip' '086D9F1B5A99E643EDC2CFAAAC16051685B551E4C5AC0B32A57C58C0E529C001' $zip
  Expand-Archive $zip -DestinationPath $dir -Force
  Remove-Item $zip
  $off = 'mainboard','ram','gpu','powerMonitor','fanController','hdd','nic','psu','battery' | ForEach-Object { '<add key="' + $_ + 'MenuItem" value="false" />' }
  '<?xml version="1.0" encoding="utf-8"?><configuration><appSettings><add key="runWebServerMenuItem" value="true" /><add key="startMinMenuItem" value="true" />' + ($off -join '') + '</appSettings></configuration>' |
    Set-Content (Join-Path $dir 'LibreHardwareMonitor.config') -Encoding UTF8
  Register-ScheduledTask $task -Force -Action (New-ScheduledTaskAction (Join-Path $dir 'LibreHardwareMonitor.exe') -WorkingDirectory $dir) -Trigger (New-ScheduledTaskTrigger -AtStartup) -User 'SYSTEM' -RunLevel Highest -Settings (New-ScheduledTaskSettingsSet -ExecutionTimeLimit 0 -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries) | Out-Null
  Start-ScheduledTask $task
  $ok = $false
  for ($i = 0; $i -lt 30 -and -not $ok; $i++) {
    Start-Sleep 1
    try { $ok = (Invoke-WebRequest 'http://127.0.0.1:8085/data.json' -UseBasicParsing -TimeoutSec 3).StatusCode -eq 200 } catch {}
  }
  if (-not $ok) { throw 'o leitor da temperatura não abriu; tente de novo' }
`

// installHostParts runs the chosen steps in one elevated window (one UAC prompt) that closes itself when done.
// parts are Need IDs, or "cpu" (temperature, optional).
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
	if parts["cpu"] {
		steps += cpuSteps
	}
	script := `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$env:PSModulePath = "$env:ProgramFiles\WindowsPowerShell\Modules;$PSHOME\Modules" # not another PowerShell's, if one started PRO2SIR
$Host.UI.RawUI.WindowTitle = 'PRO2SIR - instalando o que falta'
Start-Transcript ($PSCommandPath + '.log') -ErrorAction SilentlyContinue | Out-Null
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
	name := "pro2sir-instalar.ps1"
	if parts["cpu"] {
		name = "pro2sir-cpu.ps1" // may run while the other window is still open: they can't share the script and its log
	}
	p := filepath.Join(os.TempDir(), name)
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
