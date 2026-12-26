; Windows installer of the Go version (Inno Setup 6.3 or later). The AppId,
; the install directory and the AppUserModelID are the 3.1 (Flutter)
; installer's, so that it installs over 3.1 as an upgrade, and so does
; WinSparkle, which runs it with /SILENT /SP- /NOICONS.
;
;   scripts/package.sh windows-x64|windows-arm64 with ISCC set runs:
;   iscc /DAppVersion=3.2.0 /DAppArch=x64 /DSourceDir=<the app's folder> \
;     /DOutputDir=<dir> /DOutputBaseFilename=<name> mygo\packaging\windows\installer.iss

#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif
#ifndef AppArch
  #define AppArch "x64"
#endif
#ifndef SourceDir
  #error SourceDir is required: the folder package.sh made, with YesPlayMusic.exe
#endif
#ifndef OutputDir
  #define OutputDir "..\..\..\dist"
#endif
#define AppUserModelId "0xTangerine.YesPlayMusic"

[Setup]
AppId={{6F2C3E2A-6E1B-4C55-9C2A-3D2B0E9A7B10}
AppName=YesPlayMusic
AppVersion={#AppVersion}
AppPublisher=0xTangerine
AppPublisherURL=https://github.com/AleHeinesen/YesPlayMusic-Enhanced
AppSupportURL=https://github.com/AleHeinesen/YesPlayMusic-Enhanced/issues
AppUpdatesURL=https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases
DefaultDirName={localappdata}\Programs\YesPlayMusic
DefaultGroupName=YesPlayMusic
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
LicenseFile=..\..\..\LICENSE
OutputDir={#OutputDir}
#ifdef OutputBaseFilename
OutputBaseFilename={#OutputBaseFilename}
#else
OutputBaseFilename=YesPlayMusic-{#AppVersion}-windows-{#AppArch}-setup
#endif
SetupIconFile=app_icon.ico
UninstallDisplayIcon={app}\YesPlayMusic.exe
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
#if AppArch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#elif AppArch == "x64"
; x64compatible also lets x64 run emulated on Arm64 Windows, as 3.1's did.
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#else
  #error Unsupported AppArch; expected x64 or arm64
#endif
PrivilegesRequiredOverridesAllowed=dialog
CloseApplications=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[InstallDelete]
; What the Flutter app (3.0, 3.1) left in the folder: its engine, plugins and
; assets. Keep {app}\data intact because Go Enhanced stores portable user data there.
Type: filesandordirs; Name: "{app}\data\flutter_assets"
Type: files; Name: "{app}\*.dll"

[UninstallDelete]
; Remove the self-contained data directory on uninstall so no leftovers remain.
Type: filesandordirs; Name: "{app}\data"

[Files]
Source: "{#SourceDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{autoprograms}\YesPlayMusic"; Filename: "{app}\YesPlayMusic.exe"; AppUserModelID: "{#AppUserModelId}"
Name: "{autodesktop}\YesPlayMusic"; Filename: "{app}\YesPlayMusic.exe"; AppUserModelID: "{#AppUserModelId}"; Tasks: desktopicon

[Registry]
; The app registers its icon (IconUri) itself, in its data folder, at start.
Root: HKCU; Subkey: "Software\Classes\AppUserModelId\{#AppUserModelId}"; ValueType: string; ValueName: "DisplayName"; ValueData: "YesPlayMusic"; Flags: uninsdeletekey
Root: HKCU; Subkey: "Software\Classes\AppUserModelId\{#AppUserModelId}"; ValueType: none; ValueName: "IconUri"; Flags: deletevalue

[Run]
Filename: "{app}\YesPlayMusic.exe"; Description: "{cm:LaunchProgram,YesPlayMusic}"; Flags: nowait postinstall skipifsilent
Filename: "{app}\YesPlayMusic.exe"; Parameters: "--relaunch"; Flags: nowait; Check: ShouldRelaunchSilent

[Code]
function ShouldRelaunchSilent: Boolean;
begin
  Result := WizardSilent and (ExpandConstant('{param:RELAUNCH|0}') = '1');
end;
// The app keeps running in the tray when its window is closed (the default),
// and then neither the Restart Manager's request (CloseApplications) nor
// WinSparkle's (3.1) ends it: Setup waits at "Closing applications..." and the
// uninstaller leaves the running exe behind. So both end the copy that runs
// from {app} themselves first, and wait until its exe is free (it can stay
// locked a moment after the process ends); copies elsewhere, such as a
// portable one, keep running.
procedure StopAppRunningFrom(Dir: String);
var
  Exe, Script: String;
  ResultCode: Integer;
begin
  Dir := AddBackslash(Dir);
  StringChangeEx(Dir, '''', '''''', True);
  Exe := Dir + 'YesPlayMusic.exe';
  // Exits 0 when none ran, 1 once they ended and the exe is free, 2 when it
  // stayed locked for 10 seconds.
  Script :=
    '$p = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -eq ''YesPlayMusic.exe'' -and ' +
    '$_.ExecutablePath -and $_.ExecutablePath.StartsWith(''' + Dir + ''', ''OrdinalIgnoreCase'') }); ' +
    'if ($p.Count -eq 0) { exit 0 }; ' +
    '$p | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }; ' +
    '$p | ForEach-Object { Wait-Process -Id $_.ProcessId -Timeout 10 -ErrorAction SilentlyContinue }; ' +
    'for ($i = 0; $i -lt 50; $i++) { if (-not (Test-Path -LiteralPath ''' + Exe + ''')) { exit 1 }; ' +
    'try { [IO.File]::Open(''' + Exe + ''', ''Open'', ''ReadWrite'', ''None'').Close(); exit 1 } ' +
    'catch { Start-Sleep -Milliseconds 200 } }; exit 2';
  Log('Stopping YesPlayMusic.exe running from ' + ExpandConstant('{app}'));
  if Exec(ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe'),
    '-NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "' + Script + '"',
    '', SW_HIDE, ewWaitUntilTerminated, ResultCode) then
    Log(Format('Stopping YesPlayMusic.exe: exit code %d', [ResultCode]))
  else
    Log('Stopping YesPlayMusic.exe: ' + SysErrorMessage(ResultCode));
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  // Runs before Setup looks for applications using the files.
  StopAppRunningFrom(ExpandConstant('{app}'));
  Result := '';
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
    StopAppRunningFrom(ExpandConstant('{app}'));
end;
