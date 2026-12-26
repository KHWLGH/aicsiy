param(
    [string]$IsccPath = $env:ISCC_PATH,
    [switch]$StaticOnly
)

$ErrorActionPreference = 'Stop'

function Assert-PEMachine([string]$Path, [uint16]$WantMachine, [string]$Label) {
    $bytes = [System.IO.File]::ReadAllBytes($Path)
    if ($bytes.Length -lt 0x40 -or $bytes[0] -ne 0x4D -or $bytes[1] -ne 0x5A) {
        throw "$Label is not a valid PE binary: $Path"
    }
    $peOff = [System.BitConverter]::ToInt32($bytes, 0x3C)
    if ($peOff -lt 0x40 -or ($peOff + 6) -gt $bytes.Length) {
        throw "$Label has invalid PE header offset $peOff"
    }
    if ($bytes[$peOff] -ne 0x50 -or $bytes[$peOff + 1] -ne 0x45 -or $bytes[$peOff + 2] -ne 0 -or $bytes[$peOff + 3] -ne 0) {
        throw "$Label is missing PE signature: $Path"
    }
    $machine = [System.BitConverter]::ToUInt16($bytes, $peOff + 4)
    if ($machine -ne $WantMachine) {
        throw ("{0} PE machine mismatch: got 0x{1:X4}, want 0x{2:X4}" -f $Label, $machine, $WantMachine)
    }
}

function Assert-COFFMachine([string]$Path, [uint16]$WantMachine, [string]$Label) {
    $bytes = [System.IO.File]::ReadAllBytes($Path)
    if ($bytes.Length -lt 20) {
        throw "$Label is too small to be a COFF object: $Path"
    }
    $machine = [System.BitConverter]::ToUInt16($bytes, 0)
    if ($machine -ne $WantMachine) {
        throw ("{0} COFF machine mismatch: got 0x{1:X4}, want 0x{2:X4}" -f $Label, $machine, $WantMachine)
    }
}

function Assert-PortableZipContents([string]$ZipPath, [uint16]$WantMachine, [bool]$ExpectRaw, [bool]$ExpectThumb, [string]$Label) {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $z = [System.IO.Compression.ZipFile]::OpenRead($ZipPath)
    try {
        $entryNames = @($z.Entries | ForEach-Object { $_.FullName })
        foreach ($req in @('aicsiy.exe', 'portable.txt', 'LICENSE', 'THIRD-PARTY-NOTICES.txt')) {
            if ($entryNames -notcontains $req) {
                throw "$Label is missing $req"
            }
        }
        if ($ExpectRaw -and ($entryNames -notcontains 'aicsiy-raw.dll')) {
            throw "$Label is missing aicsiy-raw.dll"
        }
        if ($ExpectThumb -and ($entryNames -notcontains 'aicsiy-thumb.dll')) {
            throw "$Label is missing aicsiy-thumb.dll"
        }
        foreach ($peName in @('aicsiy.exe', 'aicsiy-raw.dll', 'aicsiy-thumb.dll')) {
            $entry = $z.Entries | Where-Object { $_.FullName -eq $peName } | Select-Object -First 1
            if (-not $entry) { continue }
            $ms = New-Object System.IO.MemoryStream
            $s = $entry.Open()
            try {
                $s.CopyTo($ms)
            } finally {
                $s.Dispose()
            }
            $tmpBytes = $ms.ToArray()
            $ms.Dispose()
            if ($tmpBytes.Length -lt 0x40 -or $tmpBytes[0] -ne 0x4D -or $tmpBytes[1] -ne 0x5A) {
                throw "$Label entry $peName is not a valid PE binary"
            }
            $peOff = [System.BitConverter]::ToInt32($tmpBytes, 0x3C)
            $machine = [System.BitConverter]::ToUInt16($tmpBytes, $peOff + 4)
            if ($machine -ne $WantMachine) {
                throw ("{0} entry {1} PE machine mismatch: got 0x{2:X4}, want 0x{3:X4}" -f $Label, $peName, $machine, $WantMachine)
            }
        }
    } finally {
        $z.Dispose()
    }
}

