$ErrorActionPreference = 'Continue'; $ProgressPreference = 'SilentlyContinue'
"build: $((Get-CimInstance Win32_OperatingSystem).Caption) $([Environment]::OSVersion.Version)"
$src = @'
using System; using System.Runtime.InteropServices; using System.Threading;
public class A {
 [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Ansi)] public struct N { public int cb; public IntPtr hWnd; public int uID; public int uFlags; public int cm; public IntPtr hIcon; [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 128)] public string tip; public int st; public int sm; [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 256)] public string info; public int ver; [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 64)] public string title; public int ifl; public Guid g; public IntPtr bi; }
 [DllImport("shell32.dll", CharSet = CharSet.Ansi)] static extern bool Shell_NotifyIcon(int m, ref N n);
 [DllImport("user32.dll", CharSet = CharSet.Ansi)] static extern IntPtr CreateWindowEx(int e, string c, string n, int s, int x, int y, int w, int h, IntPtr p, IntPtr m, IntPtr i, IntPtr l);
 [DllImport("user32.dll")] static extern IntPtr LoadIcon(IntPtr h, IntPtr i);
 [DllImport("shell32.dll")] static extern int SHQueryUserNotificationState(out int s);
 static void Main(string[] a) { int s; SHQueryUserNotificationState(out s); Console.WriteLine("  estado=" + s + " (5 = aceita avisos)");
  N n = new N(); n.cb = Marshal.SizeOf(n); n.hWnd = CreateWindowEx(0, "STATIC", "", 0, 0, 0, 0, 0, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero); n.uFlags = 3; n.cm = 0x401; n.hIcon = LoadIcon(IntPtr.Zero, (IntPtr)32512);
  Console.WriteLine("  add=" + Shell_NotifyIcon(0, ref n)); n.uFlags |= 4; n.tip = "Apollo"; Shell_NotifyIcon(1, ref n); Thread.Sleep(3000);
  n.uFlags |= 0x10; n.title = "App launched"; n.info = a[0]; n.ifl = 4; Console.WriteLine("  aviso=" + Shell_NotifyIcon(1, ref n)); Thread.Sleep(9000); Shell_NotifyIcon(2, ref n); } }
'@
$dirs = 'C:\Program Files\Apollo', 'C:\Program Files\PRO2SIR\Transmissao'
foreach ($d in $dirs) { mkdir $d -Force | Out-Null; Add-Type -TypeDefinition $src -OutputAssembly "$d\sunshine.exe" -OutputType ConsoleApplication }
Set-Content C:\db.py "import sqlite3,sys,shutil,glob,os`nos.makedirs('C:/dbw',exist_ok=True)`n[shutil.copy(f,'C:/dbw') for f in glob.glob(sys.argv[1]+'*')]`nc=sqlite3.connect('C:/dbw/wpndatabase.db')`nprint('  BANCO',[r for r in c.execute('select RecordId,PrimaryId,HandlerType from NotificationHandler') if 'Notif' in str(r[1]) or '{' in str(r[1])])`nprint('  GUARDADOS',[r for r in c.execute('select HandlerId,Type,Payload from Notification')])"
function State {
  Get-ChildItem 'HKCU:\Control Panel\NotifyIconSettings' -ErrorAction SilentlyContinue | % { "  ICONE $($_.PSChildName): $(($_ | Get-ItemProperty).ExecutablePath) promovido=$(($_ | Get-ItemProperty).IsPromoted)" }
  reg query 'HKCU\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings' /s | ? { $_ } | % { "  $_" }
  python -I C:\db.py "$env:LOCALAPPDATA\Microsoft\Windows\Notifications\wpndatabase.db" }
"--- antes"; State
foreach ($d in $dirs) { "--- aviso de $d"; & "$d\sunshine.exe" 'um'; State }
"--- procurar o nome do programa nos registros do usuario"
reg query HKCU /s /f 'sunshine.exe' 2>$null | Select-Object -First 30
reg query HKLM\SOFTWARE /s /f 'Transmissao' 2>$null | Select-Object -First 20
"--- calado"
$k = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings'
Get-ChildItem $k -Recurse | ? { $_.PSChildName -match 'Aumid|Explorer.Notification|sunshine' } | % { "  calando $($_.Name)"; Set-ItemProperty $_.PSPath Enabled 0 -Type DWord }
& "$($dirs[1])\sunshine.exe" 'dois'; State
"--- outra pasta, calada antes do primeiro aviso"
$d = 'C:\Program Files\PRO2SIR\Nova'; mkdir $d -Force | Out-Null; Copy-Item "$($dirs[1])\sunshine.exe" $d
$j = Start-Process "$d\sunshine.exe" -ArgumentList 'tres' -PassThru; Start-Sleep 1
Get-ChildItem 'HKCU:\Control Panel\NotifyIconSettings' -ErrorAction SilentlyContinue | ? { ($_ | Get-ItemProperty).ExecutablePath -like '*Nova*' } | % { "  id $($_.PSChildName)"; New-Item "$k\NotifyIconGeneratedAumid_$($_.PSChildName)" -Force | New-ItemProperty -Name Enabled -Value 0 -PropertyType DWord | Out-Null }
$j | Wait-Process; State
