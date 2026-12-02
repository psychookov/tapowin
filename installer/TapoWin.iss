; Instalador do TapoWin (Inno Setup 6). Compile com: iscc /DAppVersion=1.0.0 installer\TapoWin.iss
#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif

[Setup]
AppId={{7B3E2F54-5C1A-4E6B-9D0A-3F6A1C8E2B77}
AppName=TapoWin
AppVersion={#AppVersion}
AppPublisher=psychookov
AppPublisherURL=https://github.com/psychookov/tapowin
VersionInfoVersion={#AppVersion}
VersionInfoProductName=TapoWin
VersionInfoProductVersion={#AppVersion}
VersionInfoCompany=psychookov
VersionInfoDescription=Instalador do TapoWin
DefaultDirName={autopf}\TapoWin
DefaultGroupName=TapoWin
; Instala só para o usuário atual, sem pedir administrador.
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\dist
OutputBaseFilename=TapoWin-Setup-{#AppVersion}
SetupIconFile=..\res\icon.ico
UninstallDisplayIcon={app}\TapoWin.exe
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
DisableProgramGroupPage=yes
DisableDirPage=auto

[Languages]
Name: "brazilianportuguese"; MessagesFile: "compiler:Languages\BrazilianPortuguese.isl"

[Tasks]
Name: "desktopicon"; Description: "Criar um atalho na área de trabalho"; Flags: unchecked

[Files]
Source: "..\dist\TapoWin-installed.exe"; DestDir: "{app}"; DestName: "TapoWin.exe"; Flags: ignoreversion
Source: "..\THIRD_PARTY_LICENSES.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\dist-files\LEIAME.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\TapoWin"; Filename: "{app}\TapoWin.exe"
Name: "{autodesktop}\TapoWin"; Filename: "{app}\TapoWin.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\TapoWin.exe"; Description: "Abrir o TapoWin"; Flags: nowait postinstall skipifsilent

; Configuração, fotos e gravações ficam fora da pasta do programa e são mantidas ao desinstalar.
[Messages]
brazilianportuguese.FinishedLabel=O TapoWin foi instalado. Suas configurações, fotos e gravações são mantidas se você desinstalar.
