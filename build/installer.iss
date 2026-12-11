; Windows installer for people who just want to click Next.
; Built by scripts/build-windows.ps1 after dist/dbdregion.exe exists:
;   ISCC /DAppVersion=1.2.3 build\installer.iss
; Writes dist\dbdregion-setup.exe.

#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif

[Setup]
; Never change AppId: it is how Windows finds an existing install to upgrade.
AppId={{7BA478A7-6BF7-4EDA-961E-EC49CD9AD854}
AppName=DBD Region Changer
AppVersion={#AppVersion}
AppPublisher=y0f
AppPublisherURL=https://github.com/y0f/dbd-region-changer
AppSupportURL=https://github.com/y0f/dbd-region-changer/issues
AppUpdatesURL=https://github.com/y0f/dbd-region-changer/releases/latest
DefaultDirName={autopf}\DBD Region Changer
DefaultGroupName=DBD Region Changer
DisableProgramGroupPage=yes
; The app itself needs administrator rights for firewall rules, so install
; for all users in Program Files.
PrivilegesRequired=admin
UsedUserAreasWarning=no
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
; The app's single-instance mutex: setup asks to close a running copy.
AppMutex=dcreg_{{c60ca70d-59a9-43c6-bd96-44f755b45095}
SetupIconFile=icon.ico
UninstallDisplayIcon={app}\dbdregion.exe
WizardStyle=modern
Compression=lzma2
SolidCompression=yes
OutputDir=..\dist
OutputBaseFilename=dbdregion-setup

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"

[Files]
Source: "..\dist\dbdregion.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\DBD Region Changer"; Filename: "{app}\dbdregion.exe"
Name: "{group}\Uninstall DBD Region Changer"; Filename: "{uninstallexe}"
Name: "{autodesktop}\DBD Region Changer"; Filename: "{app}\dbdregion.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\dbdregion.exe"; Description: "{cm:LaunchProgram,DBD Region Changer}"; Flags: nowait postinstall skipifsilent shellexec

[UninstallDelete]
; What the app remembers of a lock, or a reinstall would bring it back.
Type: files; Name: "{userappdata}\dbd-region-changer\applied_region"

[UninstallRun]
; A region lock is a pair of Windows Firewall rules that outlive the app.
; Remove them, or uninstalling would leave DBD blocked from those servers.
; Names match internal/firewall (ruleName and pendingRuleName).
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall delete rule name=""DBD Region Changer"""; Flags: runhidden; RunOnceId: "DelFirewallRule"
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall delete rule name=""DBD Region Changer (pending)"""; Flags: runhidden; RunOnceId: "DelPendingFirewallRule"
