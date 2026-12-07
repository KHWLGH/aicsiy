$ErrorActionPreference = "Stop"
$env:CGO_ENABLED = "0"

New-Item -ItemType Directory -Force -Path "build" | Out-Null

$modFile = (go run ./scripts/patch_mygo.go).Trim()
if ($LASTEXITCODE -ne 0 -or !$modFile) { exit 1 }

go build `
  -modfile $modFile `
  -trimpath `
  -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" `
  -gcflags="all=-l" `
  -gcflags="aicsiy/internal/decoder=" `
  -gcflags="aicsiy/internal/editor=" `
  -gcflags="aicsiy/internal/cache=" `
  -gcflags="aicsiy/internal/imgmeta=" `
  -gcflags="aicsiy/internal/radiance=" `
  -gcflags="aicsiy/internal/app=" `
  -gcflags="aicsiy/internal/ui=" `
  -gcflags="github.com/gen2brain/gav1d/...=" `
  -gcflags="github.com/gen2brain/h265/...=" `
  -gcflags="github.com/gen2brain/jxl/...=" `
  -gcflags="github.com/egoist/mygo/ui=" `
  -gcflags="github.com/egoist/mygo/internal/scene=" `
  -gcflags="github.com/egoist/mygo/internal/layout=" `
  -gcflags="github.com/egoist/mygo/internal/raster=" `
  -gcflags="github.com/egoist/mygo/internal/gpu/...=" `
  -gcflags="image/...=" `
  -gcflags="golang.org/x/image/...=" `
  -ldflags="-s -w -H=windowsgui" `
  -o "build/aicsiy.exe" `
  ./cmd/aicsiy

if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$item = Get-Item "build/aicsiy.exe"
Write-Host ("Built {0} ({1:N2} MB / {2:N0} bytes)" -f $item.FullName, ($item.Length / 1MB), $item.Length)
