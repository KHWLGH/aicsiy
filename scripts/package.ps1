param(
    [switch]$SkipBuild,
    [switch]$RequireInstaller,
    [string]$IsccPath = $env:ISCC_PATH
)

$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    if (-not $SkipBuild) {
        if (Get-Command cargo -ErrorAction SilentlyContinue) {
            Write-Host "==> Building companion native DLLs..."
            & "$PSScriptRoot\build-native.ps1"
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        }
        Write-Host "==> Building release binary..."
        & "$PSScriptRoot\build.ps1"
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }

    $exePath = Join-Path $repoRoot "build\aicsiy.exe"
    if (-not (Test-Path $exePath)) {
        throw "Missing build\aicsiy.exe. Run scripts\build.ps1 first."
    }

    # Read single source of truth Version constant from internal/app/state.go
    $stateSrc = Get-Content (Join-Path $repoRoot "internal\app\state.go") -Raw
    $verMatch = [regex]::Match($stateSrc, 'Version\s*=\s*"([^"]+)"')
    if (-not $verMatch.Success) { throw 'Missing application version in internal/app/state.go' }
    $version = $verMatch.Groups[1].Value
    if ((Get-Item -LiteralPath $exePath).VersionInfo.ProductVersion -ne $version) {
        throw 'Version mismatch. Run go run ./scripts/genicon.go and rebuild aicsiy.exe.'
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
    & "$PSScriptRoot\write-notices.ps1"
    $zipName = "aicsiy-v$version-windows-amd64-portable.zip"
    $zipPath = Join-Path $repoRoot "build\$zipName"
    if (Test-Path $zipPath) { Remove-Item $zipPath -Force }

    $staging = Join-Path $repoRoot "build\_staging_portable"
    if (Test-Path $staging) { Remove-Item $staging -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $staging | Out-Null
    Copy-Item $exePath (Join-Path $staging "aicsiy.exe")
    $rawDll = Join-Path $repoRoot "build\aicsiy-raw.dll"
    if (Test-Path -LiteralPath $rawDll -PathType Leaf) {
        Copy-Item -LiteralPath $rawDll -Destination (Join-Path $staging "aicsiy-raw.dll")
    }
    $thumbDll = Join-Path $repoRoot "build\aicsiy-thumb.dll"
    if (Test-Path -LiteralPath $thumbDll -PathType Leaf) {
        Copy-Item -LiteralPath $thumbDll -Destination (Join-Path $staging "aicsiy-thumb.dll")
    }
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    # Include portable.txt so the portable ZIP keeps settings.json, shader cache & logs/ beside aicsiy.exe out of the box.
    [System.IO.File]::WriteAllText((Join-Path $staging "portable.txt"), "Keep this file next to aicsiy.exe to run in portable mode (stores settings.json, ShaderCache/, and logs/ in this folder).`n", $utf8NoBom)
    Copy-Item -LiteralPath 'README.md','README.zh-CN.md','LICENSE','build\THIRD-PARTY-NOTICES.txt' -Destination $staging

    $sevenZip = Get-Command "7z" -ErrorAction SilentlyContinue
    if ($sevenZip) {
        Write-Host "==> Compressing portable ZIP via $($sevenZip.Source) (Deflate Ultra)..."
        & $sevenZip.Source a -tzip -mx=9 -bso0 -bsp0 $zipPath (Join-Path $staging "*")
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    } else {
        Compress-Archive -Path (Join-Path $staging "*") -DestinationPath $zipPath -CompressionLevel Optimal
    }
    Remove-Item $staging -Recurse -Force

    $artifacts = @($exePath, $zipPath, (Join-Path $repoRoot 'build\THIRD-PARTY-NOTICES.txt'))
    $setupLeaf = "aicsiy-v$version-windows-amd64-setup.exe"
    $setupPath = Join-Path $repoRoot "build\$setupLeaf"
    $arm64ExePath = Join-Path $repoRoot "build\aicsiy-windows-arm64.exe"
    $arm64SetupLeaf = "aicsiy-v$version-windows-arm64-setup.exe"
    $arm64SetupPath = Join-Path $repoRoot "build\$arm64SetupLeaf"
    if ($IsccPath) {
        Write-Host "==> Compiling amd64 installer with Inno Setup $compilerVersion..."
        if (Test-Path -LiteralPath $setupPath) { Remove-Item -LiteralPath $setupPath }
        & $IsccPath /Q "/DAppVersion=$version" "/DTargetArch=amd64" (Join-Path $repoRoot "packaging\aicsiy.iss")
        if ($LASTEXITCODE -or !(Test-Path -LiteralPath $setupPath -PathType Leaf)) {
            throw "Failed to produce $setupLeaf"
        }
        $artifacts += $setupPath

        if (Test-Path -LiteralPath $arm64ExePath -PathType Leaf) {
            Write-Host "==> Compiling arm64 installer with Inno Setup $compilerVersion..."
            if (Test-Path -LiteralPath $arm64SetupPath) { Remove-Item -LiteralPath $arm64SetupPath }
            & $IsccPath /Q "/DAppVersion=$version" "/DTargetArch=arm64" (Join-Path $repoRoot "packaging\aicsiy.iss")
            if ($LASTEXITCODE -or !(Test-Path -LiteralPath $arm64SetupPath -PathType Leaf)) {
                throw "Failed to produce $arm64SetupLeaf"
            }
            $artifacts += $arm64SetupPath
        }
    } else {
        Write-Host "Note: Inno Setup (ISCC.exe) not found; skipped .exe installer compilation. Portable ZIP ready."
    }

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
        if (Test-Path $wingetOut) { Remove-Item $wingetOut -Recurse -Force }
        New-Item -ItemType Directory -Force -Path $wingetOut | Out-Null
        $setupHash = $hashes[$setupLeaf]
        $arm64SetupHash = $hashes[$arm64SetupLeaf]
        foreach ($mf in (Get-ChildItem -Path $wingetSrc -Filter "*.yaml")) {
            $txt = (Get-Content $mf.FullName -Raw -Encoding UTF8) -replace "`r`n", "`n"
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