$repoRoot = Split-Path -Parent $PSScriptRoot
$build = Join-Path $repoRoot 'build'

# 1. Read canonical version from internal/app/state.go.
$stateSrc = Get-Content -LiteralPath (Join-Path $repoRoot 'internal\app\state.go') -Raw
$verMatch = [regex]::Match($stateSrc, 'Version\s*=\s*"([^"]+)"')
if (-not $verMatch.Success) { throw 'Missing application version in internal/app/state.go' }
$appVersion = $verMatch.Groups[1].Value

# 2. Static validation of packaging/aicsiy.iss (Inno Setup 7.1.1 ARM64 & x64 directives).
$issText = Get-Content -LiteralPath (Join-Path $repoRoot 'packaging\aicsiy.iss') -Raw
foreach ($forbidden in @('HasWICDecoderForExt', 'SetupArchitecture=arm64', 'SetupArch "arm64"', 'DisableProcessIsolation')) {
    if ($issText -match [regex]::Escape($forbidden)) {
        throw "packaging/aicsiy.iss contains forbidden pattern: $forbidden"
    }
}
foreach ($required in @(
    'ShellThumbScopeArg',
    'SetupArchitecture={#SetupArch}',
    'ArchitecturesAllowed={#ArchAllowed}',
    'ArchitecturesInstallIn64BitMode={#ArchInstall64}',
    'MinVersion={#MinWinVersion}',
    '#define SetupArch "x64"',
    '#define ArchAllowed "arm64"',
    '#define ArchInstall64 "arm64"',
    '#define MinWinVersion "10.0.22000"',
    '#define ArchAllowed "x64compatible"',
    '#define ArchInstall64 "x64compatible"',
    '#define MinWinVersion "10.0.17763"',
    'UsePreviousAppDir=yes',
    'UsePreviousPrivileges=yes',
    'CloseApplications=force',
    'restartreplace',
    'uninsrestartdelete',
    '#define ThumbExtensions "psd exr dds tga qoi kra svg jxl webp heic avif"'
)) {
    if ($issText -notmatch [regex]::Escape($required)) {
        throw "packaging/aicsiy.iss is missing required directive/token: $required"
    }
}
$appIdMatch = [regex]::Match($issText, 'AppId=\{\{(\{?[0-9A-Fa-f\-]+\}?)\}')
if (-not $appIdMatch.Success) { throw 'packaging/aicsiy.iss missing AppId GUID' }
$issAppId = '{' + $appIdMatch.Groups[1].Value.Trim('{}') + '}'

# 3. Static validation of packaging/winget/*.yaml (version, ProductCode, x64 + arm64 schema, 37 extensions).
$wingetDir = Join-Path $repoRoot 'packaging\winget'
foreach ($wf in (Get-ChildItem -LiteralPath $wingetDir -Filter '*.yaml')) {
    $wt = Get-Content -LiteralPath $wf.FullName -Raw
    if ($wt -notmatch "(?m)^PackageVersion:\s*$([regex]::Escape($appVersion))\r?$") {
        throw "$($wf.Name) PackageVersion does not match internal/app/state.go ($appVersion)"
    }
}
$srcManifest = Get-Content -LiteralPath (Join-Path $wingetDir 'aicsiy.aicsiy.installer.yaml') -Raw
if ($srcManifest -notmatch '(?m)^InstallerType:\s*inno\r?$') {
    throw 'packaging/winget/aicsiy.aicsiy.installer.yaml missing InstallerType: inno'
}
$wantProductCode = "${issAppId}_is1"
if ($srcManifest -notmatch [regex]::Escape("ProductCode: '$wantProductCode'")) {
    throw "Winget ProductCode does not match aicsiy.iss AppId ($wantProductCode)"
}
foreach ($arch in @('x64', 'arm64')) {
    foreach ($scope in @('user', 'machine')) {
        $pat = "(?s)- Architecture: $arch\s+Scope: $scope\b"
        if ($srcManifest -notmatch $pat) {
            throw "packaging/winget/aicsiy.aicsiy.installer.yaml missing Architecture=$arch Scope=$scope entry"
        }
    }
}
if (([regex]::Matches($srcManifest, '(?s)- Architecture: arm64.*?MinimumOSVersion:\s*10\.0\.22000\.0')).Count -ne 2) {
    throw 'Both arm64 Winget entries must declare MinimumOSVersion: 10.0.22000.0'
}
$expectedExtensions = [regex]::Matches($srcManifest, '(?m)^  - (\w+)\r?$') | ForEach-Object { '.' + $_.Groups[1].Value }
if (!$expectedExtensions) { throw 'Winget file extensions are missing' }
$issExtMatch = [regex]::Match($issText, '#define Extensions "([^"]+)"')
if (-not $issExtMatch.Success) { throw 'packaging/aicsiy.iss missing #define Extensions' }
$issExtensions = $issExtMatch.Groups[1].Value.Split(' ', [System.StringSplitOptions]::RemoveEmptyEntries) | ForEach-Object { '.' + $_ }
if (Compare-Object $expectedExtensions $issExtensions) {
    throw 'packaging/aicsiy.iss Extensions differ from Winget FileExtensions'
}

