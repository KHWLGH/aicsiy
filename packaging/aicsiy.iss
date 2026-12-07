; aicsiy Windows Installer Script (Inno Setup 6)
; Zero-UAC per-user install by default; supports All-Users elevation (HKA) and silent Winget install (/VERYSILENT /NORESTART).

#ifndef AppVersion
  #define AppVersion "1.0.0"
#endif

#define AppName "aicsiy"
#define AppPublisher "aicsiy"
#define AppExeName "aicsiy.exe"
#define AppURL "https://github.com/KHWLGH/aicsiy"
#define ProgID "aicsiy.ImageFile"

#define CompilerZhIsl AddBackslash(CompilerPath) + "Languages\ChineseSimplified.isl"
#define LocalZhIsl AddBackslash(SourcePath) + "ChineseSimplified.isl"

[Setup]
AppId={{8F6B2D59-4C7A-4A9E-9D1C-5E7A8F2A1C01}
AppName={#AppName}
AppVersion={#AppVersion}
AppVerName={#AppName} {#AppVersion}
AppPublisher={#AppPublisher}
AppPublisherURL={#AppURL}
AppSupportURL={#AppURL}
DefaultDirName={autopf}\{#AppName}
DefaultGroupName={#AppName}
AllowNoIcons=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
OutputDir=..\build
OutputBaseFilename=aicsiy-v{#AppVersion}-windows-amd64-setup
SetupIconFile=..\resources\icon.ico
UninstallDisplayIcon={app}\{#AppExeName}
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
ChangesAssociations=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
#if FileExists(CompilerZhIsl)
  #define HasChineseSimplified
Name: "chinesesimplified"; MessagesFile: "compiler:Languages\ChineseSimplified.isl"
#elif FileExists(LocalZhIsl)
  #define HasChineseSimplified
Name: "chinesesimplified"; MessagesFile: "ChineseSimplified.isl"
#endif

[CustomMessages]
english.WinIntegrationGroup=Windows Integration:
english.RegisterAssocTask=Register aicsiy in Windows Default Apps & supported image formats
#ifdef HasChineseSimplified
chinesesimplified.WinIntegrationGroup=Windows 系统集成：
chinesesimplified.RegisterAssocTask=将 aicsiy 注册到 Windows 默认应用与支持的图片格式
#endif

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "registerassoc"; Description: "{cm:RegisterAssocTask}"; GroupDescription: "{cm:WinIntegrationGroup}"

[Files]
Source: "..\build\{#AppExeName}"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#AppName}"; Filename: "{app}\{#AppExeName}"
Name: "{group}\Uninstall {#AppName}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\{#AppName}"; Filename: "{app}\{#AppExeName}"; Tasks: desktopicon

[Registry]
; Clean up historical pre-unified ProgID if present
Root: HKA; Subkey: "Software\Classes\aicsiy.Image"; Flags: deletekey dontcreatekey; Tasks: registerassoc

; Unified ProgID (matches internal/platform/winassoc_windows.go; HKA maps to HKCU for per-user or HKLM for All-Users)
Root: HKA; Subkey: "Software\Classes\{#ProgID}"; ValueType: string; ValueName: ""; ValueData: "aicsiy Image"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}"; ValueType: string; ValueName: "FriendlyTypeName"; ValueData: "aicsiy Image"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\DefaultIcon"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"",0"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\shell\open"; ValueType: string; ValueName: "FriendlyAppName"; ValueData: "aicsiy"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\shell\open\command"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"" ""%1"""; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\shell\print\command"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"" --print ""%1"""; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\{#ProgID}\shell\printto\command"; ValueType: string; ValueName: ""; ValueData: "rundll32.exe shimgvw.dll,ImageView_PrintTo ""%1"" ""%2"""; Flags: uninsdeletekey; Tasks: registerassoc

; Applications registration (Open With menu + SupportedTypes)
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}"; ValueType: string; ValueName: "FriendlyAppName"; ValueData: "aicsiy — All I Can See Is You"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\DefaultIcon"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"",0"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\shell\open\command"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"" ""%1"""; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\shell\print\command"; ValueType: string; ValueName: ""; ValueData: """{app}\{#AppExeName}"" --print ""%1"""; Flags: uninsdeletekey; Tasks: registerassoc

Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".png"; ValueData: ""; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".apng"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".jpg"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".jpeg"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".jpe"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".jfif"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".webp"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".gif"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".bmp"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".dib"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".tif"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".tiff"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".ico"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".cur"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".svg"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".avif"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".heic"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".heif"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".jxl"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".exr"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".psd"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".dds"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".tga"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".qoi"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".kra"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".jxr"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".wdp"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".hdp"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".dng"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".cr2"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".cr3"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".nef"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".arw"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".raf"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".orf"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".rw2"; ValueData: ""; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\Applications\{#AppExeName}\SupportedTypes"; ValueType: string; ValueName: ".pef"; ValueData: ""; Tasks: registerassoc

; Windows 10/11 RegisteredApplications + Capabilities (makes aicsiy appear in Settings -> Default Apps)
Root: HKA; Subkey: "Software\RegisteredApplications"; ValueType: string; ValueName: "aicsiy"; ValueData: "Software\aicsiy\Capabilities"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities"; ValueType: string; ValueName: "ApplicationName"; ValueData: "aicsiy"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities"; ValueType: string; ValueName: "ApplicationDescription"; ValueData: "Pure-Go Native GPU Darkroom Image Viewer & 120Hz Quick-Edit Studio"; Flags: uninsdeletekey; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities"; ValueType: string; ValueName: "ApplicationIcon"; ValueData: """{app}\{#AppExeName}"",0"; Flags: uninsdeletekey; Tasks: registerassoc

; FileAssociations under Capabilities (37 extensions, 1-to-1 with internal/app/playlist.go & winassoc_windows.go)
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".png"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".apng"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".jpg"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".jpeg"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".jpe"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".jfif"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".webp"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".gif"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".bmp"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".dib"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".tif"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".tiff"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".ico"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".cur"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".svg"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".avif"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".heic"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".heif"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".jxl"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".exr"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".psd"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".dds"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".tga"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".qoi"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".kra"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".jxr"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".wdp"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".hdp"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".dng"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".cr2"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".cr3"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".nef"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".arw"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".raf"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".orf"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".rw2"; ValueData: "{#ProgID}"; Tasks: registerassoc
Root: HKA; Subkey: "Software\aicsiy\Capabilities\FileAssociations"; ValueType: string; ValueName: ".pef"; ValueData: "{#ProgID}"; Tasks: registerassoc

; Per-extension OpenWithProgids (Windows Explorer "Open With" integration)
Root: HKA; Subkey: "Software\Classes\.png\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.apng\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.jpg\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.jpeg\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.jpe\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.jfif\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.webp\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.gif\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.bmp\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.dib\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.tif\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.tiff\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.ico\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.cur\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.svg\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.avif\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.heic\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.heif\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.jxl\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.exr\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.psd\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.dds\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.tga\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.qoi\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.kra\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.jxr\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.wdp\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.hdp\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.dng\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.cr2\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.cr3\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.nef\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.arw\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.raf\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.orf\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.rw2\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc
Root: HKA; Subkey: "Software\Classes\.pef\OpenWithProgids"; ValueType: none; ValueName: "{#ProgID}"; Flags: uninsdeletevalue; Tasks: registerassoc

[Run]
Filename: "{app}\{#AppExeName}"; Description: "{cm:LaunchProgram,{#StringChange(AppName, '&', '&&')}}"; Flags: nowait postinstall skipifsilent
