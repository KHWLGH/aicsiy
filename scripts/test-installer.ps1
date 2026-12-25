param([string]$IsccPath = $env:ISCC_PATH)

$ErrorActionPreference = 'Stop'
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
if (!$IsccPath) { throw 'Inno Setup 7 not found. Set -IsccPath or ISCC_PATH.' }
$repoRoot = Split-Path -Parent $PSScriptRoot
$build = Join-Path $repoRoot 'build'
$binary = Join-Path $build 'aicsiy.exe'
$version = (Get-Item -LiteralPath $binary).VersionInfo.ProductVersion
$setup = Join-Path $build "aicsiy-v$version-windows-amd64-setup.exe"
$portableZip = Join-Path $build "aicsiy-v$version-windows-amd64-portable.zip"
$manifest = Get-Content -LiteralPath (Join-Path $build 'winget\aicsiy.aicsiy.installer.yaml') -Raw
$hash = (Get-FileHash -LiteralPath $setup).Hash
if (($manifest -split "`n" | Where-Object { $_.Trim() -eq "InstallerSha256: $hash" }).Count -ne 2) {
    throw 'Winget x64 installer hashes do not match the installer'
}
$arm64Setup = Join-Path $build "aicsiy-v$version-windows-arm64-setup.exe"
if (Test-Path -LiteralPath $arm64Setup -PathType Leaf) {
    $armHash = (Get-FileHash -LiteralPath $arm64Setup).Hash
    if (($manifest -split "`n" | Where-Object { $_.Trim() -eq "InstallerSha256: $armHash" }).Count -ne 2) {
        throw 'Winget arm64 installer hashes do not match the arm64 installer'
    }
}
$hasThumbDll = Test-Path -LiteralPath (Join-Path $build 'aicsiy-thumb.dll') -PathType Leaf
$hasRawDll = Test-Path -LiteralPath (Join-Path $build 'aicsiy-raw.dll') -PathType Leaf
if ((Test-Path -LiteralPath $portableZip -PathType Leaf) -and $hasThumbDll) {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $z = [System.IO.Compression.ZipFile]::OpenRead($portableZip)
    try {
        $entryNames = @($z.Entries | ForEach-Object { $_.FullName })
        if ($entryNames -notcontains 'aicsiy-thumb.dll') {
            throw 'Portable ZIP is missing aicsiy-thumb.dll'
        }
        if ($hasRawDll -and ($entryNames -notcontains 'aicsiy-raw.dll')) {
            throw 'Portable ZIP is missing aicsiy-raw.dll'
        }
    } finally {
        $z.Dispose()
    }
}
$issText = Get-Content -LiteralPath (Join-Path $repoRoot 'packaging\aicsiy.iss') -Raw
if ($issText -match 'HasWICDecoderForExt') {
    throw 'packaging/aicsiy.iss still contains dead function HasWICDecoderForExt'
}
if ($issText -notmatch 'ShellThumbScopeArg') {
    throw 'packaging/aicsiy.iss missing /ALLUSERS ShellThumbScopeArg scope routing'
}
$uninstallKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\{8F6B2D59-4C7A-4A9E-9D1C-5E7A8F2A1C01}_is1'
$capabilities = 'HKCU:\Software\aicsiy\Capabilities'
$classKey = 'HKCU:\Software\Classes\aicsiy.ImageFile'
$applicationKey = 'HKCU:\Software\Classes\Applications\aicsiy.exe'
$registeredApps = 'HKCU:\Software\RegisteredApplications'
$expectedExtensions = [regex]::Matches($manifest, '(?m)^  - (\w+)\r?$') | ForEach-Object { '.' + $_.Groups[1].Value }
if (!$expectedExtensions) { throw 'Winget file extensions are missing' }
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
    & $IsccPath /Q '/DAppVersion=0.0.0' "/O$testDir" '/Fprevious' (Join-Path $repoRoot 'packaging\aicsiy.iss')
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
        if ((Get-FileHash -LiteralPath $rawCopy).Hash -ne (Get-FileHash -LiteralPath (Join-Path $build 'aicsiy-raw.dll')).Hash) {
            throw 'Installed aicsiy-raw.dll does not match build artifact'
        }
    }
    if ($hasThumbDll) {
        $thumbCopy = Join-Path $installDir 'aicsiy-thumb.dll'
        if ((Get-FileHash -LiteralPath $thumbCopy).Hash -ne (Get-FileHash -LiteralPath (Join-Path $build 'aicsiy-thumb.dll')).Hash) {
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