# 4. Verify Windows resource COFF objects (.syso) for both amd64 and arm64.
Assert-COFFMachine (Join-Path $repoRoot 'cmd\aicsiy\rsrc_windows_amd64.syso') 0x8664 'cmd/aicsiy/rsrc_windows_amd64.syso'
Assert-COFFMachine (Join-Path $repoRoot 'cmd\aicsiy\rsrc_windows_arm64.syso') 0xAA64 'cmd/aicsiy/rsrc_windows_arm64.syso'

# 5. Validate any built PE artifacts & portable ZIPs present in build/.
$binary = Join-Path $build 'aicsiy.exe'
$arm64Binary = Join-Path $build 'aicsiy-windows-arm64.exe'
$rawDll = Join-Path $build 'aicsiy-raw.dll'
$thumbDll = Join-Path $build 'aicsiy-thumb.dll'
$arm64RawDll = Join-Path $build 'aicsiy-raw-arm64.dll'
$arm64ThumbDll = Join-Path $build 'aicsiy-thumb-arm64.dll'
$hasRawDll = Test-Path -LiteralPath $rawDll -PathType Leaf
$hasThumbDll = Test-Path -LiteralPath $thumbDll -PathType Leaf
$hasArm64RawDll = Test-Path -LiteralPath $arm64RawDll -PathType Leaf
$hasArm64ThumbDll = Test-Path -LiteralPath $arm64ThumbDll -PathType Leaf

if (Test-Path -LiteralPath $binary -PathType Leaf) {
    if ((Get-Item -LiteralPath $binary).Length -gt 30MB) { throw 'build/aicsiy.exe exceeds 30 MiB' }
    Assert-PEMachine $binary 0x8664 'build/aicsiy.exe'
}
if ($hasRawDll) { Assert-PEMachine $rawDll 0x8664 'build/aicsiy-raw.dll' }
if ($hasThumbDll) { Assert-PEMachine $thumbDll 0x8664 'build/aicsiy-thumb.dll' }
if (Test-Path -LiteralPath $arm64Binary -PathType Leaf) {
    if ((Get-Item -LiteralPath $arm64Binary).Length -gt 30MB) { throw 'build/aicsiy-windows-arm64.exe exceeds 30 MiB' }
    Assert-PEMachine $arm64Binary 0xAA64 'build/aicsiy-windows-arm64.exe'
}
if ($hasArm64RawDll) { Assert-PEMachine $arm64RawDll 0xAA64 'build/aicsiy-raw-arm64.dll' }
if ($hasArm64ThumbDll) { Assert-PEMachine $arm64ThumbDll 0xAA64 'build/aicsiy-thumb-arm64.dll' }

