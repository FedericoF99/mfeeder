#ifndef AppVersion
  #error AppVersion must be passed to ISCC with /DAppVersion=major.minor.patch
#endif

[Setup]
AppId=mfeeder
AppName=mfeeder
AppVersion={#AppVersion}
DefaultDirName={localappdata}\Programs\mfeeder
DisableDirPage=yes
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
OutputDir=..\dist
OutputBaseFilename=mfeeder-setup
WizardStyle=modern
ChangesEnvironment=yes
CloseApplications=yes
CloseApplicationsFilter=mfeeder.exe,mfeederd.exe
RestartApplications=no
UninstallDisplayIcon={app}\mfeeder.exe

[Tasks]
Name: autostart; Description: "Start mfeeder when I sign in to Windows"

[Files]
Source: "..\dist\mfeeder.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\dist\mfeederd.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\mfeeder\Start recording"; Filename: "{app}\mfeederd.exe"; WorkingDir: "{app}"

[Run]
Filename: "{app}\mfeederd.exe"; WorkingDir: "{app}"; Description: "Start recording now"; Flags: postinstall nowait skipifsilent

[Code]
const
  EnvironmentKey = 'Environment';
  InstallerKey = 'Software\mfeeder\Setup';
  PathEntryName = 'PathEntry';
  TaskAuthor = 'mfeeder Setup';
  ProcessQueryLimitedInformation = $1000;
  Synchronize = $100000;
  TaskActionExec = 0;
  TaskEnumHidden = 1;
  TaskInstancesIgnoreNew = 2;
  TaskLogonInteractiveToken = 3;
  TaskRunLevelLUA = 0;
  TaskTriggerLogon = 9;
  WmClose = $0010;
  WaitObject0 = 0;

var
  TaskService, TaskFolder, ManualTask: Variant;
  TaskName, UserSID, UserAccount, ManualDaemon: String;
  StoppedDaemon: String;
  HasManagedTask, IntegrationFailed, SetupComplete: Boolean;

function GetWindowThreadProcessId(Window: HWND; var ProcessID: Cardinal): Cardinal;
  external 'GetWindowThreadProcessId@user32.dll stdcall';
function OpenProcess(Access: Cardinal; InheritHandle: BOOL; ProcessID: Cardinal): THandle;
  external 'OpenProcess@kernel32.dll stdcall';
function QueryFullProcessImageName(Process: THandle; Flags: Cardinal;
  FileName: String; var Size: Cardinal): BOOL;
  external 'QueryFullProcessImageNameW@kernel32.dll stdcall';
function WaitForSingleObject(Handle: THandle; Milliseconds: Cardinal): Cardinal;
  external 'WaitForSingleObject@kernel32.dll stdcall';
function CloseHandle(Handle: THandle): BOOL;
  external 'CloseHandle@kernel32.dll stdcall';

procedure ReadUserIdentity;
var
  Output: TExecOutput;
  ExitCode, Separator: Integer;
  Identity: String;
begin
  if UserSID <> '' then
    Exit;
  if not ExecAndCaptureOutput(ExpandConstant('{sys}\whoami.exe'), '/user /fo csv /nh',
    '', SW_HIDE, ewWaitUntilTerminated, ExitCode, Output) then
    RaiseException('Could not determine the current Windows user.');
  if (ExitCode <> 0) or Output.Error or (GetArrayLength(Output.StdOut) <> 1) then
    RaiseException('Could not determine the current Windows user.');
  Identity := Trim(Output.StdOut[0]);
  Separator := Pos('","', Identity);
  if (Separator = 0) or (Copy(Identity, Separator + 3, 4) <> 'S-1-') then
    RaiseException('Could not read the current Windows user SID.');
  UserAccount := Copy(Identity, 2, Separator - 2);
  UserSID := Copy(Identity, Separator + 3, Length(Identity) - Separator - 3);
  TaskName := 'mfeederd-' + UserSID;
end;

procedure ReadTasks(IncludeManualTask: Boolean);
var
  Tasks, Task, Definition, Actions, Action, Principal: Variant;
  I: Integer;
  Account: String;
begin
  ReadUserIdentity;
  TaskService := CreateOleObject('Schedule.Service');
  TaskService.Connect();
  TaskFolder := TaskService.GetFolder('\');
  HasManagedTask := False;
  ManualTask := Unassigned;
  ManualDaemon := '';
  Tasks := TaskFolder.GetTasks(TaskEnumHidden);
  for I := 1 to Tasks.Count do begin
    Task := Tasks.Item(I);
    if CompareText(Task.Name, TaskName) = 0 then begin
      Definition := Task.Definition;
      if CompareText(Definition.RegistrationInfo.Author, TaskAuthor) <> 0 then
        RaiseException('A different scheduled task already uses the name ' + TaskName + '.');
      HasManagedTask := True;
    end else if IncludeManualTask and (CompareText(Task.Name, 'mfeederd') = 0) then begin
      Definition := Task.Definition;
      Principal := Definition.Principal;
      Account := Principal.UserId;
      Actions := Definition.Actions;
      if (Actions.Count = 1) and
        (Principal.LogonType = TaskLogonInteractiveToken) and (Principal.RunLevel = TaskRunLevelLUA) and
        ((CompareText(Account, UserSID) = 0) or (CompareText(Account, UserAccount) = 0)) then begin
        Action := Actions.Item(1);
        if IDispatchInvoke(Action, False, 'Type', []) = TaskActionExec then begin
          if Action.Arguments = '' then begin
            ManualDaemon := RemoveQuotes(Action.Path);
            if CompareText(ExtractFileName(ManualDaemon), 'mfeederd.exe') = 0 then
              ManualTask := Task
            else
              ManualDaemon := '';
          end;
        end;
      end;
    end;
  end;
end;

procedure RegisterAutostartTask(XmlText: String);
var
  XmlFile: String;
  XmlBytes: AnsiString;
  Output: TExecOutput;
  ExitCode, I: Integer;
begin
  XmlFile := ExpandConstant('{tmp}\mfeeder-task.xml');
  { Preserve the UTF-16LE encoding used by Task Scheduler. }
  if Copy(XmlText, 1, 1) <> #$FEFF then
    XmlText := #$FEFF + XmlText;
  SetLength(XmlBytes, Length(XmlText) * 2);
  for I := 1 to Length(XmlText) do begin
    XmlBytes[I * 2 - 1] := AnsiChar(Ord(XmlText[I]) and $FF);
    XmlBytes[I * 2] := AnsiChar(Ord(XmlText[I]) shr 8);
  end;
  if not SaveStringToFile(XmlFile, XmlBytes, False) then
    RaiseException('Could not write the autostart task definition.');
  try
    if not ExecAndCaptureOutput(ExpandConstant('{sys}\schtasks.exe'),
      '/Create /TN "' + TaskName + '" /XML "' + XmlFile + '" /F /HRESULT',
      '', SW_HIDE, ewWaitUntilTerminated, ExitCode, Output) then
      RaiseException('Could not start the Windows task scheduler.');
    for I := 0 to GetArrayLength(Output.StdOut) - 1 do
      Log(Output.StdOut[I]);
    for I := 0 to GetArrayLength(Output.StdErr) - 1 do
      Log(Output.StdErr[I]);
    if ExitCode <> 0 then
      RaiseException('Could not register the autostart task (exit code ' + IntToStr(ExitCode) + ').');
  finally
    DeleteFile(XmlFile);
  end;
end;

procedure ConfigureAutostart;
var
  Definition, Registration, Settings, Principal, Trigger, Action: Variant;
begin
  if not WizardIsTaskSelected('autostart') then begin
    if HasManagedTask then
      TaskFolder.DeleteTask(TaskName, 0);
    Exit;
  end;

  Log('Creating the autostart task definition.');
  Definition := TaskService.NewTask(0);
  Registration := Definition.RegistrationInfo;
  Registration.Author := TaskAuthor;
  Log('Configuring the autostart task principal.');
  Principal := Definition.Principal;
  Principal.UserId := UserSID;
  Principal.LogonType := TaskLogonInteractiveToken;
  Principal.RunLevel := TaskRunLevelLUA;
  Log('Configuring the autostart task settings.');
  Settings := Definition.Settings;
  Settings.ExecutionTimeLimit := 'PT0S';
  Settings.DisallowStartIfOnBatteries := False;
  Settings.StopIfGoingOnBatteries := False;
  Settings.MultipleInstances := TaskInstancesIgnoreNew;
  Log('Configuring the autostart logon trigger.');
  Trigger := Definition.Triggers.Create(TaskTriggerLogon);
  Trigger.UserId := UserSID;
  Log('Configuring the autostart task action.');
  Action := Definition.Actions.Create(TaskActionExec);
  Action.Path := ExpandConstant('{app}\mfeederd.exe');
  Action.WorkingDirectory := ExpandConstant('{app}');
  Log('Registering the autostart task.');
  RegisterAutostartTask(Definition.XmlText);
end;

function StopDaemon(const OtherDaemon: String): Boolean;
var
  Window: HWND;
  ProcessID, WindowProcessID, Size: Cardinal;
  Process: THandle;
  FileName: String;
begin
  Result := True;
  Window := FindWindowByClassName('MFeederClass');
  if Window = 0 then
    Exit;

  Result := False;
  if GetWindowThreadProcessId(Window, ProcessID) = 0 then
    Exit;
  Process := OpenProcess(ProcessQueryLimitedInformation or Synchronize, False, ProcessID);
  if Process = 0 then
    Exit;
  try
    Size := 32768;
    SetLength(FileName, Size);
    if not QueryFullProcessImageName(Process, 0, FileName, Size) then
      Exit;
    SetLength(FileName, Size);
    Result := True;
    if (CompareText(FileName, ExpandConstant('{app}\mfeederd.exe')) <> 0) and
       (CompareText(FileName, OtherDaemon) <> 0) then
      Exit;
    { Wait for final SQLite writes and process exit before touching the binaries. }
    if (GetWindowThreadProcessId(Window, WindowProcessID) <> 0) and (WindowProcessID = ProcessID) then
      PostMessage(Window, WmClose, 0, 0);
    Result := WaitForSingleObject(Process, 25000) = WaitObject0;
    if Result and not IsUninstaller then
      StoppedDaemon := FileName;
  finally
    CloseHandle(Process);
  end;
end;

function FindPathEntry(const Path, Entry: String; var Start, Count: Integer): Boolean;
var
  Finish: Integer;
  Item: String;
begin
  Result := False;
  Start := 1;
  while Start <= Length(Path) do begin
    Finish := Start;
    while Finish <= Length(Path) do begin
      if Path[Finish] = ';' then
        Break;
      Finish := Finish + 1;
    end;
    Item := RemoveBackslashUnlessRoot(RemoveQuotes(Trim(Copy(Path, Start, Finish - Start))));
    if CompareText(Item, Entry) = 0 then begin
      if Finish <= Length(Path) then
        Finish := Finish + 1
      else if Start > 1 then
        Start := Start - 1;
      Count := Finish - Start;
      Result := True;
      Exit;
    end;
    Start := Finish + 1;
  end;
end;

procedure UpdatePath(Installing: Boolean);
var
  Path, OriginalPath, Entry, ManagedEntry: String;
  Start, Count: Integer;
  PathExists, Written: Boolean;
begin
  Path := '';
  PathExists := RegValueExists(HKCU, EnvironmentKey, 'Path');
  if PathExists and
    not RegQueryStringValue(HKCU, EnvironmentKey, 'Path', Path) then
    RaiseException('Could not read the Windows user PATH.');
  OriginalPath := Path;

  ManagedEntry := '';
  RegQueryStringValue(HKCU, InstallerKey, PathEntryName, ManagedEntry);
  Entry := ExpandConstant('{app}');
  if (ManagedEntry <> '') and ((not Installing) or (CompareText(ManagedEntry, Entry) <> 0)) then begin
    if FindPathEntry(Path, ManagedEntry, Start, Count) then
      Delete(Path, Start, Count);
    ManagedEntry := '';
  end;

  if Installing and not FindPathEntry(Path, Entry, Start, Count) then begin
    if Path = '' then
      Path := Entry
    else
      Path := Entry + ';' + Path;
    ManagedEntry := Entry;
  end;

  if Path <> OriginalPath then begin
    { RegWriteStringValue preserves an existing REG_EXPAND_SZ value. }
    if PathExists then
      Written := RegWriteStringValue(HKCU, EnvironmentKey, 'Path', Path)
    else
      Written := RegWriteExpandStringValue(HKCU, EnvironmentKey, 'Path', Path);
    if not Written then
      RaiseException('Could not update the Windows user PATH.');
  end;
  if ManagedEntry <> '' then begin
    if not RegWriteStringValue(HKCU, InstallerKey, PathEntryName, ManagedEntry) then
      RaiseException('Could not record the mfeeder PATH entry.');
  end else if RegValueExists(HKCU, InstallerKey, PathEntryName) then begin
    RegDeleteValue(HKCU, InstallerKey, PathEntryName);
    RegDeleteKeyIfEmpty(HKCU, InstallerKey);
  end;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  try
    ReadTasks(True);
    if not StopDaemon(ManualDaemon) then
      Result := 'mfeeder is still running. Close it in your Windows session and try again.';
  except
    Result := GetExceptionMessage;
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  Step, ErrorMessage: String;
begin
  if CurStep = ssPostInstall then begin
    Step := 'update the user PATH';
    try
      Log('Updating the user PATH.');
      UpdatePath(True);
      Step := 'configure autostart';
      ConfigureAutostart;
      Step := 'disable the previous scheduled task';
      if not VarIsEmpty(ManualTask) then
        ManualTask.Enabled := False;
    except
      ErrorMessage := GetExceptionMessage;
      IntegrationFailed := True;
      RaiseException('Could not ' + Step + ': ' + ErrorMessage);
    end;
  end else if CurStep = ssDone then begin
    SetupComplete := True;
  end;
end;

function GetCustomSetupExitCode: Integer;
begin
  Result := 0;
  if IntegrationFailed then
    Result := 10;
end;

procedure DeinitializeSetup;
var
  ExitCode: Integer;
begin
  if (not SetupComplete) and (StoppedDaemon <> '') and FileExists(StoppedDaemon) then
    if not Exec(StoppedDaemon, '', ExtractFileDir(StoppedDaemon), SW_HIDE, ewNoWait, ExitCode) then
      Log('Could not restart the previous daemon after Setup exited.');
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usAppMutexCheck then begin
    ReadTasks(False);
    if not StopDaemon('') then
      RaiseException('mfeeder is still running. Close it in your Windows session and try again.');
  end else if CurUninstallStep = usUninstall then begin
    if HasManagedTask then
      TaskFolder.DeleteTask(TaskName, 0);
    UpdatePath(False);
  end;
end;
