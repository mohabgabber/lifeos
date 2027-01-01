; Built by deployment/ci/windows.ps1. The MSI is embedded, so setup needs no network.
[Setup]
AppId={{14744ED6-4FC6-46D9-80C7-34C545C5376A}
AppName=LifeOS
AppVersion={#Version}
AppPublisher=Mohab Gabber
AppCopyright=Copyright (C) 2027 Mohab Gabber
AppContact=mohab.gabber@aktyvus.org
VersionInfoVersion={#Version}.0
VersionInfoDescription=LifeOS for Windows
VersionInfoProductName=LifeOS
DefaultDirName={autopf}\LifeOS
DefaultGroupName=LifeOS
DisableProgramGroupPage=yes
DisableDirPage=auto
WizardStyle=modern dynamic
SetupIconFile=runner\resources\app_icon.ico
UninstallDisplayIcon={app}\LifeOS.exe
OutputBaseFilename=LifeOS-{#Version}-Setup-x64
ArchitecturesAllowed=x64os
ArchitecturesInstallIn64BitMode=x64os
MinVersion=10.0.19041
PrivilegesRequired=admin
Compression=lzma2/normal
; Independent file streams let updates reuse unchanged runtime blocks.
SolidCompression=no
CloseApplications=yes
RestartApplications=no
SetupLogging=no

[Tasks]
Name: "wireguard"; Description: "Install WireGuard for Shield and Mesh"; GroupDescription: "Private networking"; Check: NeedsWireGuard
Name: "desktopicon"; Description: "Create a desktop shortcut"; GroupDescription: "Shortcuts"; Flags: unchecked

[Files]
Source: "{#ReleaseDir}\ShieldVPN.exe"; DestDir: "{commonpf64}\LifeOS Network"; Flags: ignoreversion
Source: "{#Edge}"; DestName: "WebView2.exe"; Flags: dontcopy nocompression
Source: "{#WireGuard}"; DestName: "WireGuard.msi"; Flags: dontcopy
; The Android-only JNI bridge and the compiler's machine-local manifest are not Windows runtime assets.
Source: "{#ReleaseDir}\*"; Excludes: "ShieldVPN.exe,ShieldLink.exe,dartjni.dll,native_assets.json,*.pdb,*.lib,*.exp"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "WireGuard-LICENSE.txt"; DestDir: "{app}"; Flags: ignoreversion; AfterInstall: CheckDesktopBoot

[Icons]
Name: "{group}\LifeOS"; Filename: "{app}\LifeOS.exe"; WorkingDir: "{app}"
Name: "{group}\LifeOS folder"; Filename: "{app}"
Name: "{group}\Getting started"; Filename: "{app}\GETTING-STARTED.txt"
Name: "{autodesktop}\LifeOS"; Filename: "{app}\LifeOS.exe"; WorkingDir: "{app}"; Tasks: desktopicon

[Registry]
Root: HKLM; Subkey: "Software\LifeOS\Desktop"; ValueType: string; ValueName: "Executable"; ValueData: "{app}\LifeOS.exe"; Flags: uninsdeletevalue uninsdeletekeyifempty

[UninstallRun]
Filename: "{commonpf64}\LifeOS Network\ShieldVPN.exe"; Parameters: "--remove"; Flags: runhidden waituntilterminated skipifdoesntexist; RunOnceId: "RemoveLifeOSNetwork"

[Run]
Filename: "{app}\LifeOS.exe"; Parameters: "--register-startup"; WorkingDir: "{app}"; Flags: waituntilterminated runasoriginaluser
Filename: "{app}\LifeOS.exe"; WorkingDir: "{app}"; Description: "Open LifeOS"; Flags: nowait postinstall skipifsilent runasoriginaluser

Filename: "{app}\LifeOS.exe"; WorkingDir: "{app}"; Flags: nowait runasoriginaluser; Check: ShouldRestartLifeOS

[Code]
var
  NetworkRemoved: Boolean;
  ClientExited: Boolean;
  BootFailed: Boolean;

function ShouldRestartLifeOS: Boolean;
begin
  Result := WizardSilent and (ExpandConstant('{param:LIFEOSUPDATE|0}') = '1');
end;

procedure CheckDesktopBoot;
var
  Code: Integer;
begin
  if not ShouldRestartLifeOS then exit;
  { Still inside the install transaction. No profile, migration, startup
    registration or user network request is allowed before this passes. }
  if not ExecAsOriginalUser(ExpandConstant('{app}\LifeOS.exe'), '--verify-update',
      ExpandConstant('{app}'), SW_HIDE, ewWaitUntilTerminated, Code)
      or (Code <> 73) then begin
    BootFailed := True;
    RaiseException('LifeOS could not start. Restoring the previous installation.');
  end;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Users: TArrayOfString;
  I: Integer;
  RunKey, OptionsKey, Entry, Exe: String;
begin
  if CurUninstallStep <> usUninstall then exit;
  { Setup can run as a different administrator. Only remove entries pointing
    to this installation, and keep explicit opt-outs and Windows policy. }
  Exe := '"' + ExpandConstant('{app}\LifeOS.exe') + '"';
  if not RegGetSubkeyNames(HKU, '', Users) then exit;
  for I := 0 to GetArrayLength(Users) - 1 do begin
    RunKey := Users[I] + '\Software\Microsoft\Windows\CurrentVersion\Run';
    OptionsKey := Users[I] + '\Software\LifeOS\Desktop';
    if RegQueryStringValue(HKU, RunKey, 'LifeOS', Entry) and
       ((CompareText(Entry, Exe) = 0) or (CompareText(Entry, Exe + ' --startup') = 0)) then begin
      RegDeleteValue(HKU, RunKey, 'LifeOS');
      RegDeleteValue(HKU, OptionsKey, 'StartAtLogin');
    end;
  end;
end;

function NeedsWireGuard: Boolean;
begin
  Result := IsAdminInstallMode and
    not FileExists(ExpandConstant('{commonpf64}\WireGuard\wireguard.exe'));
end;

function HasRuntime: Boolean;
var
 Key, Version: String;
begin
 Key := 'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}';
 Result := (RegQueryStringValue(HKLM32, Key, 'pv', Version) or
   ((not IsAdminInstallMode) and RegQueryStringValue(HKCU, Key, 'pv', Version))) and
   (Version <> '') and (Version <> '0.0.0.0');
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  Code: Integer;
begin
  if CurStep = ssPostInstall then begin
    if not Exec(ExpandConstant('{commonpf64}\LifeOS Network\ShieldVPN.exe'), '--install', '', SW_HIDE, ewWaitUntilTerminated, Code) or (Code <> 0) then
      RaiseException('Windows could not start LifeOS Network. Please repair LifeOS using Setup.');
    NetworkRemoved := False;
  end;
end;

procedure DeinitializeSetup;
var
  Code: Integer;
  Broker: String;
begin
  { A cancelled or failed file transaction may have restored the previous
    broker executable. Re-register it before leaving setup. }
  if BootFailed and ClientExited and FileExists(ExpandConstant('{app}\LifeOS.exe')) then
    ExecAsOriginalUser(ExpandConstant('{app}\LifeOS.exe'), '', ExpandConstant('{app}'),
      SW_SHOWNORMAL, ewNoWait, Code);
  if not NetworkRemoved then exit;
  Broker := ExpandConstant('{commonpf64}\LifeOS Network\ShieldVPN.exe');
  if FileExists(Broker) then begin
    if not Exec(Broker, '--install', '', SW_HIDE, ewWaitUntilTerminated, Code) or (Code <> 0) then
      MsgBox('Open LifeOS Setup to repair the network service.', mbError, MB_OK);
  end;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Status, I: Integer;
  Handoff, Running: String;
begin
  Result := '';
  Handoff := ExpandConstant('{param:LIFEOSHANDOFF|}');
  if ShouldRestartLifeOS and (Handoff <> '') and not ClientExited then begin
    Result := 'Restart this update from LifeOS.';
    if Length(Handoff) <> 36 then exit;
    for I := 1 to Length(Handoff) do
      if Pos(Handoff[I], '0123456789abcdefABCDEF-') = 0 then exit;
    Running := 'Local\LifeOS.Update.' + Handoff;
    if not CheckForMutexes(Running) then exit;
    CreateMutex(Running + '.Ready');
    for I := 1 to 300 do begin
      if not CheckForMutexes(Running) then begin
        ClientExited := True;
        break;
      end;
      Sleep(100);
    end;
    if not ClientExited then exit;
    Result := '';
  end;
  if FileExists(ExpandConstant('{commonpf64}\LifeOS Network\ShieldVPN.exe')) then begin
    if not Exec(ExpandConstant('{commonpf64}\LifeOS Network\ShieldVPN.exe'), '--remove', '', SW_HIDE, ewWaitUntilTerminated, Status) or (Status <> 0) then begin
      Result := 'Close active connections and restart LifeOS Setup.';
      exit;
    end;
    NetworkRemoved := True;
  end;
  if not HasRuntime then begin
    ExtractTemporaryFile('WebView2.exe');
    if not Exec(ExpandConstant('{tmp}\WebView2.exe'), '/silent /install', '', SW_HIDE, ewWaitUntilTerminated, Status) or not HasRuntime then begin
      Result := 'Could not install the WebView2 runtime for Hobbies. Restart Windows and try again.';
      exit;
    end;
  end;
  if not (WizardIsTaskSelected('wireguard') and NeedsWireGuard) then exit;
  ExtractTemporaryFile('WireGuard.msi');
  if not Exec(ExpandConstant('{sys}\msiexec.exe'),
      '/i "' + ExpandConstant('{tmp}\WireGuard.msi') + '" /qn /norestart DO_NOT_LAUNCH=1',
      '', SW_HIDE, ewWaitUntilTerminated, Status) then
    Result := 'Windows Installer could not start. ' + SysErrorMessage(Status)
  else if Status = 3010 then
    NeedsRestart := True
  else if Status <> 0 then
    Result := 'WireGuard installation failed (Windows Installer error ' + IntToStr(Status) +
      '). Retry, or go back and deselect WireGuard to install LifeOS without Mesh.';
end;
