param(
    [ValidateSet('windows', 'darwin', 'linux')]
    [string]$TargetOS = 'windows',
    [ValidateSet('amd64', 'arm64')]
    [string]$TargetArch = 'amd64',
    [string]$RustTarget = '',
    [switch]$SkipTests
)

$ErrorActionPreference = 'Stop'

function Get-PEMachine([byte[]]$Bytes, [string]$Label) {
    if ($Bytes.Length -lt 0x40 -or $Bytes[0] -ne 0x4D -or $Bytes[1] -ne 0x5A) {
        throw "$Label is not a valid PE image (missing MZ header)"
    }
    $peOff = [System.BitConverter]::ToInt32($Bytes, 0x3C)
    if ($peOff -lt 0x40 -or ($peOff + 24) -gt $Bytes.Length) {
        throw "$Label has invalid PE header offset $peOff"
    }
    if ($Bytes[$peOff] -ne 0x50 -or $Bytes[$peOff + 1] -ne 0x45 -or $Bytes[$peOff + 2] -ne 0 -or $Bytes[$peOff + 3] -ne 0) {
        throw "$Label is missing PE signature"
    }
    return [System.BitConverter]::ToUInt16($Bytes, $peOff + 4)
}

function Convert-RVAToFileOffset([byte[]]$Bytes, [int]$PeOff, [uint32]$Rva) {
    $numSections = [System.BitConverter]::ToUInt16($Bytes, $PeOff + 6)
    $optSize = [System.BitConverter]::ToUInt16($Bytes, $PeOff + 20)
    $secTable = $PeOff + 24 + $optSize
    for ($i = 0; $i -lt $numSections; $i++) {
        $sh = $secTable + ($i * 40)
        if ($sh + 40 -gt $Bytes.Length) { break }
        $vSize = [System.BitConverter]::ToUInt32($Bytes, $sh + 8)
        $vAddr = [System.BitConverter]::ToUInt32($Bytes, $sh + 12)
        $rawSize = [System.BitConverter]::ToUInt32($Bytes, $sh + 16)
        $rawPtr = [System.BitConverter]::ToUInt32($Bytes, $sh + 20)
        $span = [Math]::Max($vSize, $rawSize)
        if ($Rva -ge $vAddr -and $Rva -lt ($vAddr + $span)) {
            $off = [int64]$rawPtr + ([int64]$Rva - [int64]$vAddr)
            if ($off -ge 0 -and $off -lt $Bytes.Length) {
                return [int]$off
            }
        }
    }
    return -1
}

function Get-PEExportNames([byte[]]$Bytes) {
    $names = New-Object System.Collections.Generic.List[string]
    if ($Bytes.Length -lt 0x40 -or $Bytes[0] -ne 0x4D -or $Bytes[1] -ne 0x5A) { return $names }
    $peOff = [System.BitConverter]::ToInt32($Bytes, 0x3C)
    if ($peOff -lt 0x40 -or ($peOff + 24) -gt $Bytes.Length) { return $names }
    $optOff = $peOff + 24
    $magic = [System.BitConverter]::ToUInt16($Bytes, $optOff)
    # PE32+ (0x20B) export data directory is at +112; PE32 (0x10B) is at +96.
    $ddOff = if ($magic -eq 0x20B) { $optOff + 112 } elseif ($magic -eq 0x10B) { $optOff + 96 } else { return $names }
    if ($ddOff + 8 -gt $Bytes.Length) { return $names }
    $expRva = [System.BitConverter]::ToUInt32($Bytes, $ddOff)
    if ($expRva -eq 0) { return $names }
    $expOff = Convert-RVAToFileOffset $Bytes $peOff $expRva
    if ($expOff -lt 0 -or ($expOff + 40) -gt $Bytes.Length) { return $names }
    $numNames = [System.BitConverter]::ToUInt32($Bytes, $expOff + 24)
    $namesRva = [System.BitConverter]::ToUInt32($Bytes, $expOff + 32)
    $namesOff = Convert-RVAToFileOffset $Bytes $peOff $namesRva
    if ($namesOff -lt 0) { return $names }
    for ($i = 0; $i -lt $numNames; $i++) {
        $entryOff = $namesOff + ($i * 4)
        if ($entryOff + 4 -gt $Bytes.Length) { break }
        $strRva = [System.BitConverter]::ToUInt32($Bytes, $entryOff)
        $strOff = Convert-RVAToFileOffset $Bytes $peOff $strRva
        if ($strOff -lt 0) { continue }
        $end = $strOff
        while ($end -lt $Bytes.Length -and $Bytes[$end] -ne 0) { $end++ }
        $names.Add([System.Text.Encoding]::ASCII.GetString($Bytes, $strOff, $end - $strOff))
    }
    return $names
}

