param([string]$TargetOS = 'windows', [string]$TargetArch = 'amd64')

$ErrorActionPreference = 'Stop'
$previousOS, $previousArch, $previousCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $TargetOS, $TargetArch, '0'
    $tags = 'mygo_nowebview,mygo_noinspector,mygo_nodownload'
    $modArgs = @()
    if ($TargetOS -eq 'windows') {
        $tags += ',aicsiy_precompiled_shaders'
        $modArgs = @('-modfile', 'build/go.hdr.mod')
    } elseif (Test-Path -LiteralPath 'build/go.hdr.mod' -PathType Leaf) {
        $modArgs = @('-modfile', 'build/go.hdr.mod')
    }
    $template = '{{if and .Module (not .Module.Main)}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}|{{.Dir}}{{end}}'
    $packages = go list @modArgs -tags $tags -deps -f $template ./cmd/aicsiy
    if ($LASTEXITCODE -or !$packages) { throw 'Unable to enumerate release dependencies' }
    $goroot = go env GOROOT
    $notices = [ordered]@{ 'Go runtime and standard library' = (Join-Path $goroot 'LICENSE') }
    foreach ($package in ($packages | Sort-Object -Unique)) {
        $module, $version, $root, $dir = $package -split '\|'
        $heading = "$module $version"
        if (!$notices.Contains($heading)) {
            $license = Get-ChildItem -LiteralPath $root -File | Where-Object Name -Match '^(LICENSE|COPYING)(\.txt|\.md)?$' | Select-Object -First 1
            if (!$license) { throw "Missing license for $module" }
            $notices[$heading] = $license.FullName
        }
        if ($dir -ne $root) {
            foreach ($file in (Get-ChildItem -LiteralPath $dir -File | Where-Object Name -Match '^(LICENSE|COPYING|NOTICE)(\.|$)')) {
                $relative = $file.FullName.Substring($root.Length + 1).Replace('\', '/')
                $notices["$heading / $relative"] = $file.FullName
            }
        }
    }
    $text = foreach ($notice in $notices.GetEnumerator()) {
        "===== $($notice.Key) ====="
        Get-Content -LiteralPath $notice.Value -Raw -Encoding UTF8
    }
    $companionNotes = @()
    if ($TargetOS -eq 'windows') {
        if ((Test-Path -LiteralPath 'tools/winraw/Cargo.toml') -and ((Test-Path -LiteralPath 'build/aicsiy-raw.dll') -or (Test-Path -LiteralPath 'build/aicsiy-raw-arm64.dll'))) {
            $companionNotes += @"
===== aicsiy-raw.dll (Optional Dynamically Loaded Companion Library) =====
aicsiy loads aicsiy-raw.dll dynamically via Windows LoadLibrary/GetProcAddress (CGO_ENABLED=0).
Core components in aicsiy-raw.dll:
- rawler 0.8 (https://github.com/dnglab/dnglab) — LGPL-2.1-only
- rayon 1.x — MIT OR Apache-2.0
Because it is distributed as a separate replaceable companion DLL, users may replace aicsiy-raw.dll with a modified compatible build implementing the documented ABI v4 interface.
"@
        }
        if ((Test-Path -LiteralPath 'tools/winthumb/Cargo.toml') -and ((Test-Path -LiteralPath 'build/aicsiy-thumb.dll') -or (Test-Path -LiteralPath 'build/aicsiy-thumb-arm64.dll'))) {
            $companionNotes += @"
===== aicsiy-thumb.dll (Optional Windows Explorer IThumbnailProvider COM DLL) =====
Core components in aicsiy-thumb.dll:
- windows-rs 0.58 — MIT OR Apache-2.0
- image 0.25 — MIT OR Apache-2.0
- jxl-oxide 0.12 — MIT OR Apache-2.0
- exr 1.74 — BSD-3-Clause
- ddsfile 0.5 — MIT
- zip 2.x — MIT
- resvg 0.45 / usvg / tiny-skia — MIT OR Apache-2.0
"@
        }
    } elseif ($TargetOS -eq 'darwin' -and (Test-Path -LiteralPath 'tools/winraw/Cargo.toml') -and (Test-Path -LiteralPath 'build/libaicsiy_raw.dylib')) {
        $companionNotes += @"
===== libaicsiy_raw.dylib (Optional Dynamically Loaded Companion Library) =====
aicsiy loads libaicsiy_raw.dylib dynamically via purego (dlopen/dlsym, CGO_ENABLED=0).
Core components in libaicsiy_raw.dylib:
- rawler 0.8 (https://github.com/dnglab/dnglab) — LGPL-2.1-only
- rayon 1.x — MIT OR Apache-2.0
Because it is distributed as a separate replaceable companion library, users may replace libaicsiy_raw.dylib with a modified compatible build implementing the documented ABI v4 interface.
"@
    } elseif ($TargetOS -eq 'linux' -and (Test-Path -LiteralPath 'tools/winraw/Cargo.toml') -and (Test-Path -LiteralPath 'build/libaicsiy_raw.so')) {
        $companionNotes += @"
===== libaicsiy_raw.so (Optional Dynamically Loaded Companion Library) =====
aicsiy loads libaicsiy_raw.so dynamically via purego (dlopen/dlsym, CGO_ENABLED=0).
Core components in libaicsiy_raw.so:
- rawler 0.8 (https://github.com/dnglab/dnglab) — LGPL-2.1-only
- rayon 1.x — MIT OR Apache-2.0
Because it is distributed as a separate replaceable companion library, users may replace libaicsiy_raw.so with a modified compatible build implementing the documented ABI v4 interface.
"@
    }
    if ($companionNotes.Count -gt 0) {
        $text = @($text) + $companionNotes
    }
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    $noticesPath = Join-Path (Get-Location).Path 'build/THIRD-PARTY-NOTICES.txt'
    [System.IO.File]::WriteAllText($noticesPath, (($text -join "`n") + "`n"), $utf8NoBom)
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $previousOS, $previousArch, $previousCGO
    Pop-Location
}
