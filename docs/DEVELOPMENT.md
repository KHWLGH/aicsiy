[← aicsiy](../README.md) · [User Guide](GUIDE.md) · **Development** · [Performance](PERFORMANCE.md) · [Changelog](../CHANGELOG.md) | [简体中文](DEVELOPMENT.zh-CN.md)

# Architecture & Development Guide

[Tech Stack](#tech-stack) · [Pipeline](#rendering--decoding-pipeline) · [Repository Structure](#repository-structure) · [Precompiled Shaders](#five-precompiled-shaders--binary-slimming) · [Performance Design](#performance--zero-cgo-windows-architecture) · [Building & Testing](#building-testing--automation) · [Versioning](#versioning--changelog-workflow)

**aicsiy** builds in **pure Go (`CGO_ENABLED=0`)**. The standalone Windows x64 executable is about **17.11 MiB**.

## Tech Stack

| Layer | Technologies | Role in `aicsiy` |
| :--- | :--- | :--- |
| **Core Language** | `Go 1.27+` (`CGO_ENABLED=0`) | Single executable with `GOGC=100` and `GOMEMLIMIT=768 MiB`. |
| **UI & Windowing** | [`egoist/mygo`](https://github.com/egoist/mygo), `go-text/typesetting` | Immediate-mode native GPU UI, multi-instance windows, CJK/EN HiDPI text shaping & OS dialogs. |
| **GPU & Shaders** | 5 precompiled `Kage` shaders, `D3D11` / `Metal` / `OpenGL` | `present`, `hdr_present`, `grade`, `fluentAcrylic`, and `alphaGrid`. |
| **OS Integration** | `ebitengine/purego`, Win32 `DWM` / `WIC` COM | DWM Dark/Light rounded frames, single-pass oriented WIC SIMD streaming, full-sensor RAW, OLE drag-out, `StrCmpLogicalW`, Print & JumpList. |
| **Codec Pipeline** | `gav1d`, `h265`, `jxl`, `picsetgo`, `x/image`, pure-Go | 37-extension viewing + 11-extension export (incl. lossless VP8L WebP & 16-bit BT.2020/PQ HDR PNG). |
| **Color Science** | `internal/radiance`, `internal/imgmeta` | Multi-monitor ICC, CICP / PQ / HLG / OpenEXR / Gain-Map transforms, Oklab palettes & zero-dep EXIF/RAW. |

## Rendering & Decoding Pipeline

```mermaid
flowchart LR
    Input["37 Image Formats / RAW / HDR"] --> Decode["WIC Oriented Strip Streaming / Pure-Go Codecs"]
    Decode --> Cache["RingCache 384 MiB + ThumbStore 320"]
    Cache --> Color["radiance ICC / PQ / HLG / Gain-Map"]
    Color --> Shaders["5 Precompiled Kage Shaders (present / hdr_present / grade / Fluent Acrylic / Alpha)"]
    Shaders --> GPU["Direct3D 11 Swap Chain (FP16 HDR or SDR)"]
```

## Repository Structure

```text
aicsiy/
├── changelog/                 # Per-version & unreleased bilingual release notes (<version>/{en-US,zh-CN}.md)
├── cmd/aicsiy/                # Entry point, window lifecycle, CLI fast-open, named-pipe IPC, JumpList & PE .syso resources
├── docs/
│   ├── GUIDE.md               # English user manual, formats, HDR & 52 shortcuts
│   ├── GUIDE.zh-CN.md         # Simplified Chinese user manual
│   ├── DEVELOPMENT.md         # English architecture, shaders, performance & build guide
│   ├── DEVELOPMENT.zh-CN.md   # Simplified Chinese architecture & development guide
│   ├── PERFORMANCE.md         # English desktop performance & visual benchmark report
│   ├── PERFORMANCE.zh-CN.md   # Simplified Chinese desktop performance & visual benchmark report
│   └── screenshots/           # 19 headless Direct3D 11 GPU 1440×900 WebP screenshots
├── internal/
│   ├── app/                   # State machine, async folder playlist (StrCmpLogicalW), settings & 52 shortcuts
│   ├── archive/               # Read-only archive engine (built-in ZIP/TAR + 7z/NanaZip CLI + AES-256-GCM spill cache)
│   ├── cache/                 # 384 MiB RingCache, [+1..+2, -1] prefetch + in-flight reservation, single-copy 320-slot ThumbStore, Oklab & histograms
│   ├── decoder/               # 37-extension router, single-pass oriented WIC COM pool, progressive RAW, SVG & animated codecs
│   ├── editor/                # present/hdr_present/grade Kage shaders, 11-tool annotations, WYSIWYG export & VP8L
│   ├── i18n/                  # Runtime Simplified Chinese / English string catalog
│   ├── imgmeta/               # Zero-dependency EXIF, GPS, IPTC/XMP & RAW embedded preview parser
│   ├── platform/              # Named-pipe IPC, Shell Print/Wallpaper/Open With, HKCU/HKLM associations, ICC, crash logs & update check (dialogs/OLE drag/Recycle Bin via mygo)
│   ├── radiance/              # CICP / PQ / HLG / OpenEXR / Gain-Map math & multi-monitor Windows ICC
│   ├── ui/                    # Studio Darkroom Fluent 2 Acrylic chrome, stage, Quick Edit, Tick Wheel, Annotate & Settings
│   └── wincom/                # Minimal CGO-free COM vtable helpers via purego / syscall
├── packaging/                 # Inno Setup installer (.iss) & multi-file Winget manifests
├── patches/                   # Lean mygo-hdr.patch (FP16 scRGB + 20s revert, GPU16 textures, Dispose/DropOnUpload/GPUGeneration, native-Hz pacing, non-blocking resize, portable DXBC cache & headless GPU flag)
├── resources/                 # icon.png, icon.ico & embedded icon assets
├── scripts/                   # patch_mygo.go, gen_shaders.go, gen_screenshots.go, genicon.go, build.ps1, package.ps1, write-notices.ps1, release-notes.ps1, test-installer.ps1
└── testdata/samples/          # 28 CC0 / Public Domain / BSD-3-Clause high-resolution test samples
```

## Five Precompiled Shaders & Binary Slimming

Under `-tags aicsiy_precompiled_shaders`, [`scripts/gen_shaders.go`](../scripts/gen_shaders.go) embeds **DEFLATE-compressed HLSL + uniform offset tables** for all 5 shaders:

| Shader | Package | Role |
| :--- | :--- | :--- |
| **`present`** | `internal/editor` | Ultra-lean viewer shader (9-tap Catmull-Rom down / 16-tap Lanczos-3 up) with zero Frame-1 stall |
| **`hdr_present`** | `internal/editor` | Lightweight FP16 scRGB shader for linear OpenEXR, CICP PQ/HLG, and Gain-Map HDR |
| **`grade`** | `internal/editor` | 120Hz grading shader: 14 sliders, 256×1 Curve LUT, 6-band HSL, homography, split compare & clip warnings |
| **`fluentAcrylic`** | `internal/ui` | True Windows 11 Fluent 2 Acrylic pass (Gaussian blur, saturation boost, Exclusion lift, W3C Luminosity blend, 1:1 micro-grain & directional specular rim) |
| **`alphaGrid`** | `internal/ui` | Resolution-independent Light / Dark checkerboard shader behind alpha images |

Windows builds embed DEFLATE-compressed D3D11 bytecode and precompiled HLSL. Each target uses standard Go inlining. The release script checks the 31,457,280-byte limit before replacing the binary. [Benchmark and pixel comparison results](PERFORMANCE.md)

## Performance & Zero-CGO Windows Architecture

| Subsystem | Design & Budget | Target |
| :--- | :--- | :--- |
| **Go GC Tuning** | `GOGC=100`, `GOMEMLIMIT=768 MiB` | Cuts peak Go heap by **52–68%** across rapid 24MP photo bursts while keeping GC responsive |
| **`RingCache` & GPU Memory** | `384 MiB` (`DefaultMaxCacheBytes`), `[+1..+2, -1]` prefetch with in-flight byte reservation, hide/minimize/Gallery `TrimTo`, single-copy `320`-slot `ThumbStore`, prebuilt `≤256px` mipmaps | Immediate D3D11 `Dispose()` + `DropOnUpload()` (**0** leaked textures on close, `GPUGeneration()` device-reset recovery) · **0 ms** UI-thread `DisplayBitmap` zoom-out |
| **`OpenPathsFast`** | Instant single-file prime + async folder hydration | **~0.05 ms** open in 10k-file directories |
| **WIC COM Pool** | Locked-thread COM workers + single-pass `≤6 MiB` oriented strip streaming (fused EXIF `2..8` with 32×32 L1-tiled transpose) | **~96–98 ms** 24MP portrait JPEG (**-39% B/op**) · **~1 ms** thumbs |
| **UI, Histogram & Archive I/O** | Zero mouse-move `View()` rebuilds, virtualized Gallery (visible rows + 1-row overscan), dynamic bilinear gesture pass + 70ms HQ settle, async batched `FillPath` histogram, 256 KiB header-only ZIP EXIF & pooled `imgmeta` reader | **-99.2%** mouse-move CPU · **-70%** Gallery Frame-1 loads · **-97.8%** histogram ops · **34.5×** archive EXIF |
| **Win32 & IPC** | DWM Dark/Light frames, hashed named pipes (`>64 KiB`), manual WinHTTP | Zero CGO; true `portable.txt` isolation & SHA-256 verified updates |

## Building, Testing & Automation

### Prerequisites & Builds

Requires **Go 1.27+** (`CGO_ENABLED=0`) on Windows 10/11 x64 for Tier-1 features. *(Tip: `testdata/samples/` contains ~140 MiB of real high-resolution RAW/HDR test images; use `git clone --depth=1` for a faster checkout.)*

```powershell
# Windows Pure-Go Release Build (with FP16 HDR & Precompiled Shaders)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# Fast development run
go run ./scripts/patch_mygo.go | Out-Null
$env:CGO_ENABLED = "0"
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./cmd/aicsiy "testdata\samples\01_polar_lights_5k.jpg"
```

Use PowerShell 7 to cross-compile from any desktop host. Linux uses system GTK 3 and OpenGL, macOS uses Metal, and Windows uses D3D11, WIC and installed RAW codecs. macOS and Linux use camera-embedded RAW previews.

```powershell
pwsh -File scripts/build.ps1 -TargetOS darwin -TargetArch arm64
pwsh -File scripts/build.ps1 -TargetOS linux -TargetArch amd64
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

[`scripts/gen_screenshots.go`](../scripts/gen_screenshots.go) renders 19 bilingual `2560×1600` screenshots (Dark & Light themes) offscreen using Direct3D 11. It creates a temporary CBZ from four sample images for the archive scene and removes it after capture.

```powershell
$out = "$env:TEMP\aicsiy-shots-raw"
go run ./scripts/patch_mygo.go | Out-Null
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./scripts/gen_screenshots.go -out $out

# Convert to 1440x900 WebP (requires Python 3 + Pillow)
python -c "
import os
from PIL import Image
src_root = r'$out'
for rel in ['pure-canvas'] + [f'{l}/{n}' for l in ('en','zh') for n in ('viewer','viewer-light','archive','inspector','quickedit','crop','annotate','gallery','settings')]:
    sp = os.path.join(src_root, rel.replace('/', os.sep) + '.png')
    dp = os.path.join('docs', 'screenshots', rel.replace('/', os.sep) + '.webp')
    with Image.open(sp) as im:
        im.convert('RGB').resize((1440, 900), Image.Resampling.LANCZOS).save(dp, 'WEBP', quality=90, method=6)
"
```

### Release Packaging ([package.ps1](../scripts/package.ps1) & [release.yml](../.github/workflows/release.yml))

```powershell
$env:ISCC_PATH = 'C:\Program Files\Inno Setup 7\ISCC.exe'
./scripts/package.ps1 -RequireInstaller
./scripts/test-installer.ps1
```

In PowerShell on Windows x64, set `ISCC_PATH` to your Inno Setup 7 compiler or pass `-IsccPath` to both scripts. Packaging writes the portable ZIP, installer, third-party licenses and SHA-256 checksums to `build/`. It updates the version and installer hash in `build/winget/`. Omit `-RequireInstaller` to allow portable packaging when the compiler is unavailable.

Run the installer test in a Windows profile without an existing aicsiy installation or registration. It simulates a previous installation using the current binary and version `0.0.0`, upgrades silently, then checks the executable, license files, 37 file associations and uninstall cleanup.

Select **Actions → Release → Run workflow** on GitHub to download and verify Inno Setup 7.1.1 x64, run Windows x64 tests and upload the `aicsiy-windows-amd64` artifact. Pushing a `v*` tag matching the application version also builds the other platforms, renders bilingual release notes via [`scripts/release-notes.ps1`](../scripts/release-notes.ps1), and creates a GitHub Release.

### Versioning & Changelog Workflow

`aicsiy` uses a single root index ([`CHANGELOG.md`](../CHANGELOG.md)) pointing to per-version and unreleased files under `changelog/<version>/{en-US,zh-CN}.md`:

- **Everyday development**: Update [`changelog/unreleased/en-US.md`](../changelog/unreleased/en-US.md) and [`changelog/unreleased/zh-CN.md`](../changelog/unreleased/zh-CN.md) (`Added` / `Changed` / `Fixed` / `Performance & Maintenance`). Relative links inside those files resolve from their own directory (for example `../../docs/GUIDE.md`).
- **Preparing a release**:
  1. Finalize `changelog/unreleased/{en-US,zh-CN}.md` and archive them to `changelog/<version>/{en-US,zh-CN}.md` with top heading `# <version> - YYYY-MM-DD`.
  2. Insert the new version under `<!-- releases:start -->` in [`CHANGELOG.md`](../CHANGELOG.md), keep `[Unreleased]`, and reset `changelog/unreleased/{en-US,zh-CN}.md` to `# Unreleased`.
  3. Sync the version across [`internal/app/state.go`](../internal/app/state.go), [`mygo.json`](../mygo.json), [`packaging/winget/*.yaml`](../packaging/winget/aicsiy.aicsiy.yaml), and README changelog links, then run `go run ./scripts/genicon.go` and `./scripts/release-notes.ps1 -Version <version>` to verify the generated GitHub Release body before tagging `v<version>`.

---

[← User Guide](GUIDE.md) · [Back to README](../README.md) · [Performance & Verification →](PERFORMANCE.md)