$portableZip = Join-Path $build "aicsiy-v$appVersion-windows-amd64-portable.zip"
$arm64PortableZip = Join-Path $build "aicsiy-v$appVersion-windows-arm64-portable.zip"
if (Test-Path -LiteralPath $portableZip -PathType Leaf) {
    if ((Get-Item -LiteralPath $portableZip).Length -gt 30MB) { throw "$portableZip exceeds 30 MiB" }
    Assert-PortableZipContents $portableZip 0x8664 $hasRawDll $hasThumbDll 'amd64 portable ZIP'
}
if (Test-Path -LiteralPath $arm64PortableZip -PathType Leaf) {
    if ((Get-Item -LiteralPath $arm64PortableZip).Length -gt 30MB) { throw "$arm64PortableZip exceeds 30 MiB" }
    Assert-PortableZipContents $arm64PortableZip 0xAA64 $hasArm64RawDll $hasArm64ThumbDll 'arm64 portable ZIP'
}

$setup = Join-Path $build "aicsiy-v$appVersion-windows-amd64-setup.exe"
$arm64Setup = Join-Path $build "aicsiy-v$appVersion-windows-arm64-setup.exe"
if (Test-Path -LiteralPath $setup -PathType Leaf) {
    if ((Get-Item -LiteralPath $setup).Length -gt 30MB) { throw "$setup exceeds 30 MiB" }
    Assert-PEMachine $setup 0x8664 'amd64 setup installer'
}
if (Test-Path -LiteralPath $arm64Setup -PathType Leaf) {
    if ((Get-Item -LiteralPath $arm64Setup).Length -gt 30MB) { throw "$arm64Setup exceeds 30 MiB" }
    Assert-PEMachine $arm64Setup 0x8664 'arm64 setup installer (Inno 7 x64 loader)'
}

$builtManifestPath = Join-Path $build 'winget\aicsiy.aicsiy.installer.yaml'
if (Test-Path -LiteralPath $builtManifestPath -PathType Leaf) {
    $manifest = Get-Content -LiteralPath $builtManifestPath -Raw
    if ($manifest -match '<REPLACE_WITH_') {
        throw 'Generated build/winget/aicsiy.aicsiy.installer.yaml still contains unresolved placeholders'
    }
    if (Test-Path -LiteralPath $setup -PathType Leaf) {
        $hash = (Get-FileHash -LiteralPath $setup).Hash
        if (($manifest -split "`n" | Where-Object { $_.Trim() -eq "InstallerSha256: $hash" }).Count -ne 2) {
            throw 'Winget x64 installer hashes do not match the installer'
        }
    }
    if (Test-Path -LiteralPath $arm64Setup -PathType Leaf) {
        $armHash = (Get-FileHash -LiteralPath $arm64Setup).Hash
        if (($manifest -split "`n" | Where-Object { $_.Trim() -eq "InstallerSha256: $armHash" }).Count -ne 2) {
            throw 'Winget arm64 installer hashes do not match the arm64 installer'
        }
    }
}

if ($StaticOnly) {
    Write-Host "Static validation passed for aicsiy v$appVersion (aicsiy.iss, Winget x64/arm64, .syso COFF headers, available PE/ZIP artifacts)."
    return
}

if (!$IsccPath) {
    $candidates = @(
        "$env:ProgramFiles\Inno Setup 7\ISCC.exe"
        "${env:ProgramFiles(x86)}\Inno Setup 7\ISCC.exe"
        "$env:LOCALAPPDATA\Programs\Inno Setup 7\ISCC.exe"
        (Get-Command ISCC.exe -CommandType Application -All -ErrorAction SilentlyContinue).Source
    )
    foreach ($candidate in $candidates) {
        if (!$candidate -or !(Test-Path -LiteralPath $candidate -PathType Leaf)) { continue }
        $v = & $candidate --version 2>$null
        if ($LASTEXITCODE -eq 0 -and $v -match '^7\.') {
            $IsccPath = $candidate
            break
        }
    }
}
if (!$IsccPath) { throw 'Inno Setup 7 not found. Set -IsccPath or ISCC_PATH (or run with -StaticOnly).' }
if (!(Test-Path -LiteralPath $binary -PathType Leaf)) { throw 'Missing build/aicsiy.exe.' }
$version = (Get-Item -LiteralPath $binary).VersionInfo.ProductVersion
if ($version -ne $appVersion) { throw "build/aicsiy.exe version ($version) != state.go ($appVersion)" }
if (!(Test-Path -LiteralPath $setup -PathType Leaf)) { throw "Missing $setup." }
if (!(Test-Path -LiteralPath $builtManifestPath -PathType Leaf)) { throw "Missing $builtManifestPath." }

$uninstallKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\${issAppId}_is1"
$capabilities = 'HKCU:\Software\aicsiy\Capabilities'
$classKey = 'HKCU:\Software\Classes\aicsiy.ImageFile'
$applicationKey = 'HKCU:\Software\Classes\Applications\aicsiy.exe'
$registeredApps = 'HKCU:\Software\RegisteredApplications'
foreach ($extension in $expectedExtensions) {
    $openWith = Get-Item -LiteralPath "HKCU:\Software\Classes\$extension\OpenWithProgids" -ErrorAction SilentlyContinue
    if ($openWith -and $openWith.GetValueNames() -contains 'aicsiy.ImageFile') { throw "Existing aicsiy registration for $extension" }
}
$thumbClsidKey = 'HKCU:\Software\Classes\CLSID\{7C4A9D21-6E3B-4A8F-9B12-A1C517000001}'
$ownedKeys = @($uninstallKey, $capabilities, $classKey, $applicationKey, 'HKCU:\Software\Classes\aicsiy.Image', $thumbClsidKey)
foreach ($key in $ownedKeys) {
    if (Test-Path -LiteralPath $key) { throw "Existing aicsiy registration at $key. Use a clean test profile." }
}
if (Get-ItemProperty -LiteralPath $registeredApps -Name aicsiy -ErrorAction SilentlyContinue) {
    throw 'Use a clean test profile without an existing aicsiy registration'
}

function Invoke-SetupProcess([string]$File, [string[]]$Options) {
    $arguments = @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', '/SP-') + $Options
    $process = Start-Process -FilePath $File -ArgumentList $arguments -WindowStyle Hidden -Wait -PassThru
    if ($process.ExitCode -ne 0) { throw "$File returned $($process.ExitCode)" }
}

