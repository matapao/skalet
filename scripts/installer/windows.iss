[Setup]
AppId=app.skalet.install
AppName=Skalet
AppVersion={#Version}
DefaultDirName={autopf}\Skalet Installer
UsePreviousAppDir=no
DisableDirPage=yes
DisableProgramGroupPage=yes
UninstallDisplayName=Skalet local service
PrivilegesRequired=admin
ArchitecturesAllowed={#Arch}
ArchitecturesInstallIn64BitMode={#Arch}
InfoBeforeFile=welcome.txt
InfoAfterFile=finished.txt
Compression=lzma2
SolidCompression=yes
WizardStyle=modern

[Files]
Source: "skalet.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "windows-setup.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{commonprograms}\Open Skalet"; Filename: "{app}\skalet.exe"; Parameters: "open"; Flags: runminimized

[UninstallDelete]
Type: files; Name: "{app}\owner.json"

[Code]
function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  if CompareText(ExpandConstant('{app}'), ExpandConstant('{autopf}\Skalet Installer')) <> 0 then
    Result := 'Install the Skalet service in its system Program Files folder.';
end;

procedure ConfigureService(Action: String);
var
  Shell, Script: String;
  ResultCode: Integer;
begin
  Shell := ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe');
  Script := ExpandConstant('{app}\windows-setup.ps1');
  if not Exec(Shell, '-NoProfile -NonInteractive -ExecutionPolicy Bypass -File "' + Script + '" -Action ' + Action, '', SW_HIDE, ewWaitUntilTerminated, ResultCode) or (ResultCode <> 0) then
    RaiseException('Skalet could not ' + Action + ' its service. See the installer log in ' + ExpandConstant('{commonappdata}\Skalet\setup.log'));
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then ConfigureService('install');
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then ConfigureService('uninstall');
end;
