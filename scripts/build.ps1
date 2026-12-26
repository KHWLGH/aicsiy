param(
    [ValidateSet('windows','darwin','linux')][string]$TargetOS = (go env GOOS),
    [ValidateSet('amd64','arm64')][string]$TargetArch = (go env GOARCH)
)

$ErrorActionPreference = 'Stop'
$oldOS, $oldArch, $oldCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
$repoRoot = Split-Path -Parent $PSScriptRoot
$buildDir = Join-Path $repoRoot 'build'
$stage = $null
Push-Location $repoRoot
try {
    $env:CGO_ENABLED = '0'
    New-Item -ItemType Directory -Force -Path $buildDir | Out-Null
    $tags = 'mygo_nowebview,mygo_noinspector,mygo_nodownload'
    $link = '-s -w -buildid= -X github.com/egoist/mygo.production=1'
    $env:GOOS = go env GOHOSTOS
    $env:GOARCH = go env GOHOSTARCH
    $modFile = go run ./scripts/patch_mygo.go
    if ($LASTEXITCODE -ne 0 -or !$modFile) { throw "Unable to prepare patched renderer for $TargetOS/$TargetArch" }
    $modArgs = @('-modfile', $modFile.Trim())
    $name = "aicsiy-$TargetOS-$TargetArch"
    if ($TargetOS -eq 'windows') {
        $tags += ',aicsiy_precompiled_shaders'
        $link += ' -H=windowsgui'
        $name += '.exe'
        if ($TargetArch -eq 'amd64') { $name = 'aicsiy.exe' }
    }
    $env:GOOS, $env:GOARCH = $TargetOS, $TargetArch
    $stage = Join-Path $buildDir ("{0}-$name" -f [guid]::NewGuid())
    go build @modArgs -trimpath -buildvcs=false -tags $tags -ldflags $link -o $stage ./cmd/aicsiy
    if ($LASTEXITCODE -ne 0) { throw "Build failed for $TargetOS/$TargetArch" }
    $size = (Get-Item -LiteralPath $stage).Length
    if ($size -gt 30MB) { throw "$name is $size bytes (limit 31457280)" }
    if ($TargetOS -eq 'windows') {
        $bytes = [System.IO.File]::ReadAllBytes($stage)
        if ($bytes.Length -lt 0x40 -or $bytes[0] -ne 0x4D -or $bytes[1] -ne 0x5A) { throw "$name is not a valid PE executable" }
        $peOff = [System.BitConverter]::ToUInt32($bytes, 0x3C)
        if ($peOff -lt 0x40 -or ($peOff + 6) -gt $bytes.Length) { throw "$name has invalid PE header offset $peOff" }
        if ($bytes[$peOff] -ne 0x50 -or $bytes[$peOff+1] -ne 0x45 -or $bytes[$peOff+2] -ne 0 -or $bytes[$peOff+3] -ne 0) {
            throw "$name is missing PE signature"
        }
        $machine = [System.BitConverter]::ToUInt16($bytes, $peOff + 4)
        $wantMachine = if ($TargetArch -eq 'arm64') { 0xAA64 } else { 0x8664 }
        if ($machine -ne $wantMachine) {
            throw ("{0} PE machine mismatch: got 0x{1:X4}, want 0x{2:X4} for windows/{3}" -f $name, $machine, $wantMachine, $TargetArch)
        }
    }
    Move-Item -LiteralPath $stage -Destination (Join-Path $buildDir $name) -Force
    Write-Host ('{0}  {1} bytes  {2:N2} MiB' -f $name, $size, ($size / 1MB))
} finally {
    if ($stage -and (Test-Path -LiteralPath $stage)) { Remove-Item -LiteralPath $stage }
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCGO
    Pop-Location
}