$testDir = Join-Path $build ("installer-test-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $testDir | Out-Null
$installDir = Join-Path $testDir 'Installed App'
$installed = Join-Path $installDir 'aicsiy.exe'
$uninstaller = Join-Path $installDir 'unins000.exe'
$taskList = if ($hasThumbDll) { '/TASKS=registerassoc,shellthumb' } else { '/TASKS=registerassoc' }
$options = @('/CURRENTUSER', '/NOICONS', $taskList, ('/DIR="' + $installDir + '"'))
try {
    & $IsccPath /Q '/DAppVersion=0.0.0' '/DTargetArch=amd64' "/O$testDir" '/Fprevious' (Join-Path $repoRoot 'packaging\aicsiy.iss')
    if ($LASTEXITCODE) { throw 'Failed to compile the upgrade fixture' }
    Invoke-SetupProcess (Join-Path $testDir 'previous.exe') ($options + '/LANG=english')
    if ((Get-ItemPropertyValue -LiteralPath $uninstallKey -Name DisplayVersion) -ne '0.0.0') {
        throw 'Previous version did not register'
    }
    Invoke-SetupProcess $setup ($options + '/LANG=chinesesimplified')
    foreach ($source in @((Join-Path $repoRoot 'LICENSE'), (Join-Path $build 'THIRD-PARTY-NOTICES.txt'))) {
        $copy = Join-Path $installDir (Split-Path -Leaf $source)
        if ((Get-FileHash -LiteralPath $copy).Hash -ne (Get-FileHash -LiteralPath $source).Hash) {
            throw "Incorrect installed license file $copy"
        }
    }
    if ((Get-ItemPropertyValue -LiteralPath $uninstallKey -Name DisplayVersion) -ne $version -or
        (Get-FileHash -LiteralPath $installed).Hash -ne (Get-FileHash -LiteralPath $binary).Hash) {
        throw 'Upgrade did not install the expected version and executable'
    }
    if ($hasRawDll) {
        $rawCopy = Join-Path $installDir 'aicsiy-raw.dll'
        if ((Get-FileHash -LiteralPath $rawCopy).Hash -ne (Get-FileHash -LiteralPath $rawDll).Hash) {
            throw 'Installed aicsiy-raw.dll does not match build artifact'
        }
    }
    if ($hasThumbDll) {
        $thumbCopy = Join-Path $installDir 'aicsiy-thumb.dll'
        if ((Get-FileHash -LiteralPath $thumbCopy).Hash -ne (Get-FileHash -LiteralPath $thumbDll).Hash) {
            throw 'Installed aicsiy-thumb.dll does not match build artifact'
        }
        $srv = (Get-Item -LiteralPath "$thumbClsidKey\InprocServer32").GetValue('')
        if ($srv -ne $thumbCopy) {
            throw "Unexpected shell thumb InprocServer32 path: $srv"
        }
    }
    $command = (Get-Item -LiteralPath "$classKey\shell\open\command").GetValue('')
    if ($command -ne ('"' + $installed + '" "%1"') -or
        (Get-ItemPropertyValue -LiteralPath $registeredApps -Name aicsiy) -ne 'Software\aicsiy\Capabilities') {
        throw 'Invalid Windows registration or open command'
    }
    $printToCmd = (Get-Item -LiteralPath "$classKey\shell\printto\command").GetValue('')
    if ($printToCmd -ne ('"' + $installed + '" --print-to "%1" "%2"')) {
        throw "Unexpected printto command: $printToCmd"
    }
    foreach ($comicExt in @('.cbz', '.cbr', '.cb7')) {
        $cw = Get-Item -LiteralPath "HKCU:\Software\Classes\$comicExt\OpenWithProgids"
        if ($cw.GetValueNames() -notcontains 'aicsiy.ImageFile') {
            throw "Missing OpenWithProgids registration for comic archive $comicExt"
        }
    }
    $associations = Get-Item -LiteralPath "$capabilities\FileAssociations"
    $extensions = $associations.GetValueNames()
    if (Compare-Object $expectedExtensions $extensions) { throw 'Installed associations differ from the Winget manifest' }
    $supported = Get-Item -LiteralPath "$applicationKey\SupportedTypes"
    if (Compare-Object $expectedExtensions $supported.GetValueNames()) { throw 'Unexpected SupportedTypes' }
    foreach ($extension in $extensions) {
        $openWith = Get-Item -LiteralPath "HKCU:\Software\Classes\$extension\OpenWithProgids"
        if ($associations.GetValue($extension) -ne 'aicsiy.ImageFile' -or $openWith.GetValueNames() -notcontains 'aicsiy.ImageFile') {
            throw "Missing file association for $extension"
        }
    }
} finally {
    if (Test-Path -LiteralPath $uninstaller) { Invoke-SetupProcess $uninstaller }
}
foreach ($path in ($ownedKeys + $installed + $uninstaller)) {
    if (Test-Path -LiteralPath $path) { throw "Uninstall left $path" }
}
if (Get-ItemProperty -LiteralPath $registeredApps -Name aicsiy -ErrorAction SilentlyContinue) {
    throw 'Uninstall left aicsiy registered in Default Apps'
}
foreach ($extension in $extensions) {
    $openWith = Get-Item -LiteralPath "HKCU:\Software\Classes\$extension\OpenWithProgids" -ErrorAction SilentlyContinue
    if ($openWith -and $openWith.GetValueNames() -contains 'aicsiy.ImageFile') { throw "Uninstall left $extension registered" }
}
Remove-Item -LiteralPath (Join-Path $testDir 'previous.exe')
if (!(Get-ChildItem -LiteralPath $testDir -Force)) { Remove-Item -LiteralPath $testDir }
Write-Host "Verified per-user installation, upgrade to $version, file associations and uninstall."
