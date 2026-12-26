#ifndef TargetArch
  #define TargetArch "amd64"
#endif
#if TargetArch == "arm64"
  #define SrcExePath "..\build\aicsiy-windows-arm64.exe"
  #define SrcRawDllPath "..\build\aicsiy-raw-arm64.dll"
  #define SrcThumbDllPath "..\build\aicsiy-thumb-arm64.dll"
  ; Inno Setup 7.1.1 SetupArchitecture only accepts "x86" or "x64".
  ; "x64" uses Inno Setup 7's 64-bit loader with native ARM64EC islzma-Arm64EC.dll on Windows 11 ARM64.
  #define SetupArch "x64"
  #define ArchAllowed "arm64"
  #define ArchInstall64 "arm64"
  #define MinWinVersion "10.0.22000"
#else
  #define SrcExePath "..\build\aicsiy.exe"
  #define SrcRawDllPath "..\build\aicsiy-raw.dll"
  #define SrcThumbDllPath "..\build\aicsiy-thumb.dll"
  #define SetupArch "x64"
  #define ArchAllowed "x64compatible"
  #define ArchInstall64 "x64compatible"
  #define MinWinVersion "10.0.17763"
#endif
#ifndef AppVersion
  #define AppVersion GetStringFileInfo(SrcExePath, "ProductVersion")
#endif
#define AppName "aicsiy"
#define AppExeName "aicsiy.exe"
#define AppURL "https://github.com/KHWLGH/aicsiy"
#define ProgID "aicsiy.ImageFile"

