#ifndef MyAppVersion
  #define MyAppVersion "0.1.0"
#endif

#ifndef AppDir
  #define AppDir "..\..\..\dist\windows"
#endif

#ifndef OutputDir
  #define OutputDir "..\..\..\dist\installer"
#endif

#ifndef SetupIconFile
  #define SetupIconFile ""
#endif

#ifndef OutputBaseName
  #define OutputBaseName "MoteHalo-Setup-" + MyAppVersion
#endif

#ifndef CompressionMode
  #define CompressionMode "lzma2/normal"
#endif

#ifndef CompressionThreads
  #define CompressionThreads "8"
#endif

#define MyAppName "MoteHalo"
#define MyAppExeName "MoteHalo.exe"
#define MyAppPublisher "MoteHalo"
#define MyAppURL "https://github.com/xdd666t/MoteHalo"

[Setup]
AppId={{6D7A1E4C-9B25-4D18-9F42-5E1C8A3D7B61}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher={#MyAppPublisher}
AppPublisherURL={#MyAppURL}
AppSupportURL={#MyAppURL}
AppUpdatesURL={#MyAppURL}
DefaultDirName={localappdata}\Programs\MoteHalo
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=lowest
OutputDir={#OutputDir}
OutputBaseFilename={#OutputBaseName}
Compression={#CompressionMode}
SolidCompression=yes
LZMAUseSeparateProcess=yes
LZMANumBlockThreads={#CompressionThreads}
WizardStyle=modern
CloseApplications=yes
RestartApplications=no
ChangesAssociations=yes
UninstallDisplayIcon={app}\{#MyAppExeName}
#if SetupIconFile != ""
SetupIconFile={#SetupIconFile}
#endif

[Languages]
Name: "chinesesimplified"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[InstallDelete]
; 覆盖升级自旧版 Mote 时，自动清理遗留旧主程序、旧 CLI、旧图标与旧快捷方式，避免出现双图标
Type: files; Name: "{app}\Mote.exe"
Type: files; Name: "{app}\mote-cli.exe"
Type: files; Name: "{app}\Mote.ico"
Type: files; Name: "{autoprograms}\Mote.lnk"
Type: files; Name: "{autodesktop}\Mote.lnk"
Type: files; Name: "{userprograms}\Mote.lnk"
Type: files; Name: "{userdesktop}\Mote.lnk"

[Files]
Source: "{#AppDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{autoprograms}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\MoteHalo.ico"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\MoteHalo.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\{#MyAppExeName}"; Description: "{cm:LaunchProgram,{#StringChange(MyAppName, '&', '&&')}}"; Flags: nowait postinstall

[Code]
procedure StopRunningMoteHaloProcesses();
var
  ResultCode: Integer;
begin
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM MoteHalo.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM Mote.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(1000);
end;

procedure CleanupMyGoUpdateTempDirs();
var
  AppPath, ParentDir, AppDirName: string;
  FindRec: TFindRec;
  Pattern: string;
  I: Integer;
begin
  AppPath := RemoveBackslashUnlessRoot(ExpandConstant('{app}'));
  ParentDir := ExtractFileDir(AppPath);
  AppDirName := ExtractFileName(AppPath);
  if (ParentDir = '') or (AppDirName = '') or (CompareText(ParentDir, AppPath) = 0) then
    Exit;
  for I := 0 to 1 do
  begin
    if I = 0 then
      Pattern := AddBackslash(ParentDir) + '.' + AppDirName + '.update-*'
    else
      Pattern := AddBackslash(ParentDir) + '.mygo-update-*';
    if FindFirst(Pattern, FindRec) then
    begin
      try
        repeat
          if ((FindRec.Attributes and FILE_ATTRIBUTE_DIRECTORY) <> 0) and
             (FindRec.Name <> '.') and (FindRec.Name <> '..') then
            DelTree(AddBackslash(ParentDir) + FindRec.Name, True, True, True);
        until not FindNext(FindRec);
      finally
        FindClose(FindRec);
      end;
    end;
  end;
end;

procedure MigrateLegacyAutoStartRegistry();
var
  OldCmd: string;
begin
  if RegQueryStringValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'io.github.xdd666t.mote', OldCmd) then
  begin
    RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'io.github.xdd666t.mote');
    RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run', 'io.github.xdd666t.mote');
    RegWriteStringValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'io.github.xdd666t.motehalo', '"' + ExpandConstant('{app}\{#MyAppExeName}') + '" --mygo-opened-at-login');
  end;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  StopRunningMoteHaloProcesses();
  CleanupMyGoUpdateTempDirs();
  Result := '';
end;

procedure MigrateLegacyContextMenuRegistry();
begin
  if RegKeyExists(HKCU, 'Software\Classes\*\shell\MoteFileUnlocker') or
     RegKeyExists(HKCU, 'Software\Classes\Directory\shell\MoteFileUnlocker') then
  begin
    RegDeleteKeyIncludingSubkeys(HKCU, 'Software\Classes\*\shell\MoteFileUnlocker');
    RegDeleteKeyIncludingSubkeys(HKCU, 'Software\Classes\Directory\shell\MoteFileUnlocker');
    RegWriteStringValue(HKCU, 'Software\Classes\*\shell\MoteHaloFileUnlocker', '', '使用 MoteHalo 解除占用 / 强制删除');
    RegWriteStringValue(HKCU, 'Software\Classes\*\shell\MoteHaloFileUnlocker', 'Icon', '"' + ExpandConstant('{app}\{#MyAppExeName}') + '",0');
    RegWriteStringValue(HKCU, 'Software\Classes\*\shell\MoteHaloFileUnlocker\command', '', '"' + ExpandConstant('{app}\{#MyAppExeName}') + '" --unlocker-target="%1"');
    RegWriteStringValue(HKCU, 'Software\Classes\Directory\shell\MoteHaloFileUnlocker', '', '使用 MoteHalo 解除占用 / 强制删除');
    RegWriteStringValue(HKCU, 'Software\Classes\Directory\shell\MoteHaloFileUnlocker', 'Icon', '"' + ExpandConstant('{app}\{#MyAppExeName}') + '",0');
    RegWriteStringValue(HKCU, 'Software\Classes\Directory\shell\MoteHaloFileUnlocker\command', '', '"' + ExpandConstant('{app}\{#MyAppExeName}') + '" --unlocker-target="%1"');
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
  begin
    MigrateLegacyAutoStartRegistry();
    MigrateLegacyContextMenuRegistry();
  end;
end;

function InitializeUninstall(): Boolean;
begin
  StopRunningMoteHaloProcesses();
  Result := True;
end;

procedure CleanupAutoStartRegistry();
begin
  RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'io.github.xdd666t.motehalo');
  RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run', 'io.github.xdd666t.motehalo');
  RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'io.github.xdd666t.mote');
  RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run', 'io.github.xdd666t.mote');
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
  begin
    CleanupAutoStartRegistry();
    CleanupMyGoUpdateTempDirs();
  end;
end;
