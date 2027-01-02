$ErrorActionPreference = 'Continue'; $ProgressPreference = 'SilentlyContinue'
function Go($exe, $a, $s = 120) { $p = Start-Process $exe -ArgumentList $a -PassThru; $p | Wait-Process -Timeout $s -ErrorAction SilentlyContinue; "[$(Split-Path $exe -Leaf) $a] saiu=$($p.HasExited) codigo=$($p.ExitCode)"; if (-not $p.HasExited) { $p.Kill() } }
function Uninst { foreach ($r in 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall','HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall') { Get-ChildItem $r | % { $p = $_ | Get-ItemProperty; if ($p.DisplayName -match 'Apollo|ViGEm|VBC|Pawn') { "  LINHA $($_.PSChildName) | $($p.DisplayName) | $($p.UninstallString) | sys=$($p.SystemComponent)" } } } }
function Rest { Uninst; "  servicos: $(Get-Service ApolloService, ViGEmBus, VBAudioVACMME, PawnIO -ErrorAction SilentlyContinue | % { $_.Name + '=' + $_.Status })"; "  driver sudo: $(pnputil /enum-drivers | Select-String 'sudovda|vigembus.inf')"; "  cert: $((Get-ChildItem Cert:\LocalMachine\Root, Cert:\LocalMachine\TrustedPublisher | ? Subject -match sudovda).Count)"; "  pnp: $(Get-PnpDevice | ? FriendlyName -match 'Sudo|Nefarius|VB-Audio' | % { $_.FriendlyName + '/' + $_.Status })" }
"build: $((Get-CimInstance Win32_OperatingSystem).Caption) $([Environment]::OSVersion.Version)"
(gh api repos/ClassicOldSong/Apollo/releases | ConvertFrom-Json) | Select-Object -First 8 | % { "$($_.tag_name) pre=$($_.prerelease) $($_.published_at) $(($_.assets | % { $_.name + ' ' + $_.digest + ' ' + $_.size }) -join ' ; ')"; if ($_.tag_name -like 'v0.4.[78]*') { $_.body } }
mkdir C:\dl | Out-Null
"--- controle sozinho"
Invoke-WebRequest 'https://github.com/nefarius/ViGEmBus/releases/download/v1.21.442.0/ViGEmBus_1.21.442_x64_x86_arm64.exe' -OutFile C:\dl\vigem.exe -UseBasicParsing
(Get-FileHash C:\dl\vigem.exe).Hash
$w = [Diagnostics.Stopwatch]::StartNew(); Go C:\dl\vigem.exe '/exenoui /quiet /norestart'; "$($w.Elapsed.TotalSeconds) s"; Rest
"--- servico 0.4.6"
gh release download v0.4.6 -R ClassicOldSong/Apollo -p '*.exe' -D C:\dl\a46
$d = 'C:\Program Files\PRO2SIR\Transmissao'
mkdir "$d\config" | Out-Null; Set-Content "$d\config\sunshine.conf" 'system_tray = disabled' -Encoding ASCII
$w.Restart(); Go (Get-ChildItem C:\dl\a46\*.exe | Select-Object -First 1).FullName "/S /D=$d"; "$($w.Elapsed.TotalSeconds) s"; Rest
Start-Sleep 12
Get-Content "$d\config\sunshine.conf"; Select-String -Path "$d\config\sunshine.log" -Pattern 'tray|version' | % Line
function Icons { Get-ChildItem 'HKCU:\Control Panel\NotifyIconSettings' -ErrorAction SilentlyContinue | ? { ($_ | Get-ItemProperty).ExecutablePath -like '*sunshine*' } | % { "  ICONE $($_.PSChildName): $(($_ | Get-ItemProperty | Select-Object * -ExcludeProperty PS*, IconSnapshot, UID | ConvertTo-Json -Compress))" }; Get-ChildItem 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings' -ErrorAction SilentlyContinue | % { "  AVISOS $($_.PSChildName): $(($_ | Get-ItemProperty | Select-Object * -ExcludeProperty PS* | ConvertTo-Json -Compress))" } }
Icons
function Aviso($n) {
  $t = Get-Date
  $hex = -join ([Text.Encoding]::ASCII.GetBytes("-----BEGIN CERTIFICATE-----`nMIIB`n-----END CERTIFICATE-----`n") | % { $_.ToString('x2') })
  $j = Start-Job { param($h, $n) try { (Invoke-WebRequest "http://127.0.0.1:47989/pair?uniqueid=$n&uuid=1&devicename=teste&updateState=1&phrase=getservercert&salt=00112233445566778899aabbccddeeff&clientcert=$h" -UseBasicParsing -TimeoutSec 8).Content } catch { $_.Exception.Message } } -ArgumentList $hex, $n
  Start-Sleep 12; "  resposta: $(Receive-Job $j)"
  Get-WinEvent -FilterHashtable @{ LogName = 'Microsoft-Windows-PushNotification-Platform/Operational'; StartTime = $t } -ErrorAction SilentlyContinue | Sort-Object TimeCreated | % { "  EVENTO $($_.Id) $($_.Message -replace '\s+', ' ')" } | Select-Object -First 25
  Icons
}
"--- aviso 1"; Aviso 'AAAA1111'
"--- aviso 2, com o botao do Windows desligado"
$id = Get-ChildItem 'HKCU:\Control Panel\NotifyIconSettings' -ErrorAction SilentlyContinue | ? { ($_ | Get-ItemProperty).ExecutablePath -like '*Transmissao\sunshine.exe' } | Select-Object -First 1
$keys = @('{6D809377-6AF0-444B-8957-A3773F02200E}\PRO2SIR\Transmissao\sunshine.exe'); if ($id) { $keys += "NotifyIconGeneratedAumid_$($id.PSChildName)" }
foreach ($k in $keys) { $r = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey("Software\Microsoft\Windows\CurrentVersion\Notifications\Settings\$k"); $r.SetValue('Enabled', 0, 'DWord'); $r.Close() }
Aviso 'BBBB2222'
"--- tirar tudo"
Stop-Service ApolloService -Force
Push-Location "$d\drivers\sudovda"; cmd /c dir /b
.\nefconc.exe --remove-device-node --hardware-id root\sudomaker\sudovda --class-guid "4D36E968-E325-11CE-BFC1-08002BE10318" 2>&1
.\nefconc.exe --uninstall-driver --inf-path "SudoVDA.inf" 2>&1; "codigo $LASTEXITCODE"
Pop-Location
foreach ($s in 'root', 'TrustedPublisher') { certutil -delstore $s 3C918FC73525AD8B1521B6DB26B71F694277CC49 | Select-Object -Last 1 }
Go "$d\Uninstall.exe" "/S _?=$d"
Get-ChildItem $d -Recurse -ErrorAction SilentlyContinue | % FullName | Select-Object -First 30
$g = Get-ChildItem 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall' | ? { ($_ | Get-ItemProperty).DisplayName -eq 'ViGEm Bus Driver' } | % PSChildName
Go "$env:SystemRoot\System32\msiexec.exe" "/x $g /qn /norestart"
Rest
"atalhos: $(Test-Path "$env:ProgramData\Microsoft\Windows\Start Menu\Programs\Apollo") firewall: $((Get-NetFirewallRule -DisplayName Apollo -ErrorAction SilentlyContinue).Count) chave: $(Test-Path HKLM:\SOFTWARE\SudoMaker) PATH: $([Environment]::GetEnvironmentVariable('Path','Machine') -match 'PRO2SIR')"
"--- 0.4.8"
gh release download v0.4.8 -R ClassicOldSong/Apollo -p '*.exe' -D C:\dl\a48
Get-ChildItem C:\dl\a48 | % { "$($_.Name) $((Get-FileHash $_.FullName).Hash)" }
Remove-Item $d -Recurse -Force; mkdir "$d\config" | Out-Null; Set-Content "$d\config\sunshine.conf" 'system_tray = disabled' -Encoding ASCII
$e = (Get-ChildItem C:\dl\a48\*.exe | Select-Object -First 1).FullName
if ($e) { Go $e "/S /D=$d"; Start-Sleep 12; Select-String -Path "$d\config\sunshine.log" -Pattern 'tray|version' | % Line; "--- aviso no 0.4.8"; Aviso 'CCCC3333' }
"--- licenca do VB"
$h = (Invoke-WebRequest 'https://vb-audio.com/Services/licensing.htm' -UseBasicParsing).Content -replace '<[^>]+>', ' ' -replace '&nbsp;', ' ' -replace '\s+', ' '; $h.Substring(0, [Math]::Min(9000, $h.Length))
