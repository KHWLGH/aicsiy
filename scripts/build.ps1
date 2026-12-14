param(
    [ValidateSet('windows','darwin','linux')][string]$TargetOS = (go env GOOS),
    [ValidateSet('amd64','arm64')][string]$TargetArch = (go env GOARCH)
)

$ErrorActionPreference = 'Stop'
$oldOS, $oldArch, $oldCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
$stage = $null
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    $env:CGO_ENABLED = '0'
    New-Item -ItemType Directory -Force -Path build | Out-Null
    $tags = 'mygo_nowebview,mygo_noinspector,mygo_nodownload'
    $link = '-s -w -buildid= -X github.com/egoist/mygo.production=1'
    if ($env:MYGO_UPDATE_PUBLIC_KEY) {
        $feed = $env:MYGO_UPDATE_FEED
        if (!$feed) {
            $feed = "https://github.com/KHWLGH/aicsiy/releases/latest/download/update-$TargetOS-$TargetArch.json"
        }
        $link += " -X github.com/egoist/mygo.packageUpdateFeed=$feed -X github.com/egoist/mygo.packageUpdateKey=$($env:MYGO_UPDATE_PUBLIC_KEY)"
    }
    $modArgs = @()
    $name = "aicsiy-$TargetOS-$TargetArch"
    if ($TargetOS -eq 'windows') {
        $env:GOOS = go env GOHOSTOS
        $env:GOARCH = go env GOHOSTARCH
        $modFile = go run ./scripts/patch_mygo.go
        if ($LASTEXITCODE -ne 0 -or !$modFile) { throw 'Unable to prepare Windows renderer' }
        $modArgs = @('-modfile', $modFile.Trim())
        $tags += ',aicsiy_precompiled_shaders'
        $link += ' -H=windowsgui'
        $name += '.exe'
        if ($TargetArch -eq 'amd64') { $name = 'aicsiy.exe' }
    }
    $env:GOOS, $env:GOARCH = $TargetOS, $TargetArch
    $stage = Join-Path 'build' ("{0}-$name" -f [guid]::NewGuid())
    go build @modArgs -trimpath -buildvcs=false -tags $tags -ldflags $link -o $stage ./cmd/aicsiy
    if ($LASTEXITCODE -ne 0) { throw "Build failed for $TargetOS/$TargetArch" }
    $size = (Get-Item -LiteralPath $stage).Length
    if ($size -gt 30MB) { throw "$name is $size bytes (limit 31457280)" }
    Move-Item -LiteralPath $stage -Destination (Join-Path 'build' $name) -Force
    Write-Host ('{0}  {1} bytes  {2:N2} MiB' -f $name, $size, ($size / 1MB))
} finally {
    if ($stage -and (Test-Path -LiteralPath $stage)) { Remove-Item -LiteralPath $stage }
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCGO
    Pop-Location
}
