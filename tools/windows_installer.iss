; Legend Clover X Offline - Inno Setup 6 Installer Script
; Encoded in UTF-8 with BOM (CRLF) for full Unicode CJK/JP wizard support.

#ifndef AppVersion
  #define AppVersion "6.0.1"
#endif
#ifndef VersionInfoVersion
  #define VersionInfoVersion AppVersion + ".0"
#endif
#ifndef SourceDir
  #define SourceDir "..\out\windows_v6.0.1"
#endif
#ifndef OutputDir
  #define OutputDir "..\out"
#endif
#ifndef OutputBaseName
  #define OutputBaseName "legeclo-v" + AppVersion + "-win64-setup"
#endif

[Setup]
AppId={{A7C4F8D2-6E31-4B9A-9D5E-2B8F4E1C6000}
AppName=Legend Clover X Offline
AppVersion={#AppVersion}
AppVerName=Legend Clover X Offline v{#AppVersion}
AppPublisher=LegecloOffline
DefaultDirName={localappdata}\Programs\Legend Clover X Offline
DefaultGroupName=Legend Clover X Offline
DisableDirPage=no
UsePreviousAppDir=yes
DisableProgramGroupPage=yes
DirExistsWarning=no
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir={#OutputDir}
OutputBaseFilename={#OutputBaseName}
#ifdef IconFile
SetupIconFile={#IconFile}
#endif
UninstallDisplayName=Legend Clover X Offline
UninstallDisplayIcon={app}\legeclox_cl.exe
WizardStyle=modern
Compression=lzma2/normal
SolidCompression=yes
ShowLanguageDialog=auto
LanguageDetectionMethod=uilanguage
CloseApplications=yes
CloseApplicationsFilter=*.exe,*.dll
RestartApplications=no
VersionInfoVersion={#VersionInfoVersion}
VersionInfoProductName=Legend Clover X Offline
VersionInfoDescription=Legend Clover X Offline Setup
VersionInfoCompany=LegecloOffline

[Languages]
Name: "chinesetrad"; MessagesFile: "inno_lang\ChineseTraditional.isl"
Name: "chinesesimp"; MessagesFile: "inno_lang\ChineseSimplified.isl"
Name: "japanese"; MessagesFile: "compiler:Languages\Japanese.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"

[CustomMessages]
chinesetrad.DirSpaceNotice=提示：完整語音與圖資於啟動器內下載後約需 10 GB 空間，建議選擇剩餘容量充裕的磁碟（例如 D:\）。
chinesesimp.DirSpaceNotice=提示：完整语音与图资在启动器内下载后约需 10 GB 空间，建议选择剩余容量充裕的磁盘（例如 D:\）。
japanese.DirSpaceNotice=ヒント：ランチャー内でフルボイスとリソースをダウンロードすると約 10 GB の空き容量が必要です。空き容量に余裕のあるドライブ（例：D:\）へのインストールをおすすめします。
english.DirSpaceNotice=Tip: Downloading full voice and asset packs in the launcher requires about 10 GB of free space. Choosing a drive with ample space (e.g., D:\) is recommended.

chinesetrad.LaunchGame=立即啟動 Legend Clover X Offline
chinesesimp.LaunchGame=立即启动 Legend Clover X Offline
japanese.LaunchGame=今すぐ Legend Clover X Offline を起動する
english.LaunchGame=Launch Legend Clover X Offline

chinesetrad.AppRunningInstallMsg=偵測到目標資料夾中的 Legend Clover X Offline（legeclox_cl.exe 或 LegecloOffline.exe）仍在執行。%n%n請先關閉遊戲與離線啟動器，再點擊「重試」繼續安裝，或點擊「取消」離開。
chinesesimp.AppRunningInstallMsg=检测到目标文件夹中的 Legend Clover X Offline（legeclox_cl.exe 或 LegecloOffline.exe）仍在运行。%n%n请先关闭游戏与离线启动器，再点击“重试”继续安装，或点击“取消”退出。
japanese.AppRunningInstallMsg=インストール先フォルダーの Legend Clover X Offline（legeclox_cl.exe または LegecloOffline.exe）が実行中です。%n%nゲームとオフラインランチャーを終了してから「再試行」をクリックするか、「キャンセル」で終了してください。
english.AppRunningInstallMsg=Legend Clover X Offline (legeclox_cl.exe or LegecloOffline.exe) is still running in the destination folder.%n%nPlease close the game and offline launcher, then click Retry to continue, or Cancel to exit.

chinesetrad.AppRunningUninstallMsg=偵測到 Legend Clover X Offline（legeclox_cl.exe 或 LegecloOffline.exe）正在執行中。%n%n是否自動關閉相關程序並繼續解除安裝？選擇「否」將取消解除安裝。
chinesesimp.AppRunningUninstallMsg=检测到 Legend Clover X Offline（legeclox_cl.exe 或 LegecloOffline.exe）正在运行中。%n%n是否自动关闭相关进程并继续卸载？选择“否”将取消卸载。
japanese.AppRunningUninstallMsg=Legend Clover X Offline（legeclox_cl.exe または LegecloOffline.exe）が実行中です。%n%n関連プロセスを自動的に終了してアンインストールを続行しますか？「いいえ」を選ぶと中止します。
english.AppRunningUninstallMsg=Legend Clover X Offline (legeclox_cl.exe or LegecloOffline.exe) is currently running.%n%nDo you want to close these processes automatically and continue uninstalling? Choosing No will cancel uninstallation.

chinesetrad.UninstallKeepDataConfirm=是否連同您的遊戲存檔（save_data、legeclox_cl_Data\user_data）與已下載資源包（assets、legeclox_cl_Data\resource）一併刪除？%n%n選擇「否」（預設）將完整保留存檔與資源包，方便日後重新安裝時直接延續進度。
chinesesimp.UninstallKeepDataConfirm=是否连同您的游戏存档（save_data、legeclox_cl_Data\user_data）与已下载资源包（assets、legeclox_cl_Data\resource）一并删除？%n%n选择“否”（默认）将完整保留存档与资源包，方便日后重新安装时直接延续进度。
japanese.UninstallKeepDataConfirm=ゲームのセーブデータ（save_data、legeclox_cl_Data\user_data）およびダウンロード済みリソース（assets、legeclox_cl_Data\resource）もあわせて削除しますか？%n%n「いいえ」（既定）を選ぶとセーブデータとリソースは保持され、再インストール時にそのまま引き継げます。
english.UninstallKeepDataConfirm=Do you also want to delete your saved game data (save_data, legeclox_cl_Data\user_data) and downloaded asset packs (assets, legeclox_cl_Data\resource)?%n%nChoosing No (default) preserves your saves and downloaded assets so you can resume seamlessly after reinstalling.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"

[InstallDelete]
; Clean up legacy root-level offline files if upgrading over an older flat layout
Type: files; Name: "{app}\LegecloOffline.exe"
Type: files; Name: "{app}\core_data.zip"
Type: files; Name: "{app}\legeclo_offline.ini"

[Files]
Source: "{#SourceDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs; Excludes: "save_data\*,assets\*,legeclox_cl_Data\user_data\*,legeclox_cl_Data\resource\*,legeclox_cl_Data\cache\*,legeclox_cl_Data\PlayerPrefs\*,legeclox_cl.exe.WebView2\*,*.log,offline\*.log,offline\legeclo_offline.ini,legeclo_offline.ini,*setup*.exe"

[Icons]
Name: "{group}\Legend Clover X Offline"; Filename: "{app}\legeclox_cl.exe"; WorkingDir: "{app}"; IconFilename: "{app}\legeclox_cl.exe"
Name: "{group}\{cm:UninstallProgram,Legend Clover X Offline}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\Legend Clover X Offline"; Filename: "{app}\legeclox_cl.exe"; WorkingDir: "{app}"; IconFilename: "{app}\legeclox_cl.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\legeclox_cl.exe"; WorkingDir: "{app}"; Description: "{cm:LaunchGame}"; Flags: nowait postinstall skipifsilent

[Code]
const
  GENERIC_WRITE_FLAG = $40000000;
  OPEN_EXISTING_FLAG = 3;
  FILE_ATTRIBUTE_NORMAL_FLAG = $80;
  ERROR_SHARING_VIOLATION = 32;

function CreateFileW(
  lpFileName: string;
  dwDesiredAccess: Cardinal;
  dwShareMode: Cardinal;
  lpSecurityAttributes: Cardinal;
  dwCreationDisposition: Cardinal;
  dwFlagsAndAttributes: Cardinal;
  hTemplateFile: Integer
): Integer;
  external 'CreateFileW@kernel32.dll stdcall';

function CloseHandle(hObject: Integer): Boolean;
  external 'CloseHandle@kernel32.dll stdcall';

function SetEnvironmentVariableW(
  lpName: string;
  lpValue: string
): Boolean;
  external 'SetEnvironmentVariableW@kernel32.dll stdcall';

function ClearEnvironmentVariableW(
  lpName: string;
  lpValue: Cardinal
): Boolean;
  external 'SetEnvironmentVariableW@kernel32.dll stdcall';

var
  DirNoticeLabel: TNewStaticText;

function IsExeFileLocked(const FilePath: String): Boolean;
var
  Handle: Integer;
begin
  Result := False;
  if not FileExists(FilePath) then
    Exit;
  Handle := CreateFileW(FilePath, GENERIC_WRITE_FLAG, 0, 0, OPEN_EXISTING_FLAG, FILE_ATTRIBUTE_NORMAL_FLAG, 0);
  if Handle <> -1 then
    CloseHandle(Handle)
  else if DLLGetLastError = ERROR_SHARING_VIOLATION then
    Result := True;
end;

function IsAppRunningInDir(const AppDir: String): Boolean;
var
  Base: String;
begin
  Result := False;
  if AppDir = '' then
    Exit;
  Base := AddBackslash(AppDir);
  Result :=
    IsExeFileLocked(Base + 'legeclox_cl.exe') or
    IsExeFileLocked(Base + 'offline\LegecloOffline.exe') or
    IsExeFileLocked(Base + 'LegecloOffline.exe');
end;

procedure StopAppProcessesInDir(const AppDir: String);
var
  PsCmd: String;
  ResultCode, Retry: Integer;
begin
  if AppDir = '' then
    Exit;
  if not SetEnvironmentVariableW('LEGECLO_INSTALL_DIR', AddBackslash(AppDir)) then
    Exit;
  try
    PsCmd :=
      '-NoProfile -NonInteractive -WindowStyle Hidden -Command "' +
      '$dir = $env:LEGECLO_INSTALL_DIR; ' +
      'if ($dir) { ' +
      'Get-Process -Name legeclox_cl,LegecloOffline -ErrorAction SilentlyContinue | ' +
      'Where-Object { $_.Path -and $_.Path.StartsWith($dir, [System.StringComparison]::OrdinalIgnoreCase) } | ' +
      'Stop-Process -Force -ErrorAction SilentlyContinue }"';
    Exec('powershell.exe', PsCmd, '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  finally
    ClearEnvironmentVariableW('LEGECLO_INSTALL_DIR', 0);
  end;
  for Retry := 1 to 15 do
  begin
    if not IsAppRunningInDir(AppDir) then
      Break;
    Sleep(200);
  end;
end;

procedure InitializeWizard;
begin
  DirNoticeLabel := TNewStaticText.Create(WizardForm);
  DirNoticeLabel.Parent := WizardForm.SelectDirPage;
  DirNoticeLabel.Left := WizardForm.DirEdit.Left;
  DirNoticeLabel.Top := WizardForm.DirEdit.Top + WizardForm.DirEdit.Height + ScaleY(16);
  DirNoticeLabel.Width := WizardForm.DirBrowseButton.Left + WizardForm.DirBrowseButton.Width - WizardForm.DirEdit.Left;
  DirNoticeLabel.Height := ScaleY(56);
  DirNoticeLabel.AutoSize := False;
  DirNoticeLabel.WordWrap := True;
  DirNoticeLabel.Caption := CustomMessage('DirSpaceNotice');
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  AppDir: String;
  Choice: Integer;
begin
  Result := '';
  AppDir := ExpandConstant('{app}');
  if not IsAppRunningInDir(AppDir) then
    Exit;

  if WizardSilent then
  begin
    StopAppProcessesInDir(AppDir);
    if IsAppRunningInDir(AppDir) then
      Result := CustomMessage('AppRunningInstallMsg');
    Exit;
  end;

  while IsAppRunningInDir(AppDir) do
  begin
    Choice := MsgBox(CustomMessage('AppRunningInstallMsg'), mbError, MB_RETRYCANCEL);
    if Choice = IDCANCEL then
    begin
      Result := CustomMessage('AppRunningInstallMsg');
      Exit;
    end;
  end;
end;

function InitializeUninstall(): Boolean;
var
  AppDir: String;
begin
  Result := True;
  AppDir := ExpandConstant('{app}');
  if not IsAppRunningInDir(AppDir) then
    Exit;

  if UninstallSilent then
  begin
    StopAppProcessesInDir(AppDir);
    Exit;
  end;

  if MsgBox(CustomMessage('AppRunningUninstallMsg'), mbConfirmation, MB_YESNO) = IDYES then
    StopAppProcessesInDir(AppDir)
  else
    Result := False;
end;

procedure DeleteMatchingFiles(const DirPath, Pattern: String);
var
  FindRec: TFindRec;
  Base: String;
begin
  if not DirExists(DirPath) then
    Exit;
  Base := AddBackslash(DirPath);
  if FindFirst(Base + Pattern, FindRec) then
  begin
    try
      repeat
        if (FindRec.Attributes and FILE_ATTRIBUTE_DIRECTORY) = 0 then
          DeleteFile(Base + FindRec.Name);
      until not FindNext(FindRec);
    finally
      FindClose(FindRec);
    end;
  end;
end;

procedure CleanOfflineResiduals(const AppDir: String);
var
  Base, OfflineDir: String;
begin
  Base := AddBackslash(AppDir);
  OfflineDir := Base + 'offline';
  if DirExists(OfflineDir) then
  begin
    DeleteFile(OfflineDir + '\legeclo_offline.ini');
    DeleteMatchingFiles(OfflineDir, '*.log');
    RemoveDir(OfflineDir);
  end;
  DeleteFile(Base + 'legeclo_offline.ini');
  DeleteMatchingFiles(AppDir, '*.log');
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  AppDir, Base, LocalAppDir: String;
  SaveDataDir, AssetsDir, UnityUserDataDir, UnityResourceDir: String;
  HasPreservedData, RemoveAll: Boolean;
begin
  if CurUninstallStep = usPostUninstall then
  begin
    AppDir := ExpandConstant('{app}');
    Base := AddBackslash(AppDir);
    SaveDataDir := Base + 'save_data';
    AssetsDir := Base + 'assets';
    UnityUserDataDir := Base + 'legeclox_cl_Data\user_data';
    UnityResourceDir := Base + 'legeclox_cl_Data\resource';

    HasPreservedData :=
      DirExists(SaveDataDir) or
      DirExists(AssetsDir) or
      DirExists(UnityUserDataDir) or
      DirExists(UnityResourceDir);

    RemoveAll := False;
    if (not UninstallSilent) and HasPreservedData then
    begin
      if MsgBox(CustomMessage('UninstallKeepDataConfirm'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
        RemoveAll := True;
    end;

    if RemoveAll then
    begin
      DelTree(SaveDataDir, True, True, True);
      DelTree(AssetsDir, True, True, True);
      DelTree(UnityUserDataDir, True, True, True);
      DelTree(UnityResourceDir, True, True, True);
      DelTree(Base + 'offline', True, True, True);
      DelTree(Base + 'legeclox_cl_Data', True, True, True);
      DelTree(Base + 'legeclox_cl.exe.WebView2', True, True, True);
      LocalAppDir := ExpandConstant('{localappdata}');
      if LocalAppDir <> '' then
      begin
        DelTree(AddBackslash(LocalAppDir) + 'LegecloOffline\WebView2', True, True, True);
        RemoveDir(AddBackslash(LocalAppDir) + 'LegecloOffline');
      end;
      DelTree(AppDir, True, True, True);
    end
    else
    begin
      CleanOfflineResiduals(AppDir);
      if not HasPreservedData then
      begin
        RemoveDir(Base + 'legeclox_cl_Data');
        RemoveDir(AppDir);
      end;
    end;
  end;
end;
