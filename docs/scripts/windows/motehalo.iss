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

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  StopRunningMoteHaloProcesses();
  CleanupMyGoUpdateTempDirs();
  Result := '';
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
