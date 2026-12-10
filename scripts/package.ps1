param(
    [switch]$SkipBuild
)

$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    if (-not $SkipBuild) {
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
    $version = if ($verMatch.Success) { $verMatch.Groups[1].Value } else { "1.0.0" }

    $zipName = "aicsiy-v$version-windows-amd64-portable.zip"
    $zipPath = Join-Path $repoRoot "build\$zipName"
    if (Test-Path $zipPath) { Remove-Item $zipPath -Force }

    $staging = Join-Path $repoRoot "build\_staging_portable"
    if (Test-Path $staging) { Remove-Item $staging -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $staging | Out-Null
    Copy-Item $exePath (Join-Path $staging "aicsiy.exe")
    # Include portable.txt so the portable ZIP keeps settings.json, shader cache & logs/ beside aicsiy.exe out of the box.
    Set-Content -Path (Join-Path $staging "portable.txt") -Value "Keep this file next to aicsiy.exe to run in portable mode (stores settings.json, shader cache, and logs/ in this folder)." -Encoding UTF8
    if (Test-Path (Join-Path $repoRoot "README.md")) {
        Copy-Item (Join-Path $repoRoot "README.md") (Join-Path $staging "README.md")
    }
    if (Test-Path (Join-Path $repoRoot "LICENSE")) {
        Copy-Item (Join-Path $repoRoot "LICENSE") (Join-Path $staging "LICENSE")
    }

    $sevenZip = Get-Command "7z" -ErrorAction SilentlyContinue
    if ($sevenZip) {
        Write-Host "==> Compressing portable ZIP via $($sevenZip.Source) (Deflate Ultra)..."
        & $sevenZip.Source a -tzip -mx=9 -bso0 -bsp0 $zipPath (Join-Path $staging "*")
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    } else {
        Compress-Archive -Path (Join-Path $staging "*") -DestinationPath $zipPath -CompressionLevel Optimal
    }
    Remove-Item $staging -Recurse -Force

    $artifacts = @($exePath, $zipPath)
    $setupPath = $null

    # Optionally build Inno Setup installer when ISCC.exe is installed
    $iscc = Get-Command "ISCC.exe" -ErrorAction SilentlyContinue
    if (-not $iscc) {
        $candidates = @(
            "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe",
            "$env:ProgramFiles\Inno Setup 6\ISCC.exe",
            "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe"
        )
        foreach ($cand in $candidates) {
            if (Test-Path $cand) {
                $iscc = Get-Item $cand
                break
            }
        }
    }

    if ($iscc) {
        Write-Host "==> Compiling Inno Setup installer via $($iscc.FullName)..."
        & $iscc.FullName "/DAppVersion=$version" (Join-Path $repoRoot "packaging\aicsiy.iss")
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        $candidateSetup = Join-Path $repoRoot "build\aicsiy-v$version-windows-amd64-setup.exe"
        if (Test-Path $candidateSetup) {
            $setupPath = $candidateSetup
            $artifacts += $setupPath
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
    if (Test-Path $wingetSrc) {
        $wingetOut = Join-Path $repoRoot "build\winget"
        if (Test-Path $wingetOut) { Remove-Item $wingetOut -Recurse -Force }
        New-Item -ItemType Directory -Force -Path $wingetOut | Out-Null
        $setupLeaf = "aicsiy-v$version-windows-amd64-setup.exe"
        $setupHash = if ($hashes.ContainsKey($setupLeaf)) { $hashes[$setupLeaf] } else { "<REPLACE_WITH_SHA256_FROM_BUILD_SHA256SUMS_TXT>" }
        foreach ($mf in (Get-ChildItem -Path $wingetSrc -Filter "*.yaml")) {
            $txt = Get-Content $mf.FullName -Raw
            $txt = [regex]::Replace($txt, '(?m)^PackageVersion:\s*.+$', "PackageVersion: $version")
            $txt = [regex]::Replace($txt, '/releases/download/v[^/]+/aicsiy-v[^-]+-windows-amd64-setup\.exe', "/releases/download/v$version/$setupLeaf")
            $txt = [regex]::Replace($txt, '/releases/tag/v[^\r\n]+', "/releases/tag/v$version")
            $txt = [regex]::Replace($txt, '(?m)^(\s*InstallerSha256:\s*).+$', "`${1}$setupHash")
            Set-Content -Path (Join-Path $wingetOut $mf.Name) -Value $txt -Encoding UTF8 -NoNewline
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
