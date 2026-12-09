[← aicsiy](../README.md) · [User Guide](GUIDE.md) · **Development** · [简体中文](DEVELOPMENT.zh-CN.md)

# Architecture & Development Guide

**aicsiy** builds cleanly in **pure Go (`CGO_ENABLED=0`)** — zero GCC, MinGW, MSVC, CMake, or WebView2 runtime required — compiling into a single **15.10 MiB (`15,836,160 bytes`)** native GPU executable on Windows x64.

## Tech Stack

| Layer | Technologies | Role in `aicsiy` |
| :--- | :--- | :--- |
| **Core Language** | `Go 1.27+` (`CGO_ENABLED=0`) | Single **15.1 MiB** static binary, zero-CGO concurrency, tuned GC (`GOGC=200`, `GOMEMLIMIT=1.5GiB`). |
| **UI & Windowing** | [`egoist/mygo`](https://github.com/egoist/mygo), `go-text/typesetting` | Immediate-mode native GPU UI, multi-instance windows, CJK/EN HiDPI text shaping & OS dialogs. |
| **GPU & Shaders** | 6 precompiled `Kage` shaders, `D3D11` / `Metal` / `OpenGL` | `present`, `hdr_present`, `grade`, `stagePillGlass`, `dialFig2`, and `alphaGrid`. |
| **OS Integration** | `ebitengine/purego`, Win32 `DWM` / `WIC` COM | System Mica, persistent WIC SIMD decoding, full-sensor RAW, OLE drag-out, `StrCmpLogicalW`, Print & JumpList. |
| **Codec Pipeline** | `gav1d`, `h265`, `jxl`, `picsetgo`, `x/image`, pure-Go | 37-extension viewing + 11-extension export (incl. lossless VP8L WebP & 16-bit BT.2020/PQ HDR PNG). |
| **Color Science** | `internal/radiance`, `internal/imgmeta` | Multi-monitor ICC, CICP / PQ / HLG / OpenEXR / Gain-Map transforms, Oklab palettes & zero-dep EXIF/RAW. |

## Rendering & Decoding Pipeline

```mermaid
flowchart LR
    Input["37 Image Formats / RAW / HDR"] --> Decode["WIC 256-Row Pool / Pure-Go Codecs"]
    Decode --> Cache["RingCache 960 MiB + ThumbStore 320"]
    Cache --> Color["radiance ICC / PQ / HLG / Gain-Map"]
    Color --> Shaders["6 Precompiled Kage Shaders (present / hdr_present / grade / Glass / Dial / Alpha)"]
    Shaders --> GPU["Direct3D 11 Swap Chain (FP16 HDR or SDR)"]
```

## Repository Structure

```text
aicsiy/
├── cmd/aicsiy/                # Entry point, window lifecycle, CLI fast-open, named-pipe IPC & JumpList
├── docs/
│   ├── GUIDE.md               # English user manual, formats, HDR & 52 shortcuts
│   ├── GUIDE.zh-CN.md         # Simplified Chinese user manual
│   ├── DEVELOPMENT.md         # English architecture, shaders, performance & build guide
│   ├── DEVELOPMENT.zh-CN.md   # Simplified Chinese architecture & development guide
│   └── screenshots/           # 15 headless Direct3D 11 GPU 1440×900 WebP screenshots
├── internal/
│   ├── app/                   # State machine, async folder playlist (StrCmpLogicalW), settings & 52 shortcuts
│   ├── cache/                 # 960 MiB RingCache, asymmetric prefetch, 320-slot ThumbStore, Oklab & histograms
│   ├── decoder/               # 37-extension router, persistent WIC COM pool, progressive RAW, SVG & animated codecs
│   ├── editor/                # present/hdr_present/grade Kage shaders, 11-tool annotations, WYSIWYG export & VP8L
│   ├── i18n/                  # Runtime Simplified Chinese / English string catalog
│   ├── imgmeta/               # Zero-dependency EXIF, GPS, IPTC/XMP & RAW embedded preview parser
│   ├── platform/              # Win32 dialogs, OLE drag-out, Shell Print, Recycle Bin, HKCU associations, update check
│   ├── radiance/              # CICP / PQ / HLG / OpenEXR / Gain-Map math & multi-monitor Windows ICC
│   ├── ui/                    # Apple HIG Liquid Glass chrome, darkroom stage, Quick Edit, Dial, Annotate & Settings
│   └── wincom/                # Minimal CGO-free COM vtable helpers via purego / syscall
├── packaging/                 # Inno Setup installer (.iss) & multi-file Winget manifests
├── patches/                   # Lean mygo-hdr.patch (FP16 scRGB, GPU16 textures, DXBC cache & headless GPU flag)
├── resources/                 # icon.png, icon.ico & Windows PE .syso resources
├── scripts/                   # patch_mygo.go, gen_shaders.go, gen_screenshots.go, genicon.go, build.ps1, package.ps1
└── testdata/samples/          # 28 CC0 / Public Domain / BSD-3-Clause high-resolution test samples
```

## Six Precompiled Shaders & Binary Slimming

Under `-tags aicsiy_precompiled_shaders`, [`scripts/gen_shaders.go`](../scripts/gen_shaders.go) embeds **DEFLATE-compressed HLSL + uniform offset tables** for all 6 shaders:

| Shader | Package | Role |
| :--- | :--- | :--- |
| **`present`** | `internal/editor` | Ultra-lean viewer shader (9-tap Catmull-Rom down / 16-tap Lanczos-3 up) with zero Frame-1 stall |
| **`hdr_present`** | `internal/editor` | Lightweight FP16 scRGB shader for linear OpenEXR, CICP PQ/HLG, and Gain-Map HDR |
| **`grade`** | `internal/editor` | 120Hz grading shader: 14 sliders, 256×1 Curve LUT, 6-band HSL, homography, split compare & clip warnings |
| **`stagePillGlass`** | `internal/ui` | Apple HIG Liquid Glass capsule shader (`Clear` / `Frosted`) refracting `backdropSample` |
| **`dialFig2`** | `internal/ui` | Circular-dome Liquid Glass refraction bezel with caustics for the straighten & keystone dial |
| **`alphaGrid`** | `internal/ui` | Resolution-independent Light / Dark checkerboard shader behind alpha images |

[`patches/mygo-hdr.patch`](../patches/mygo-hdr.patch) + [`scripts/patch_mygo.go`](../scripts/patch_mygo.go) additionally DEFLATE-compress `mygo`'s internal D3D11 DXBC shaders. Combined with selective `-gcflags="all=-l"` (exempting hot decoder/editor/scene/gpu packages) and `-ldflags="-s -w -H=windowsgui -buildid= -funcalign=1 -X github.com/egoist/mygo.production=1"`, [`scripts/build.ps1`](../scripts/build.ps1) emits a **15.10 MiB (`15,836,160 bytes`)** static binary.

## Performance & Zero-CGO Windows Architecture

| Subsystem | Design & Budget | Target |
| :--- | :--- | :--- |
| **Go GC Tuning** | `GOGC=200`, `GOMEMLIMIT=1536 MiB` (`1.5 GiB`) | Cuts GC pauses across rapid photo bursts |
| **`RingCache` & Pre-Bake** | `960 MiB` (`DefaultMaxCacheBytes`), `[+1..+4, -1..-2]` prefetch, `320`-slot `ThumbStore`, Fit mipmaps | Deterministic eviction + `Asset.Close()` GPU release · **0 ms** main-thread `DisplayBitmap` |
| **`OpenPathsFast`** | Instant single-file prime + async folder hydration | **~0.05 ms** open in 10k-file directories |
| **WIC COM Pool** | Locked-thread COM workers + `sync.Pool` 256-row strips | **~48 ms** 5K JPEG (`3.1×` stdlib) · **~1 ms** thumbs |
| **Graded Histogram** | `GradeEvaluator` hoisted constants | **~0.5 ms** live 128-bin update at 120Hz |
| **Win32 & IPC** | DWM `System Mica`, hashed named pipes (`>64 KiB`), manual WinHTTP | Zero CGO; true `portable.txt` isolation |

## Building, Testing & Automation

### Prerequisites & Builds

Requires **Go 1.27+** (`CGO_ENABLED=0`) on Windows 10/11 x64 for Tier-1 features:

```powershell
# Windows Pure-Go Release Build (with FP16 HDR & Precompiled Shaders)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# Fast development run
go run ./scripts/patch_mygo.go | Out-Null
$env:CGO_ENABLED = "0"
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./cmd/aicsiy "testdata\samples\01_polar_lights_5k.jpg"
```

Zero-patch & experimental cross-platform builds:

```bash
CGO_ENABLED=0 go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy
```

### Static Checks & Test Suite (matches [CI](../.github/workflows/ci.yml))

```powershell
go run ./scripts/patch_mygo.go | Out-Null
$env:CGO_ENABLED = "0"
go vet -modfile build/go.hdr.mod ./...
go test -modfile build/go.hdr.mod -count=1 ./...
go test -modfile build/go.hdr.mod -tags aicsiy_hdrtest ./internal/editor
```

### Shaders, Icons & Headless GPU Screenshots

```powershell
# Regenerate precompiled shader tables or Windows PE icon resources
go run -modfile build/go.hdr.mod ./scripts/gen_shaders.go
go run ./scripts/genicon.go
```

[`scripts/gen_screenshots.go`](../scripts/gen_screenshots.go) renders all **15** bilingual `2560×1600` (2× HiDPI) screenshots **100% headlessly** on Direct3D 11 (`d3d11.NewFrames`) — zero visible windows, zero focus theft, zero cursor movement, zero `%APPDATA%` writes:

```powershell
$out = "$env:TEMP\aicsiy-shots-raw"
go run ./scripts/patch_mygo.go | Out-Null
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./scripts/gen_screenshots.go -out $out

# Convert to 1440x900 WebP (requires Python 3 + Pillow)
python -c "
import os
from PIL import Image
src_root = r'$out'
for rel in ['pure-canvas'] + [f'{l}/{n}' for l in ('en','zh') for n in ('viewer','inspector','quickedit','crop','annotate','gallery','settings')]:
    sp = os.path.join(src_root, rel.replace('/', os.sep) + '.png')
    dp = os.path.join('docs', 'screenshots', rel.replace('/', os.sep) + '.webp')
    with Image.open(sp) as im:
        im.convert('RGB').resize((1440, 900), Image.Resampling.LANCZOS).save(dp, 'WEBP', quality=90, method=6)
"
```

### Release Packaging ([package.ps1](../scripts/package.ps1) & [release.yml](../.github/workflows/release.yml))

```powershell
powershell -ExecutionPolicy Bypass -File scripts/package.ps1
```

Emits `aicsiy-v*-windows-amd64-portable.zip`, optional Inno Setup `setup.exe` ([aicsiy.iss](../packaging/aicsiy.iss)), `SHA256SUMS.txt`, and synced Winget manifests in `build/winget/`.

---

[← User Guide](GUIDE.md) · [Back to README](../README.md)
