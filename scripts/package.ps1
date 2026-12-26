param(
    [switch]$SkipBuild,
    [switch]$RequireInstaller,
    [switch]$IncludeArm64,
    [switch]$RequireArm64,
    [string]$IsccPath = $env:ISCC_PATH
)

$ErrorActionPreference = "Stop"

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

function New-PortableZip(
    [string]$RepoRoot,
    [string]$ExePath,
    [string]$RawDllPath,
    [string]$ThumbDllPath,
    [string]$ZipPath,
    [string]$StagingName,
    [System.Text.Encoding]$Utf8NoBom
) {
    if (Test-Path -LiteralPath $ZipPath) { Remove-Item -LiteralPath $ZipPath -Force }
    $staging = Join-Path $RepoRoot "build\$StagingName"
    if (Test-Path -LiteralPath $staging) { Remove-Item -LiteralPath $staging -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $staging | Out-Null
    try {
        Copy-Item -LiteralPath $ExePath -Destination (Join-Path $staging "aicsiy.exe")
        if ($RawDllPath -and (Test-Path -LiteralPath $RawDllPath -PathType Leaf)) {
            Copy-Item -LiteralPath $RawDllPath -Destination (Join-Path $staging "aicsiy-raw.dll")
        }
        if ($ThumbDllPath -and (Test-Path -LiteralPath $ThumbDllPath -PathType Leaf)) {
            Copy-Item -LiteralPath $ThumbDllPath -Destination (Join-Path $staging "aicsiy-thumb.dll")
        }
        # Include portable.txt so the portable ZIP keeps settings.json, shader cache & logs/ beside aicsiy.exe out of the box.
        [System.IO.File]::WriteAllText((Join-Path $staging "portable.txt"), "Keep this file next to aicsiy.exe to run in portable mode (stores settings.json, ShaderCache/, and logs/ in this folder).`n", $Utf8NoBom)
        Copy-Item -LiteralPath 'README.md','README.zh-CN.md','LICENSE','build\THIRD-PARTY-NOTICES.txt' -Destination $staging

        $sevenZip = Get-Command "7z" -ErrorAction SilentlyContinue
        if ($sevenZip) {
            Write-Host "==> Compressing $(Split-Path -Leaf $ZipPath) via $($sevenZip.Source) (Deflate Ultra)..."
            & $sevenZip.Source a -tzip -mx=9 -bso0 -bsp0 $ZipPath (Join-Path $staging "*")
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        } else {
            Compress-Archive -Path (Join-Path $staging "*") -DestinationPath $ZipPath -CompressionLevel Optimal
        }
    } finally {
        if (Test-Path -LiteralPath $staging) { Remove-Item -LiteralPath $staging -Recurse -Force }
    }
    if ((Get-Item -LiteralPath $ZipPath).Length -gt 30MB) {
        throw "Release artifact exceeds 30 MiB: $ZipPath"
    }
}

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    $wantArm64Build = $IncludeArm64 -or $RequireArm64
    if (-not $SkipBuild) {
        if (Get-Command cargo -ErrorAction SilentlyContinue) {
            Write-Host "==> Building amd64 companion native DLLs..."
            & "$PSScriptRoot\build-native.ps1" -TargetArch amd64
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            if ($wantArm64Build) {
                Write-Host "==> Building arm64 companion native DLLs..."
                & "$PSScriptRoot\build-native.ps1" -TargetArch arm64 -SkipTests
                if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            }
        }
        Write-Host "==> Building amd64 release binary..."
        & "$PSScriptRoot\build.ps1" -TargetOS windows -TargetArch amd64
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        if ($wantArm64Build) {
            Write-Host "==> Building arm64 release binary..."
            & "$PSScriptRoot\build.ps1" -TargetOS windows -TargetArch arm64
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        }
    }

    $exePath = Join-Path $repoRoot "build\aicsiy.exe"
    if (-not (Test-Path -LiteralPath $exePath -PathType Leaf)) {
        throw "Missing build\aicsiy.exe. Run scripts\build.ps1 first."
    }
    $arm64ExePath = Join-Path $repoRoot "build\aicsiy-windows-arm64.exe"
    $hasArm64 = Test-Path -LiteralPath $arm64ExePath -PathType Leaf
    if ($RequireArm64 -and -not $hasArm64) {
        throw "Missing build\aicsiy-windows-arm64.exe (required by -RequireArm64)."
    }

    # Read single source of truth Version constant from internal/app/state.go
    $stateSrc = Get-Content (Join-Path $repoRoot "internal\app\state.go") -Raw
    $verMatch = [regex]::Match($stateSrc, 'Version\s*=\s*"([^"]+)"')
    if (-not $verMatch.Success) { throw 'Missing application version in internal/app/state.go' }
    $version = $verMatch.Groups[1].Value

    if ((Get-Item -LiteralPath $exePath).VersionInfo.ProductVersion -ne $version) {
        throw 'amd64 version mismatch. Run go run ./scripts/genicon.go and rebuild aicsiy.exe.'
    }
    Assert-PEMachine $exePath 0x8664 'build\aicsiy.exe'

    $rawDll = Join-Path $repoRoot "build\aicsiy-raw.dll"
    $thumbDll = Join-Path $repoRoot "build\aicsiy-thumb.dll"
    if (Test-Path -LiteralPath $rawDll -PathType Leaf) { Assert-PEMachine $rawDll 0x8664 'build\aicsiy-raw.dll' }
    if (Test-Path -LiteralPath $thumbDll -PathType Leaf) { Assert-PEMachine $thumbDll 0x8664 'build\aicsiy-thumb.dll' }

    $arm64RawDll = Join-Path $repoRoot "build\aicsiy-raw-arm64.dll"
    $arm64ThumbDll = Join-Path $repoRoot "build\aicsiy-thumb-arm64.dll"
    if ($hasArm64) {
        if ((Get-Item -LiteralPath $arm64ExePath).VersionInfo.ProductVersion -ne $version) {
            throw 'arm64 version mismatch. Run go run ./scripts/genicon.go and rebuild aicsiy-windows-arm64.exe.'
        }
        Assert-PEMachine $arm64ExePath 0xAA64 'build\aicsiy-windows-arm64.exe'
        if (Test-Path -LiteralPath $arm64RawDll -PathType Leaf) { Assert-PEMachine $arm64RawDll 0xAA64 'build\aicsiy-raw-arm64.dll' }
        if (Test-Path -LiteralPath $arm64ThumbDll -PathType Leaf) { Assert-PEMachine $arm64ThumbDll 0xAA64 'build\aicsiy-thumb-arm64.dll' }
    }

    if ($IsccPath) {
        $compilerVersion = & $IsccPath --version
        if ($LASTEXITCODE -or $compilerVersion -notmatch '^7\.') { throw 'Inno Setup 7 is required. Set -IsccPath to its ISCC.exe.' }
    } else {
        $candidates = @(
            "$env:ProgramFiles\Inno Setup 7\ISCC.exe"
            "${env:ProgramFiles(x86)}\Inno Setup 7\ISCC.exe"
            "$env:LOCALAPPDATA\Programs\Inno Setup 7\ISCC.exe"
            (Get-Command ISCC.exe -CommandType Application -All -ErrorAction SilentlyContinue).Source
        )
        foreach ($candidate in $candidates) {
            if (!$candidate -or !(Test-Path -LiteralPath $candidate -PathType Leaf)) { continue }
            $compilerVersion = & $candidate --version 2>$null
            if ($LASTEXITCODE -eq 0 -and $compilerVersion -match '^7\.') {
                $IsccPath = $candidate
                break
            }
        }
    }
    if (!$IsccPath -and $RequireInstaller) {
        throw 'Inno Setup 7 not found. Set -IsccPath to ISCC.exe.'
    }

    if (!(Test-Path -LiteralPath 'build/go.hdr.mod')) {
        go run ./scripts/patch_mygo.go | Out-Null
        if ($LASTEXITCODE) { throw 'Unable to prepare Windows renderer dependencies' }
    }
    & "$PSScriptRoot\write-notices.ps1" -TargetOS windows -TargetArch amd64

    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)

    $zipLeaf = "aicsiy-v$version-windows-amd64-portable.zip"
    $zipPath = Join-Path $repoRoot "build\$zipLeaf"
    New-PortableZip -RepoRoot $repoRoot -ExePath $exePath -RawDllPath $rawDll -ThumbDllPath $thumbDll -ZipPath $zipPath -StagingName '_staging_portable_amd64' -Utf8NoBom $utf8NoBom

    $arm64ZipLeaf = "aicsiy-v$version-windows-arm64-portable.zip"
    $arm64ZipPath = Join-Path $repoRoot "build\$arm64ZipLeaf"
    if ($hasArm64) {
        New-PortableZip -RepoRoot $repoRoot -ExePath $arm64ExePath -RawDllPath $arm64RawDll -ThumbDllPath $arm64ThumbDll -ZipPath $arm64ZipPath -StagingName '_staging_portable_arm64' -Utf8NoBom $utf8NoBom
    }

    # Order artifacts with Installers FIRST, followed by Portable ZIPs, standalone exe, and notices.
    $artifacts = @()
    $setupLeaf = "aicsiy-v$version-windows-amd64-setup.exe"
    $setupPath = Join-Path $repoRoot "build\$setupLeaf"
    $arm64SetupLeaf = "aicsiy-v$version-windows-arm64-setup.exe"
    $arm64SetupPath = Join-Path $repoRoot "build\$arm64SetupLeaf"
    if ($IsccPath) {
        Write-Host "==> Compiling amd64 installer with Inno Setup $compilerVersion..."
        if (Test-Path -LiteralPath $setupPath) { Remove-Item -LiteralPath $setupPath -Force }
        & $IsccPath /Q "/DAppVersion=$version" "/DTargetArch=amd64" (Join-Path $repoRoot "packaging\aicsiy.iss")
        if ($LASTEXITCODE -or !(Test-Path -LiteralPath $setupPath -PathType Leaf)) {
            throw "Failed to produce $setupLeaf"
        }
        Assert-PEMachine $setupPath 0x8664 $setupLeaf
        $artifacts += $setupPath

        if ($hasArm64) {
            Write-Host "==> Compiling arm64 installer with Inno Setup $compilerVersion..."
            if (Test-Path -LiteralPath $arm64SetupPath) { Remove-Item -LiteralPath $arm64SetupPath -Force }
            & $IsccPath /Q "/DAppVersion=$version" "/DTargetArch=arm64" (Join-Path $repoRoot "packaging\aicsiy.iss")
            if ($LASTEXITCODE -or !(Test-Path -LiteralPath $arm64SetupPath -PathType Leaf)) {
                throw "Failed to produce $arm64SetupLeaf"
            }
            # Inno Setup 7.1.1 SetupArchitecture=x64 emits an x64 loader (with native ARM64EC LZMA DLL) targeting ARM64.
            Assert-PEMachine $arm64SetupPath 0x8664 $arm64SetupLeaf
            $artifacts += $arm64SetupPath
        }
    } else {
        Write-Host "Note: Inno Setup (ISCC.exe) not found; skipped .exe installer compilation. Portable ZIP(s) ready."
    }

    $artifacts += $zipPath
    if ($hasArm64) {
        $artifacts += $arm64ZipPath
    }
    $artifacts += $exePath
    $artifacts += (Join-Path $repoRoot 'build\THIRD-PARTY-NOTICES.txt')

    # Compute SHA256 hashes using .NET SHA256 (works reliably in every Windows PowerShell environment)
    $hashes = @{}
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try {
        $sumLines = foreach ($a in $artifacts) {
            if ((Get-Item -LiteralPath $a).Length -gt 30MB) { throw "Release artifact exceeds 30 MiB: $a" }
            $fs = [System.IO.File]::OpenRead($a)
            try {
                $hashBytes = $sha.ComputeHash($fs)
            } finally {
                $fs.Dispose()
            }
            $hex = ([System.BitConverter]::ToString($hashBytes)).Replace("-", "").ToLowerInvariant()
            $leaf = Split-Path -Leaf $a
            $hashes[$leaf] = $hex.ToUpperInvariant()
            "{0}  {1}" -f $hex, $leaf
        }
    } finally {
        $sha.Dispose()
    }
    $sumPath = Join-Path $repoRoot "build\SHA256SUMS.txt"
    Set-Content -Path $sumPath -Value $sumLines -Encoding ASCII

    # Emit release-ready multi-file Winget manifests in build\winget\ with synced version & SHA256
    $wingetSrc = Join-Path $repoRoot "packaging\winget"
    if ($IsccPath) {
        $wingetOut = Join-Path $repoRoot "build\winget"
        if (Test-Path -LiteralPath $wingetOut) { Remove-Item -LiteralPath $wingetOut -Recurse -Force }
        New-Item -ItemType Directory -Force -Path $wingetOut | Out-Null
        $setupHash = $hashes[$setupLeaf]
        $arm64SetupHash = $hashes[$arm64SetupLeaf]
        foreach ($mf in (Get-ChildItem -Path $wingetSrc -Filter "*.yaml")) {
            $txt = (Get-Content -LiteralPath $mf.FullName -Raw -Encoding UTF8) -replace "`r`n", "`n"
            $txt = [regex]::Replace($txt, '(?m)^PackageVersion:\s*.+$', "PackageVersion: $version")
            $txt = [regex]::Replace($txt, '/releases/download/v[^/]+/aicsiy-v[^/\r\n]+-windows-amd64-setup\.exe', "/releases/download/v$version/$setupLeaf")
            $txt = [regex]::Replace($txt, '/releases/download/v[^/]+/aicsiy-v[^/\r\n]+-windows-arm64-setup\.exe', "/releases/download/v$version/$arm64SetupLeaf")
            $txt = [regex]::Replace($txt, '/releases/tag/v[^\r\n]+', "/releases/tag/v$version")
            $txt = $txt.Replace('<REPLACE_WITH_SHA256_FROM_BUILD_SHA256SUMS_TXT>', $setupHash)
            if ($arm64SetupHash) {
                $txt = $txt.Replace('<REPLACE_WITH_ARM64_SHA256_FROM_BUILD_SHA256SUMS_TXT>', $arm64SetupHash)
            } else {
                # Drop arm64 installer entries cleanly when packaging amd64-only locally.
                $txt = [regex]::Replace($txt, '(?s)\n  - Architecture: arm64.*?(?=\nManifestType:)', '')
            }
            if ($txt -match '<REPLACE_WITH_') {
                throw "Unresolved placeholder left in generated Winget manifest: $($mf.Name)"
            }
            [System.IO.File]::WriteAllText((Join-Path $wingetOut $mf.Name), $txt, $utf8NoBom)
        }
    }

    Write-Host ""
    Write-Host "==> Release packaging complete (v$version):"
    foreach ($line in $sumLines) {
        Write-Host "    $line"
    }
} finally {
    Pop-Location
}
