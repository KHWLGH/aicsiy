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
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    $noticesPath = Join-Path (Get-Location).Path 'build/THIRD-PARTY-NOTICES.txt'
    [System.IO.File]::WriteAllText($noticesPath, (($text -join "`n") + "`n"), $utf8NoBom)
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $previousOS, $previousArch, $previousCGO
    Pop-Location
}