function Test-MsvcArm64LibsAvailable {
    $vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
    if (-not (Test-Path -LiteralPath $vswhere -PathType Leaf)) {
        return $false
    }
    $installs = & $vswhere -products * -requires Microsoft.VisualStudio.Component.VC.Tools.ARM64 -property installationPath 2>$null
    if ($LASTEXITCODE -ne 0 -or -not $installs) {
        return $false
    }
    foreach ($inst in $installs) {
        $msvcRoot = Join-Path $inst 'VC\Tools\MSVC'
        if (Test-Path -LiteralPath $msvcRoot) {
            $hit = Get-ChildItem -LiteralPath $msvcRoot -Filter 'libcmt.lib' -Recurse -ErrorAction SilentlyContinue |
                Where-Object { $_.FullName -match '\\lib\\arm64\\libcmt\.lib$' } |
                Select-Object -First 1
            if ($hit) { return $true }
        }
    }
    return $false
}

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    if (-not (Get-Command cargo -ErrorAction SilentlyContinue)) {
        throw 'cargo not found in PATH. Install Rust toolchain to build native companion libraries.'
    }

    $rustcInfo = rustc --version --verbose
    $hostLine = ($rustcInfo | Where-Object { $_ -match '^host:\s+' } | Select-Object -First 1)
    $hostTriple = ($hostLine -replace '^host:\s+', '').Trim()
    $isMsvcHost = $hostTriple -match '-msvc$'
    $installedTargets = rustup target list --installed

    if ($TargetOS -eq 'windows') {
        $outSuffix = if ($TargetArch -eq 'arm64') { '-arm64' } else { '' }
        if ($RustTarget) {
            $rustTarget = $RustTarget
        } elseif ($TargetArch -eq 'amd64') {
            $rustTarget = if ($isMsvcHost) { 'x86_64-pc-windows-msvc' } else { 'x86_64-pc-windows-gnullvm' }
        } else {
            if ($isMsvcHost) {
                $hasMsvcArm64Target = $installedTargets -contains 'aarch64-pc-windows-msvc'
                $hasGnuLlvmArm64Target = $installedTargets -contains 'aarch64-pc-windows-gnullvm'
                if ($hasMsvcArm64Target -and (Test-MsvcArm64LibsAvailable)) {
                    $rustTarget = 'aarch64-pc-windows-msvc'
                } elseif ($hasGnuLlvmArm64Target) {
                    Write-Host '==> ARM64 MSVC build tools not detected; using self-contained aarch64-pc-windows-gnullvm (rust-lld).'
                    $rustTarget = 'aarch64-pc-windows-gnullvm'
                } elseif ($hasMsvcArm64Target) {
                    # Let cargo attempt msvc (e.g. when ilammy/msvc-dev-cmd configured custom LIB paths via env).
                    $rustTarget = 'aarch64-pc-windows-msvc'
                } else {
                    throw "No Windows ARM64 Rust target installed. Run: rustup target add aarch64-pc-windows-gnullvm (recommended for CI) or aarch64-pc-windows-msvc (requires VS ARM64 C++ build tools)."
                }
            } else {
                $rustTarget = 'aarch64-pc-windows-gnullvm'
            }
        }
    } elseif ($TargetOS -eq 'darwin') {
        $rustTarget = if ($RustTarget) { $RustTarget } elseif ($TargetArch -eq 'arm64') { 'aarch64-apple-darwin' } else { 'x86_64-apple-darwin' }
    } else {
        $rustTarget = if ($RustTarget) { $RustTarget } elseif ($TargetArch -eq 'arm64') { 'aarch64-unknown-linux-gnu' } else { 'x86_64-unknown-linux-gnu' }
    }

    if ($installedTargets -notcontains $rustTarget) {
        throw "Rust target '$rustTarget' is not installed. Run: rustup target add $rustTarget"
    }

    $savedEnv = @{}
    if ($rustTarget -eq 'x86_64-pc-windows-gnullvm') {
        $allComps = rustup component list
        $installedComps = rustup component list --installed
        if ($installedComps -notcontains 'rust-mingw-x86_64-pc-windows-gnullvm') {
            if ($allComps -notcontains 'rust-mingw-x86_64-pc-windows-gnullvm') {
                throw "Component 'rust-mingw' for 'x86_64-pc-windows-gnullvm' is unavailable on host toolchain '$hostTriple'. Use 'x86_64-pc-windows-msvc' on MSVC hosts or switch to a '*-pc-windows-gnu' toolchain."
            }
            Write-Host '==> Installing rust-mingw for x86_64-pc-windows-gnullvm...'
            rustup component add rust-mingw --target x86_64-pc-windows-gnullvm
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        }
        $savedEnv['CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_LINKER'] = $env:CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_LINKER
        $savedEnv['CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_RUSTFLAGS'] = $env:CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_RUSTFLAGS
        $env:CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_LINKER = 'rust-lld'
        $env:CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_RUSTFLAGS = '-C link-self-contained=yes -C link-arg=--gc-sections -C link-arg=--icf=all'
    } elseif ($rustTarget -eq 'aarch64-pc-windows-gnullvm') {
        $allComps = rustup component list
        $installedComps = rustup component list --installed
        if ($installedComps -notcontains 'rust-mingw-aarch64-pc-windows-gnullvm') {
            if ($allComps -notcontains 'rust-mingw-aarch64-pc-windows-gnullvm') {
                throw "Component 'rust-mingw' for 'aarch64-pc-windows-gnullvm' is unavailable on host toolchain '$hostTriple'. Use 'aarch64-pc-windows-msvc' on MSVC hosts or switch to a '*-pc-windows-gnu' toolchain."
            }
            Write-Host '==> Installing rust-mingw for aarch64-pc-windows-gnullvm...'
            rustup component add rust-mingw --target aarch64-pc-windows-gnullvm
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        }
        $savedEnv['CARGO_TARGET_AARCH64_PC_WINDOWS_GNULLVM_LINKER'] = $env:CARGO_TARGET_AARCH64_PC_WINDOWS_GNULLVM_LINKER
        $savedEnv['CARGO_TARGET_AARCH64_PC_WINDOWS_GNULLVM_RUSTFLAGS'] = $env:CARGO_TARGET_AARCH64_PC_WINDOWS_GNULLVM_RUSTFLAGS
        $env:CARGO_TARGET_AARCH64_PC_WINDOWS_GNULLVM_LINKER = 'rust-lld'
        $env:CARGO_TARGET_AARCH64_PC_WINDOWS_GNULLVM_RUSTFLAGS = '-C link-self-contained=yes -C link-arg=--gc-sections -C link-arg=--icf=all'
    } elseif ($rustTarget -eq 'x86_64-pc-windows-msvc') {
        $savedEnv['CARGO_TARGET_X86_64_PC_WINDOWS_MSVC_RUSTFLAGS'] = $env:CARGO_TARGET_X86_64_PC_WINDOWS_MSVC_RUSTFLAGS
        $env:CARGO_TARGET_X86_64_PC_WINDOWS_MSVC_RUSTFLAGS = '-C target-feature=+crt-static -C link-arg=/OPT:REF -C link-arg=/OPT:ICF'
    } elseif ($rustTarget -eq 'aarch64-pc-windows-msvc') {
        $savedEnv['CARGO_TARGET_AARCH64_PC_WINDOWS_MSVC_RUSTFLAGS'] = $env:CARGO_TARGET_AARCH64_PC_WINDOWS_MSVC_RUSTFLAGS
        $env:CARGO_TARGET_AARCH64_PC_WINDOWS_MSVC_RUSTFLAGS = '-C target-feature=+crt-static -C link-arg=/OPT:REF -C link-arg=/OPT:ICF'
    }

    try {
        New-Item -ItemType Directory -Force -Path (Join-Path $repoRoot 'build') | Out-Null

        if ($TargetOS -eq 'windows') {
            $wantMachine = if ($TargetArch -eq 'arm64') { 0xAA64 } else { 0x8664 }
            $crates = @(
                @{
                    Name            = 'winraw'
                    CrateLib        = 'aicsiy_raw.dll'
                    OutLib          = "aicsiy-raw$outSuffix.dll"
                    MaxBytes        = 8MB
                    RequiredExports = @('aicsiy_raw_abi_version', 'aicsiy_raw_decode', 'aicsiy_raw_free', 'aicsiy_raw_open_file_v4', 'aicsiy_raw_demosaic_v4')
                }
                @{
                    Name            = 'winthumb'
                    CrateLib        = 'aicsiy_thumb.dll'
                    OutLib          = "aicsiy-thumb$outSuffix.dll"
                    MaxBytes        = 8MB
                    RequiredExports = @('DllGetClassObject', 'DllCanUnloadNow')
                }
            )
        } elseif ($TargetOS -eq 'darwin') {
            $crates = @(
                @{ Name = 'winraw'; CrateLib = 'libaicsiy_raw.dylib'; OutLib = 'libaicsiy_raw.dylib'; MaxBytes = 8MB; RequiredExports = @() }
            )
        } else {
            $crates = @(
                @{ Name = 'winraw'; CrateLib = 'libaicsiy_raw.so'; OutLib = 'libaicsiy_raw.so'; MaxBytes = 8MB; RequiredExports = @() }
            )
        }

        $isHostTarget = ($rustTarget -eq $hostTriple) -or ($TargetOS -eq 'windows' -and $TargetArch -eq 'amd64' -and $hostTriple -match '^x86_64-pc-windows-')

        foreach ($c in $crates) {
            $manifest = Join-Path $repoRoot "tools\$($c.Name)\Cargo.toml"
            if (-not (Test-Path -LiteralPath $manifest)) {
                throw "Missing $manifest"
            }
            if (-not $SkipTests -and $isHostTarget) {
                Write-Host "==> Testing tools/$($c.Name) ($rustTarget)..."
                cargo test --manifest-path $manifest --target $rustTarget --release -- --nocapture
                if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            }
            Write-Host "==> Building tools/$($c.Name) ($rustTarget)..."
            cargo build --manifest-path $manifest --target $rustTarget --release
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

            $srcLib = Join-Path $repoRoot "tools\$($c.Name)\target\$rustTarget\release\$($c.CrateLib)"
            $dstLib = Join-Path $repoRoot "build\$($c.OutLib)"
            if (-not (Test-Path -LiteralPath $srcLib)) {
                throw "Expected built library missing: $srcLib"
            }
            Copy-Item -LiteralPath $srcLib -Destination $dstLib -Force
            $size = (Get-Item -LiteralPath $dstLib).Length
            if ($size -gt $c.MaxBytes) {
                throw "$($c.OutLib) exceeds limit ($size bytes > $($c.MaxBytes))"
            }
            Write-Host ("    {0}: {1:N2} MiB ({2} bytes)" -f $c.OutLib, ($size / 1MB), $size)

            if ($TargetOS -eq 'windows') {
                $rawBytes = [System.IO.File]::ReadAllBytes($dstLib)
                $machine = Get-PEMachine $rawBytes $c.OutLib
                if ($machine -ne $wantMachine) {
                    throw ("{0} PE machine mismatch: got 0x{1:X4}, want 0x{2:X4} for windows/{3}" -f $c.OutLib, $machine, $wantMachine, $TargetArch)
                }
                if ($c.RequiredExports.Count -gt 0) {
                    $exports = Get-PEExportNames $rawBytes
                    foreach ($sym in $c.RequiredExports) {
                        if ($exports -notcontains $sym) {
                            throw "$($c.OutLib) is missing required export symbol: $sym"
                        }
                    }
                }

                # Verify no non-OS MinGW/MSVC runtime DLL dependencies crept into imports.
                $ascii = [System.Text.Encoding]::ASCII.GetString($rawBytes)
                foreach ($forbidden in @(
                    'libgcc_s_seh-1.dll', 'libgcc_s_dw2-1.dll', 'libgcc_s_sjlj-1.dll',
                    'libwinpthread-1.dll', 'libstdc++-6.dll',
                    'vcruntime140.dll', 'vcruntime140_1.dll', 'vcruntime140d.dll',
                    'msvcp140.dll', 'ucrtbased.dll'
                )) {
                    if ($ascii.IndexOf($forbidden, [System.StringComparison]::OrdinalIgnoreCase) -ge 0) {
                        throw "$($c.OutLib) unexpectedly references non-OS runtime DLL: $forbidden"
                    }
                }
            }
        }
    } finally {
        foreach ($kv in $savedEnv.GetEnumerator()) {
            if ($null -eq $kv.Value) {
                Remove-Item "Env:$($kv.Key)" -ErrorAction SilentlyContinue
            } else {
                Set-Item "Env:$($kv.Key)" $kv.Value
            }
        }
    }
} finally {
    Pop-Location
}
