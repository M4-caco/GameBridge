; PRO2SIR installer (Inno Setup 6). Built by CI on Windows; installs per user, no admin needed.
#define AppVersion GetEnv("PRO2SIR_VERSION")
#if AppVersion == ""
  #define AppVersion "1.0.0"
#endif

[Setup]
AppId={{6F3B2C1A-8D47-4E8B-9A1F-2C5D7E9B0A13}
AppName=PRO2SIR
AppVersion={#AppVersion}
AppVerName=PRO2SIR {#AppVersion}
AppPublisher=PRO2SIR
DefaultDirName={localappdata}\Programs\PRO2SIR
DisableProgramGroupPage=yes
DisableWelcomePage=no
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\dist
OutputBaseFilename=PRO2SIR-Setup
SetupIconFile=..\host\assets\icon.ico
UninstallDisplayIcon={app}\PRO2SIR.exe
UninstallDisplayName=PRO2SIR
WizardStyle=modern
WizardImageFile=wizard-0.bmp,wizard-1.bmp,wizard-2.bmp,wizard-3.bmp,wizard-4.bmp
WizardSmallImageFile=wizard-small-0.bmp,wizard-small-1.bmp,wizard-small-2.bmp,wizard-small-3.bmp,wizard-small-4.bmp
WizardImageStretch=no
Compression=lzma2/ultra64
SolidCompression=yes
; Closes a running PRO2SIR before updating or uninstalling
CloseApplications=force
RestartApplications=no

[Languages]
Name: "pt"; MessagesFile: "compiler:Languages\BrazilianPortuguese.isl"

[Messages]
pt.WelcomeLabel2=Isto vai instalar o PRO2SIR no seu PC.%n%nCom ele, o celular encontra seus jogos e você joga no PC usando o controle conectado ao celular.%n%nO Sunshine (streaming) é configurado pelo próprio PRO2SIR na primeira vez que ele abrir.

[Tasks]
Name: "autostart"; Description: "Abrir o PRO2SIR com o Windows (minimizado na bandeja)"
Name: "desktopicon"; Description: "Criar atalho na área de trabalho"

[Files]
Source: "..\dist\PRO2SIR.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\dist\PRO2SIR-cli.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\PRO2SIR"; Filename: "{app}\PRO2SIR.exe"
Name: "{autodesktop}\PRO2SIR"; Filename: "{app}\PRO2SIR.exe"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "PRO2SIR"; ValueData: """{app}\PRO2SIR.exe"" --minimized"; Tasks: autostart

[Run]
Filename: "{app}\PRO2SIR.exe"; Description: "Abrir o PRO2SIR agora"; Flags: nowait postinstall skipifsilent
; automatic update (silent): reopen PRO2SIR in the tray afterwards
Filename: "{app}\PRO2SIR.exe"; Parameters: "--minimized"; Flags: nowait; Check: WizardSilent

[Code]
// The "start with Windows" value may also come from the app's own setting, so always remove it on uninstall.
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
    RegDeleteValue(HKEY_CURRENT_USER, 'Software\Microsoft\Windows\CurrentVersion\Run', 'PRO2SIR');
end;
