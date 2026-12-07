$ErrorActionPreference = "Stop"
$env:CGO_ENABLED = "0"

New-Item -ItemType Directory -Force -Path "build" | Out-Null

$modFile = (go run ./scripts/patch_mygo.go).Trim()
if ($LASTEXITCODE -ne 0 -or !$modFile) { exit 1 }

go build `
  -modfile $modFile `
  -trimpath `
  -buildvcs=false `
  -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload,aicsiy_precompiled_shaders" `
  -gcflags="all=-l" `
  -gcflags="aicsiy/internal/decoder=" `
  -gcflags="aicsiy/internal/editor=" `
  -gcflags="aicsiy/internal/radiance=" `
  -gcflags="github.com/egoist/mygo/internal/scene=" `
  -gcflags="github.com/egoist/mygo/internal/raster=" `
  -gcflags="github.com/egoist/mygo/internal/gpu/...=" `
  -ldflags="-s -w -H=windowsgui -buildid= -funcalign=1 -X github.com/egoist/mygo.production=1" `
  -o "build/aicsiy.exe" `
  ./cmd/aicsiy

if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$item = Get-Item "build/aicsiy.exe"
Write-Host ("Built {0} ({1:N2} MB / {2:N0} bytes)" -f $item.FullName, ($item.Length / 1MB), $item.Length)
