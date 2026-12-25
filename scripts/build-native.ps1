param(
    [ValidateSet('amd64', 'arm64')]
    [string]$TargetArch = 'amd64',
    [switch]$SkipTests
)

$ErrorActionPreference = 'Stop'

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
try {
    if (-not (Get-Command cargo -ErrorAction SilentlyContinue)) {
        throw 'cargo not found in PATH. Install Rust toolchain to build companion DLLs.'
    }

    $rustcInfo = rustc --version --verbose
    $hostLine = ($rustcInfo | Where-Object { $_ -match '^host:\s+' } | Select-Object -First 1)
    $hostTriple = ($hostLine -replace '^host:\s+', '').Trim()
    $isMsvcHost = $hostTriple -match '-msvc$'

    if ($TargetArch -eq 'amd64') {
        if ($isMsvcHost) {
            $rustTarget = 'x86_64-pc-windows-msvc'
        } else {
            $rustTarget = 'x86_64-pc-windows-gnullvm'
        }
        $outSuffix = ''
    } else {
        if ($isMsvcHost) {
            $rustTarget = 'aarch64-pc-windows-msvc'
        } else {
            $rustTarget = 'aarch64-pc-windows-gnullvm'
        }
        $outSuffix = '-arm64'
    }

    $installedTargets = rustup target list --installed
    if ($installedTargets -notcontains $rustTarget) {
        throw "Rust target '$rustTarget' is not installed. Run: rustup target add $rustTarget"
    }

    $savedEnv = @{}
    if ($rustTarget -eq 'x86_64-pc-windows-gnullvm') {
        $installedComps = rustup component list --installed
        if ($installedComps -notcontains 'rust-mingw-x86_64-pc-windows-gnullvm') {
            Write-Host '==> Installing rust-mingw for x86_64-pc-windows-gnullvm...'
            rustup component add rust-mingw --target x86_64-pc-windows-gnullvm
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        }
        $savedEnv['CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_LINKER'] = $env:CARGO_TARGET_X86_PC_WINDOWS_GNULLVM_LINKER
        $savedEnv['CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_RUSTFLAGS'] = $env:CARGO_TARGET_X86_PC_WINDOWS_GNULLVM_RUSTFLAGS
        $env:CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_LINKER = 'rust-lld'
        $env:CARGO_TARGET_X86_64_PC_WINDOWS_GNULLVM_RUSTFLAGS = '-C link-self-contained=yes -C link-arg=--gc-sections -C link-arg=--icf=all'
    } elseif ($rustTarget -eq 'aarch64-pc-windows-gnullvm') {
        $installedComps = rustup component list --installed
        if ($installedComps -notcontains 'rust-mingw-aarch64-pc-windows-gnullvm') {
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

        $crates = @(
            @{ Name = 'winraw';   CrateDll = 'aicsiy_raw.dll';   OutDll = "aicsiy-raw$outSuffix.dll";   MaxBytes = 8MB }
            @{ Name = 'winthumb'; CrateDll = 'aicsiy_thumb.dll'; OutDll = "aicsiy-thumb$outSuffix.dll"; MaxBytes = 8MB }
        )

        foreach ($c in $crates) {
            $manifest = Join-Path $repoRoot "tools\$($c.Name)\Cargo.toml"
            if (-not (Test-Path -LiteralPath $manifest)) {
                throw "Missing $manifest"
            }
            if (-not $SkipTests -and $TargetArch -eq 'amd64') {
                Write-Host "==> Testing tools/$($c.Name) ($rustTarget)..."
                cargo test --manifest-path $manifest --target $rustTarget --release -- --nocapture
                if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            }
            Write-Host "==> Building tools/$($c.Name) ($rustTarget)..."
            cargo build --manifest-path $manifest --target $rustTarget --release
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

            $srcDll = Join-Path $repoRoot "tools\$($c.Name)\target\$rustTarget\release\$($c.CrateDll)"
            $dstDll = Join-Path $repoRoot "build\$($c.OutDll)"
            if (-not (Test-Path -LiteralPath $srcDll)) {
                throw "Expected built DLL missing: $srcDll"
            }
            Copy-Item -LiteralPath $srcDll -Destination $dstDll -Force
            $size = (Get-Item -LiteralPath $dstDll).Length
            if ($size -gt $c.MaxBytes) {
                throw "$($c.OutDll) exceeds limit ($size bytes > $($c.MaxBytes))"
            }
            Write-Host ("    {0}: {1:N2} MiB ({2} bytes)" -f $c.OutDll, ($size / 1MB), $size)

            # Verify no non-OS MinGW runtime DLL dependencies crept into imports.
            $ascii = [System.Text.Encoding]::ASCII.GetString([System.IO.File]::ReadAllBytes($dstDll))
            foreach ($forbidden in @('libgcc_s_seh-1.dll', 'libwinpthread-1.dll', 'libstdc++-6.dll', 'vcruntime140.dll')) {
                if ($ascii.IndexOf($forbidden, [System.StringComparison]::OrdinalIgnoreCase) -ge 0) {
                    throw "$($c.OutDll) unexpectedly references non-OS runtime DLL: $forbidden"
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
