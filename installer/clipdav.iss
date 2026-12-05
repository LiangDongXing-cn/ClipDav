#ifndef AppVersion
  #define AppVersion "1.0.4"
#endif

[Setup]
AppId={{8C9E5B3A-4E7A-4F6C-9D8E-2B5A7C1E3F09}
AppName=ClipDav
AppVersion={#AppVersion}
AppVerName=ClipDav {#AppVersion}
AppPublisher=ClipDav
AppPublisherURL=https://github.com/LiangDongXing-cn/ClipDav
DefaultDirName={localappdata}\Programs\ClipDav
DefaultGroupName=ClipDav
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
OutputDir=..\dist-installer
OutputBaseFilename=ClipDav-Setup-windows-amd64
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
AppMutex=Local\ClipDavSingleInstance

[Languages]
Name: "chinesesimplified"; MessagesFile: "compiler:Default.isl"

[Messages]
SetupWindowTitle=安装 - %1
UninstallAppFullTitle=卸载 %1
WizardNext=下一步(&N) >
WizardBack=< 上一步(&B)
WizardCancel=取消
WizardFinish=完成(&F)
ButtonInstall=安装(&I)
ButtonYes=是(&Y)
ButtonNo=否(&N)
ButtonOK=确定
WelcomeLabel1=欢迎使用 [name] 安装向导
WelcomeLabel2=即将在您的电脑上安装 [name/ver]（极简多端剪贴板同步）。%n%n安装完成后可自动注册后台托盘同步服务，左键点击托盘图标即可打开中文设置窗口。
SelectDirLabel3=安装程序将把 [name] 安装到以下文件夹。
SelectDirBrowseLabel=若要继续，请点击“下一步”。如需更改目录，请点击“浏览”。
ButtonBrowse=浏览(&R)...
SelectTasksLabel2=请选择在安装 [name] 时希望执行的附加任务：
ReadyLabel1=安装程序已准备好在您的电脑上安装 [name]。
ReadyLabel2a=点击“安装”继续，或点击“上一步”检查更改设置。
InstallingLabel=正在安装 [name]，请稍候...
FinishedHeadingLabel=[name] 安装完成
FinishedLabelNoIcons=安装程序已成功将 [name] 安装到您的电脑中。
FinishedLabel=安装程序已成功将 [name] 安装到您的电脑中。点击“完成”关闭向导。
ConfirmUninstall=确定要彻底卸载 %1 及其开机启动项吗？

[Tasks]
Name: "autostart"; Description: "开机自动启动 ClipDav 后台同步服务"; GroupDescription: "附加任务："
Name: "desktopicon"; Description: "创建桌面快捷方式（点击打开设置窗口）"; GroupDescription: "附加任务："

[Files]
Source: "..\dist\clipdav-windows-amd64.exe"; DestDir: "{app}"; DestName: "clipdav.exe"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\ClipDav"; Filename: "{app}\clipdav.exe"
Name: "{autodesktop}\ClipDav"; Filename: "{app}\clipdav.exe"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "ClipDav"; ValueData: """{app}\clipdav.exe"""; Flags: uninsdeletevalue; Tasks: autostart

[Run]
Filename: "{app}\clipdav.exe"; Description: "立即启动 ClipDav 后台托盘服务并打开设置"; Flags: nowait postinstall skipifsilent

[Code]
procedure CloseRunningClipDav();
var
  hSettings, hTray: HWND;
begin
  hSettings := FindWindowByClassName('ClipDavSettingsWindow');
  if hSettings <> 0 then
    PostMessage(hSettings, $0010, 0, 0);

  hTray := FindWindowByClassName('ClipDavTrayWindow');
  if hTray <> 0 then
    PostMessage(hTray, $0010, 0, 0);

  if (hSettings <> 0) or (hTray <> 0) then
    Sleep(450);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  CloseRunningClipDav();
  Result := '';
end;

function InitializeUninstall(): Boolean;
begin
  CloseRunningClipDav();
  Result := True;
end;