[Setup]
SetupArchitecture={#SetupArch}
ArchitecturesAllowed={#ArchAllowed}
ArchitecturesInstallIn64BitMode={#ArchInstall64}
MinVersion={#MinWinVersion}
AppId={{8F6B2D59-4C7A-4A9E-9D1C-5E7A8F2A1C01}
AppName={#AppName}
AppVersion={#AppVersion}
AppVerName={#AppName} {#AppVersion}
VersionInfoVersion={#GetVersionNumbersString(SrcExePath)}
VersionInfoProductTextVersion={#AppVersion}
AppPublisher={#AppName}
AppPublisherURL={#AppURL}
AppSupportURL={#AppURL}/issues
AppUpdatesURL={#AppURL}/releases
DefaultDirName={autopf}\{#AppName}
DefaultGroupName={#AppName}
UsePreviousAppDir=yes
UsePreviousPrivileges=yes
AllowNoIcons=yes
DisableProgramGroupPage=yes
DisableReadyPage=yes
ShowLanguageDialog=no
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
OutputDir=..\build
OutputBaseFilename=aicsiy-v{#AppVersion}-windows-{#TargetArch}-setup
SetupIconFile=..\resources\icon.ico
UninstallDisplayIcon={app}\{#AppExeName}
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern dynamic windows11
WizardImageFile=wizard-banner-light.png
WizardImageFileDynamicDark=wizard-banner-dark.png
WizardImageBackColor=#f1f4f8
WizardImageBackColorDynamicDark=#16181e
WizardSmallImageFile=wizard-small-light.png
WizardSmallImageFileDynamicDark=wizard-small-dark.png
WizardSmallImageBackColor=none
WizardSmallImageBackColorDynamicDark=none
CloseApplications=force
CloseApplicationsFilter=*.exe
ChangesAssociations=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "chinesesimplified"; MessagesFile: "compiler:Languages\ChineseSimplified.isl"

[CustomMessages]
english.WinIntegrationGroup=Windows Integration:
english.RegisterAssocTask=Show aicsiy in Open With and Default Apps
english.ShellThumbTask=Enable Explorer thumbnails for PSD, EXR, DDS, TGA, QOI, KRA, SVG (and JXL, WebP, HEIC, AVIF if system codecs are missing)
chinesesimplified.WinIntegrationGroup=Windows 系统集成：
chinesesimplified.RegisterAssocTask=在「打开方式」和「默认应用」中显示 aicsiy
chinesesimplified.ShellThumbTask=为 PSD、EXR、DDS、TGA、QOI、KRA、SVG（及缺失系统解码器时的 JXL、WebP、HEIC、AVIF）启用资源管理器缩略图

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "registerassoc"; Description: "{cm:RegisterAssocTask}"; GroupDescription: "{cm:WinIntegrationGroup}"
Name: "shellthumb"; Description: "{cm:ShellThumbTask}"; GroupDescription: "{cm:WinIntegrationGroup}"

[Files]
Source: "{#SrcExePath}"; DestDir: "{app}"; DestName: "{#AppExeName}"; Flags: ignoreversion
Source: "{#SrcRawDllPath}"; DestDir: "{app}"; DestName: "aicsiy-raw.dll"; Flags: ignoreversion restartreplace uninsrestartdelete skipifsourcedoesntexist
Source: "{#SrcThumbDllPath}"; DestDir: "{app}"; DestName: "aicsiy-thumb.dll"; Flags: ignoreversion restartreplace uninsrestartdelete skipifsourcedoesntexist
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\build\THIRD-PARTY-NOTICES.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#AppName}"; Filename: "{app}\{#AppExeName}"
Name: "{group}\{cm:UninstallProgram,{#AppName}}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\{#AppName}"; Filename: "{app}\{#AppExeName}"; Tasks: desktopicon

[Registry]
Root: HKA; Subkey: "Software\Classes\aicsiy.Image"; Flags: deletekey dontcreatekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}"; ValueType: string; ValueName: ""; ValueData: "aicsiy Image"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}"; ValueType: string; ValueName: "FriendlyTypeName"; ValueData: "aicsiy Image"; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}"; ValueType: string; ValueName: "PerceivedType"; ValueData: "image"; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\DefaultIcon"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"",0"; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\shell\open"; ValueType: string; ValueName: "FriendlyAppName"; ValueData: "aicsiy"; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\shell\open\command"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"" ""%1"""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\shell\print\command"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"" --print ""%1"""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\shell\printto\command"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"" --print-to ""%1"" ""%2"""; Tasks: registerassoc

Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}"; ValueType: string; ValueName: "FriendlyAppName"; ValueData: "aicsiy — All I Can See Is You"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\DefaultIcon"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"",0"; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\shell\open\command"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"" ""%1"""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\shell\print\command"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"" --print ""%1"""; Tasks: registerassoc

Root: HKA; Subkey: "Software\RegisteredApplications"; ValueType: string; ValueName: "aicsiy"; ValueData: "Software\aicsiy\Capabilities"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy"; Flags: uninsdeletekeyifempty; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities"; ValueType: string; ValueName: "ApplicationName"; ValueData: "aicsiy"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities"; ValueType: string; ValueName: "ApplicationDescription"; ValueData: "GPU image viewer and photo editor"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities"; ValueType: string; ValueName: "ApplicationIcon"; ValueData: """{app}\{#AppExeName}"",0"; Tasks: registerassoc

#define Extensions "png apng jpg jpeg jpe jfif webp gif bmp dib tif tiff ico cur svg avif heic heif jxl exr psd dds tga qoi kra jxr wdp hdp dng cr2 cr3 nef arw raf orf rw2 pef"
#define Remaining
#sub RegisterExtension
  #define Extension Copy(Remaining, 1, Pos(" ", Remaining) - 1)
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".{#Extension}"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".{#Extension}"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.{#Extension}\OpenWithProgids"; ValueType: string; ValueName: "{#ProgID}"; ValueData: ""; Flags: uninsdeletevalue uninsdeletekeyifempty; Tasks: registerassoc
#endsub
#for {Remaining = Extensions + " "; Len(Remaining) > 0; Remaining = Copy(Remaining, Pos(" ", Remaining) + 1, Len(Remaining))} RegisterExtension

Root: HKA; Subkey: "Software\Classes\.cbz\OpenWithProgids"; ValueType: string; ValueName: "{#ProgID}"; ValueData: ""; Flags: uninsdeletevalue uninsdeletekeyifempty; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.cbr\OpenWithProgids"; ValueType: string; ValueName: "{#ProgID}"; ValueData: ""; Flags: uninsdeletevalue uninsdeletekeyifempty; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.cb7\OpenWithProgids"; ValueType: string; ValueName: "{#ProgID}"; ValueData: ""; Flags: uninsdeletevalue uninsdeletekeyifempty; Tasks: registerassoc

Root: HKA; Subkey: "Software\Classes\.apng"; ValueType: string; ValueName: "PerceivedType"; ValueData: "image"; Tasks: registerassoc; Check: ShouldSetPerceivedTypeImage('.apng')
Root: HKA; Subkey: "Software\Classes\.apng\ShellEx\{{E357FCCD-A995-4576-B01F-234630154E96}"; ValueType: string; ValueName: ""; ValueData: "{{C7657C4A-9F68-40fa-A4DF-96BC08EB3551}"; Flags: uninsdeletevalue uninsdeletekeyifempty; Tasks: registerassoc; Check: ShouldRegisterPhotoThumb('.apng')
Root: HKA; Subkey: "Software\Classes\.dib"; ValueType: string; ValueName: "PerceivedType"; ValueData: "image"; Tasks: registerassoc; Check: ShouldSetPerceivedTypeImage('.dib')
Root: HKA; Subkey: "Software\Classes\.dib\ShellEx\{{E357FCCD-A995-4576-B01F-234630154E96}"; ValueType: string; ValueName: ""; ValueData: "{{C7657C4A-9F68-40fa-A4DF-96BC08EB3551}"; Flags: uninsdeletevalue uninsdeletekeyifempty; Tasks: registerassoc; Check: ShouldRegisterPhotoThumb('.dib')

Root: HKA; Subkey: "Software\Classes\CLSID\{{7C4A9D21-6E3B-4A8F-9B12-A1C517000001}"; ValueType: string; ValueName: ""; ValueData: "aicsiy Explorer Thumbnail Provider"; Flags: uninsdeletekey; Tasks: shellthumb; Check: HasShellThumbDLL
Root: HKA; Subkey: "Software\Classes\CLSID\{{7C4A9D21-6E3B-4A8F-9B12-A1C517000001}\InprocServer32"; ValueType: string; ValueName: ""; ValueData: "{app}\aicsiy-thumb.dll"; Tasks: shellthumb; Check: HasShellThumbDLL
Root: HKA; Subkey: "Software\Classes\CLSID\{{7C4A9D21-6E3B-4A8F-9B12-A1C517000001}\InprocServer32"; ValueType: string; ValueName: "ThreadingModel"; ValueData: "Apartment"; Tasks: shellthumb; Check: HasShellThumbDLL

#define ThumbExtensions "psd exr dds tga qoi kra svg jxl webp heic avif"
#define ThumbRemaining
#sub RegisterShellThumbExt
  #define ThumbExt Copy(ThumbRemaining, 1, Pos(" ", ThumbRemaining) - 1)
Root: HKA; Subkey: "Software\Classes\.{#ThumbExt}"; ValueType: string; ValueName: "PerceivedType"; ValueData: "image"; Tasks: shellthumb; Check: ShouldRegisterShellThumb('.{#ThumbExt}') and ShouldSetPerceivedTypeImage('.{#ThumbExt}')
Root: HKA; Subkey: "Software\Classes\.{#ThumbExt}\ShellEx\{{E357FCCD-A995-4576-B01F-234630154E96}"; ValueType: string; ValueName: ""; ValueData: "{{7C4A9D21-6E3B-4A8F-9B12-A1C517000001}"; Flags: uninsdeletevalue uninsdeletekeyifempty; Tasks: shellthumb; Check: ShouldRegisterShellThumb('.{#ThumbExt}')
#endsub
#for {ThumbRemaining = ThumbExtensions + " "; Len(ThumbRemaining) > 0; ThumbRemaining = Copy(ThumbRemaining, Pos(" ", ThumbRemaining) + 1, Len(ThumbRemaining))} RegisterShellThumbExt

[Code]
const
  ShellThumbCLSID = '{7C4A9D21-6E3B-4A8F-9B12-A1C517000001}';
  PhotoThumbCLSID = '{C7657C4A-9F68-40fa-A4DF-96BC08EB3551}';
  ThumbHandlerIID = '{E357FCCD-A995-4576-B01F-234630154E96}';
  WICDecodersKey  = 'CLSID\{7ED96837-96F0-4812-B211-F13C24117ED3}\Instance';

function HasShellThumbDLL: Boolean;
begin
  Result := FileExists(ExpandConstant('{app}\aicsiy-thumb.dll'));
end;

function IsCOMCLSIDLive(CLSID: String): Boolean;
var
  DllPath: String;
begin
  Result := False;
  CLSID := Trim(CLSID);
  if CLSID = '' then
    Exit;
  if RegQueryStringValue(HKCR, 'CLSID\' + CLSID + '\InprocServer32', '', DllPath) then
  begin
    DllPath := Trim(DllPath);
    if (Length(DllPath) >= 2) and (DllPath[1] = '"') and (DllPath[Length(DllPath)] = '"') then
      DllPath := Copy(DllPath, 2, Length(DllPath) - 2);
    StringChangeEx(DllPath, '%SystemRoot%', ExpandConstant('{win}'), True);
    StringChangeEx(DllPath, '%WINDIR%', ExpandConstant('{win}'), True);
    StringChangeEx(DllPath, '%SystemDrive%', ExpandConstant('{sd}'), True);
    StringChangeEx(DllPath, '%ProgramW6432%', ExpandConstant('{commonpf64}'), True);
    StringChangeEx(DllPath, '%ProgramFiles%', ExpandConstant('{commonpf}'), True);
    StringChangeEx(DllPath, '%CommonProgramFiles%', ExpandConstant('{commoncf}'), True);
    StringChangeEx(DllPath, '%LOCALAPPDATA%', ExpandConstant('{localappdata}'), True);
    StringChangeEx(DllPath, '%APPDATA%', ExpandConstant('{userappdata}'), True);
    if DllPath <> '' then
    begin
      if FileExists(DllPath) then
      begin
        Result := True;
        Exit;
      end;
      if (Pos('\', DllPath) = 0) and (Pos('/', DllPath) = 0) and FileExists(ExpandConstant('{sys}\') + DllPath) then
      begin
        Result := True;
        Exit;
      end;
    end;
  end;
  if RegKeyExists(HKLM, 'SOFTWARE\Classes\PackagedCom\ClassIndex\' + CLSID) or
     RegKeyExists(HKCU, 'SOFTWARE\Classes\PackagedCom\ClassIndex\' + CLSID) then
    Result := True;
end;

function ShouldSetPerceivedTypeImage(Ext: String): Boolean;
var
  Existing: String;
begin
  Result := True;
  if RegQueryStringValue(HKCU, 'Software\Classes\' + Ext, 'PerceivedType', Existing) and (Trim(Existing) <> '') then
    Result := False
  else if RegQueryStringValue(HKLM, 'Software\Classes\' + Ext, 'PerceivedType', Existing) and (Trim(Existing) <> '') then
    Result := False;
end;

function ShouldRegisterPhotoThumb(Ext: String): Boolean;
var
  Existing: String;
begin
  Result := True;
  if RegQueryStringValue(HKCR, Ext + '\ShellEx\' + ThumbHandlerIID, '', Existing) then
  begin
    Existing := Trim(Existing);
    if (Existing <> '') and (CompareText(Existing, PhotoThumbCLSID) <> 0) and IsCOMCLSIDLive(Existing) then
      Result := False;
  end;
end;

function ShellThumbScopeArg(Param: String): String;
begin
  if IsAdminInstallMode then
    Result := '--scope=machine'
  else
    Result := '--scope=user';
end;

function IsShellThumbOptionalExt(Ext: String): Boolean;
begin
  Result := (CompareText(Ext, '.jxl') = 0) or
            (CompareText(Ext, '.webp') = 0) or
            (CompareText(Ext, '.heic') = 0) or
            (CompareText(Ext, '.avif') = 0);
end;

function ShouldRegisterShellThumb(Ext: String): Boolean;
var
  Existing: String;
  IsOptional: Boolean;
begin
  if not HasShellThumbDLL then
  begin
    Result := False;
    Exit;
  end;
  IsOptional := IsShellThumbOptionalExt(Ext);
  if RegQueryStringValue(HKCR, Ext + '\ShellEx\' + ThumbHandlerIID, '', Existing) then
  begin
    Existing := Trim(Existing);
    if (Existing <> '') and (CompareText(Existing, ShellThumbCLSID) <> 0) then
    begin
      if (not IsOptional) or (CompareText(Existing, PhotoThumbCLSID) <> 0) then
      begin
        if IsCOMCLSIDLive(Existing) then
        begin
          Result := False;
          Exit;
        end;
      end;
    end;
  end;
  if IsOptional then
  begin
    // Always defer optional extensions (.jxl/.webp/.heic/.avif) to `--register-shell-thumb`,
    // which probes CoCreateInstance on installed/Store WIC decoders in a single pass.
    Result := False;
    Exit;
  end;
  Result := True;
end;

[Run]
Filename: "{app}\{#AppExeName}"; Parameters: "--register-shell-thumb {code:ShellThumbScopeArg}"; Flags: runhidden waituntilterminated; Tasks: shellthumb; Check: HasShellThumbDLL
Filename: "{app}\{#AppExeName}"; Description: "{cm:LaunchProgram,{#AppName}}"; Flags: nowait postinstall skipifsilent

[UninstallRun]
Filename: "{app}\{#AppExeName}"; Parameters: "--unregister-shell-thumb {code:ShellThumbScopeArg}"; Flags: runhidden waituntilterminated; RunOnceId: "UnregShellThumb"
