[← aicsiy](../README.md) · [User Guide](GUIDE.md) · **Development** · [Performance](PERFORMANCE.md) · [Changelog](../CHANGELOG.md) | [简体中文](DEVELOPMENT.zh-CN.md)

# Architecture & Development Guide

[Tech Stack](#tech-stack) · [Pipeline](#rendering--decoding-pipeline) · [Repository Structure](#repository-structure) · [6 Precompiled Shaders](#six-precompiled-shaders--binary-slimming) · [Performance & Hardening](#performance-security--zero-cgo-multi-os-integration) · [Building & Testing](#building-testing--automation) · [Versioning](#versioning--changelog-workflow)

**aicsiy** builds in **pure Go (`CGO_ENABLED=0`)**. The stripped Windows x64 executable (`v1.5.3`) is **`21.31 MiB`** (`22,349,824 B`). It runs standalone and loads optional Rust libraries dynamically via `syscall` / `purego` / COM.

## Tech Stack

| Layer | Technologies | Role in `aicsiy` |
| :--- | :--- | :--- |
| **Core Language** | `Go 1.27.4` (`CGO_ENABLED=0`) | Single executable with `GOGC=75` and dynamic `GOMEMLIMIT` (`384 MiB` Normal / `224 MiB` Low Resource Mode, honoring user `GOMEMLIMIT` env). |
| **UI & Windowing** | [`egoist/mygo`](https://github.com/egoist/mygo), `go-text/typesetting` | Immediate-mode native GPU UI, multi-instance windows, CJK/EN HiDPI text shaping & OS dialogs. |
| **GPU & Shaders** | **6 precompiled `Kage` shaders**, `D3D11` / `Metal` / `OpenGL` | `present`, `hdr_present`, `grade`, `fluentAcrylic` (transient overlays only), `alphaGrid`, and `compareDiff`. |
| **OS Integration** | `ebitengine/purego`, Win32 `DWM` / `WIC` / `WCS` / `WinRT` COM | DWM Dark/Light rounded frames, single-pass oriented WIC SIMD streaming, `SHChangeNotifyRegister` zero-lock watching, `LCMapStringEx` sort keys, native WinRT OCR, CoreGraphics / X11·colord multi-OS ICC, cross-platform RAW loading & `System32` DLL hardening. |
| **Codec Pipeline** | `gav1d`, `h265`, `jxl`, `picsetgo`, `x/image`, pure-Go, optional `aicsiy-raw.dll` / `aicsiy-thumb.dll` | 37-extension viewing + 11-extension export (pure-Go lossy VP8 / lossless VP8L WebP, 16-bit HDR PNG & 10-bit HDR HEIC/AVIF/JXL, OpenEXR PIZ/B44/DWA, BigTIFF, PSD layer fallback, true lossless JPEG 8×8 DCT, ABI v4 multi-core true-RAW & streaming-Seek Explorer `IThumbnailProvider`). |
| **Color Science** | `internal/radiance`, `internal/imgmeta` | Windows WCS / macOS / Linux live multi-monitor ICC, ICC v4 `mAB`/`mBA`/`mpet`, ISO 18619 BPC, 33³ tetrahedral 3D LUT, GPU Display ICC 3D LUT, UltraHDR JPEG / Apple HDR HEIC / Gain-Map AVIF, Oklab palettes & zero-dep lossless EXIF read/write. |

## Rendering & Decoding Pipeline

```mermaid
flowchart LR
    Input["37 Image Formats / RAW (ABI v4) / HDR"] --> Decode["WIC Zero-Pool 24-bit & 8bpp Gray Strips / Pure-Go Codecs / On-Demand FitProxy + Async Tiles"]
    Decode --> Cache["Dynamic RingCache 192/96 MiB + Byte-Budgeted Lazy-LRU ThumbStore"]
    Cache --> Color["radiance ICC v4 / WCS·CoreGraphics·X11 / UltraHDR·Apple·AVIF Gain-Map"]
    Color --> Shaders["6 Precompiled Kage Shaders (present / hdr_present / grade / transient fluentAcrylic / Alpha / compareDiff)"]
    Shaders --> GPU["Direct3D 11 FP16 HDR / Metal / OpenGL Swap Chain"]
```

## Repository Structure

```text
aicsiy/
├── changelog/                 # Per-version & unreleased bilingual release notes (<version>/{en-US,zh-CN}.md)
├── cmd/aicsiy/                # Entry point, dynamic GOMEMLIMIT hook, DLL search-path hardening, sensitive temp cleanup, OnMinimize/OnHide/OnRestore/OnShow lifecycle hooks, CLI fast-open, named-pipe IPC, JumpList & PE .syso resources
├── docs/
│   ├── GUIDE.md               # English user manual, formats, HDR & 72 shortcuts
│   ├── GUIDE.zh-CN.md         # Simplified Chinese user manual
│   ├── DEVELOPMENT.md         # English architecture, 6 shaders, hardening, performance & build guide
│   ├── DEVELOPMENT.zh-CN.md   # Simplified Chinese architecture & development guide
│   ├── PERFORMANCE.md         # English desktop performance & visual benchmark report
│   ├── PERFORMANCE.zh-CN.md   # Simplified Chinese desktop performance & visual benchmark report
│   └── screenshots/           # 25 headless 1440×900 WebP screenshots
├── internal/
│   ├── app/                   # State machine (LowResourceMode, SetMemoryLimitHook, SetBackgroundPaused, folder-switch pageDims reset), async folder playlist (LCMapStringEx, ASCII-fast fuzzyMatch), filter syntax, Dual Compare, dir watcher (watcher.go, pause-aware fallback polling), settings & 72 shortcuts (O(1) ShortcutAliasesFor)
│   ├── archive/               # Read-only archive engine (built-in ZIP/TAR + 2-level nested.go + CJK encoding.go + 7z/NanaZip CLI + AES-256-GCM spill cache)
│   ├── cache/                 # Dynamic 192/96 MiB RingCache (PrimaryFitOnDemand, pre-decode neighbor eviction, Low-Res single primary lane, inline urgent upgrade, TrimToIdle, estBytesAvg reset), byte-budgeted lazy-LRU ThumbStore (ICC synced, extreme-format serialization), MetaStore (CancelInFlight), Oklab & RGB/Parade histograms
│   ├── decoder/               # 37-extension router, WIC zero-pool 24-bit & 8bpp gray strips, SWAR FitProxy/Thumb downsampling, RAW ABI v4 (Windows syscall + Unix purego), UltraHDR/Apple GainMap (gainmap.go), OpenEXR PIZ/B44/DWA (parallel upsample), PSD layer fallback, BigTIFF, async raster/SVG tiles & HDR/Lanczos-3 mipmaps (lazy alphaPremulLin14 LUT)
│   ├── editor/                # present/hdr_present/grade Kage shaders (8-band HSL, .cube LUT, Spot Heal, GPU Display ICC 3D LUT), 12-tool Annotate (incl. Spotlight), custom presets, EXIF frames/watermarks, pure-Go VP8/VP8L WebP, lossless JPEG DCT & in-place EXIF editing
│   ├── i18n/                  # Runtime 4-language catalog (zh-Hans, zh-Hant, en, ja)
│   ├── imgmeta/               # Zero-dependency EXIF, GPS/altitude, IPTC/XMP & RAW embedded preview parser
│   ├── platform/              # DLL hardening, SHChangeNotifyRegister (Windows) / kqueue (macOS) / inotify+epoll (Linux) watchers, LCMapStringEx sort keys, WCS/CoreGraphics/X11·colord ICC, WinRT/Vision/tesseract OCR, CUPS/DE wallpaper, Unix socket IPC, pure-Go QR, Recent, sensitive temp zero-wipe & official GitHub Releases updater
│   ├── radiance/              # CICP / PQ / HLG / OpenEXR / Gain-Map, ICC v4 mAB/mBA/mpet (icc_mpe.go) & 33³ tetrahedral 3D LUT
│   ├── ui/                    # Clean solid/Mica persistent chrome (0 frosted-glass draws) + transient Fluent 2 Acrylic overlays, single-row Gallery (edge-triggered trim, Filter/Sort popovers), compareDiff shader, Dual Compare (exitCompareCleanup), Dual-Page reading, split Eyedropper/Ruler, single-slot bottom notifications, Batch/EXIF/OCR·QR modals, 12-tool Annotate, zero-alloc history badge, idle/minimize reclamation & six-category Settings
│   └── wincom/                # Zero-CGO COM vtable helpers & absolute System32 DLL loader (wincom.DLL)
├── packaging/                 # Inno Setup installer (.iss), macOS Info.plist.tmpl & multi-file Winget manifests
├── patches/                   # mygo-hdr.patch (Windows D3D11 FP16 scRGB + 20s revert, macOS Metal & Linux OpenGL 16-bit/FP16 & HW linear sampling, SVG.ImageRegion, DropOnUploadEvictable, IDXGIDevice3::Trim(), embedded DXBC, WM_QUERYENDSESSION graceful shutdown & native-Hz pacing)
├── resources/                 # icon.png, icon.ico & embedded icon assets
├── scripts/                   # patch_mygo.go, gen_shaders.go, gen_screenshots.go, genicon.go, gen_compat_fixtures.go, build.ps1, build-native.ps1, package.ps1, package-macos.sh, write-notices.ps1, release-notes.ps1, test-installer.ps1
├── testdata/
│   ├── compat/                # Lightweight 37/37 extension compatibility, animated, HDR, archive & malformed fixtures
│   └── samples/               # 28 CC0 / Public Domain / BSD-3-Clause high-resolution test samples
└── tools/
    ├── winraw/                # Optional pure-Rust multi-core RAW native library (aicsiy-raw.dll / libaicsiy_raw.{dylib,so}, ABI v4, RCD + X-Trans Markesteijn + DNG GainMap/HueSatMap/ToneCurve)
    └── winthumb/              # Optional out-of-process Explorer IThumbnailProvider COM DLL (aicsiy-thumb.dll, streaming Read+Seek, DDS BC1–BC7/BC6H, RAW previews & conditional Win10/LTSC WebP/HEIC/AVIF/JXL registration)
```

## Six Precompiled Shaders & Binary Slimming

Under `-tags aicsiy_precompiled_shaders`, [`scripts/gen_shaders.go`](../scripts/gen_shaders.go) embeds **DEFLATE-compressed precompiled D3D11 DXBC bytecode (`55.5 KiB` / `56,806 B` total), HLSL, and uniform offset tables** for all **6** shaders (while `patches/mygo-hdr.patch` embeds the HDR scRGB resolve DXBC):

| Shader | Package | Role |
| :--- | :--- | :--- |
| **`present`** | `internal/editor` | Ultra-lean viewer shader (9-tap perceptual Catmull-Rom up / 16-tap linear-light Lanczos down with perceptual-sRGB soft-knee anti-ringing + optional GPU Display ICC 3D LUT) with zero Frame-1 stall |
| **`hdr_present`** | `internal/editor` | Lightweight FP16 scRGB shader for linear OpenEXR, CICP PQ/HLG, and UltraHDR JPEG / Apple HDR HEIC / Gain-Map AVIF (with live `DisplayHeadroom` & optional Display ICC LUT) |
| **`grade`** | `internal/editor` | 120Hz grading shader: 16 sliders (incl. Denoise & Film Grain), 256×1 Curve LUT, 8-band HSL, `.cube` 3D LUT, non-destructive Spot Heal, homography, split compare, separate shadow/highlight clip warnings & Display ICC 3D LUT |
| **`fluentAcrylic`** | `internal/ui` | True Windows 11 Fluent 2 Acrylic pass (Gaussian blur, saturation boost, Exclusion lift, W3C Luminosity blend, 1:1 micro-grain & directional specular rim) used strictly on **transient overlays** (menus, popovers, command palette, toasts & floating Pure Canvas HUD; suppressed by `ReduceTransparency`). Persistent docked chrome/filmstrip execute **`0`** frosted-glass draws (guarded by `TestZeroJumpDesktopAcrylic` in `internal/ui/glass_budget_test.go`) |
| **`alphaGrid`** | `internal/ui` | Resolution-independent Light / Dark checkerboard shader behind alpha images |
| **`compareDiff`** | `internal/ui` | Zero-extra-VRAM GPU pixel difference heatmap shader sampling both Compare slots directly with independent rotation/flip/crop transforms to output `\|A - B\| × Gain` thermal heatmaps or raw RGB diffs |

Windows release builds load all 6 D3D11 shaders directly from embedded DEFLATE-compressed DXBC with **`0` runtime `d3dcompiler_47.dll` loads** and cache DXBC validation once at construction for zero-allocation per-frame checks. Release scripts enforce the `31,457,280`-byte (`30 MiB`) cap before replacing binaries. [Benchmarks and pixel comparison results](PERFORMANCE.md)

The local `v1.5.3` Windows x64 portable ZIP contains `aicsiy.exe` (`22,349,824 B`), `aicsiy-raw.dll` (`6,471,168 B`) and `aicsiy-thumb.dll` (`4,873,216 B`). This build uses Rust's `x86_64-pc-windows-gnullvm` target. GitHub Actions uses MSVC, so DLL sizes may differ.

## Performance, Security & Zero-CGO Multi-OS Integration

| Subsystem | Design & Implementation | Key Mechanisms |
| :--- | :--- | :--- |
| **Go GC, `RingCache` & Low Resource Mode** | `GOGC=75`, dynamic `GOMEMLIMIT` (`384`/`224 MiB`) + `RingCache` (`192`/`96 MiB`, `PrimaryFitOnDemand`) | Large static SDR images (`>4.5MP`) open via viewport-sized `FitProxy` (`1920px` cap in Low Resource Mode; `1280px` transient cap during burst 1:1 flips) and upgrade to full-res `L0` on demand. `RingCache` pre-evicts doomed LRU neighbors before full-res/upgrade decodes, caps Low-Res concurrent primary decodes to `1` (`2` in Normal), re-checks `fullResRequested` before `FitOrFullDecode`, runs urgent upgrades inline without timer/slot handoff overhead, supports `TrimToIdle(keep, cancelUpgrade)`, and resets `estBytesAvg` on `Clear()`. `recordNavigation` keeps Normal single-step immediate (`0ms`), Low-Res single-step `120ms`, and bursts `150ms`. |
| **Byte-Budgeted `ThumbStore` & Extreme-Format Throttling** | `internal/cache/thumbs.go` + `internal/ui/root.go` | Atomic-tick lazy-LRU `ThumbStore` enforces both item and RGBA byte caps — Normal: `112/144/48` & `32/64/12 MiB` (default / gallery / hidden); Low Resource: `48/96/16` & `16/24/8 MiB` — with `maxWorkers <= 2` capped in Low Resource even if visible grid raises `maxItems >= 200`. Extreme-alloc formats (`.jxl`, `.psd`, `.exr`, `.kra`, RAW, archives) serialize to `1` concurrent worker even in Normal mode; `.avif`/`.heic`/`.heif`/`.jxr`/`.wdp`/`.hdp`/`.tif`/`.tiff`/`.dds`/`.webp`/`.png` stay parallel in Normal and serialize in Low Resource. |
| **Minimize, Idle & Workspace Reclamation** | `cmd/aicsiy/main.go` + `internal/ui/root.go` + `internal/app/state.go` | Native `OnMinimize`/`OnHide`/`OnRestore`/`OnShow` hooks pause the 5s `refreshDisplayColor` ticker and invoke `SetWindowHidden` → `State.SetBackgroundPaused(true)` (pauses `scheduleDateTakenScan` and stops local `DirWatcher` fallback polls / relaxes SMB polls to `30s` with immediate catch-up poll on restore), `MetaStore.CancelInFlight()`, and synchronous deep trim (`TrimToIdle`, Low-Res active 1:1 FitProxy demotion, loupe/pixel-inspector CPU buffers, preset/LUT/`compareGrader`, `histCache`/`paradeCache`/`histAsync`). Edge-triggered `wasGalleryOpen` trim reclaims stage memory on any Gallery open/close; `wantIdleTrim` (3.5s) / `wantGPUTrim` (mode exit) drain disposals and run `TrimGPU()` only when settled; `exitCompareCleanup` & `ReleaseResources()` prevent multi-window leaks. |
| **Decoder, UI & App Hotpaths** | `internal/decoder/`, `internal/app/`, `internal/ui/` | Zero-pool backward 4-pixel-unrolled `expandWIC24Rows` (packed-free `cbStride=stride`, per-strip cancel), direct `wicPix8bppGray` strip expansion (`copyWIC8GrayStripToRGBAOriented`, `o=1..8`), SWAR double-buffered `copyAndDownsampleWICFitRGBA` (`4 MiB` cap) and streaming-carry `copyAndDownsampleWICThumbStriped`, lazy 128 KiB `alphaPremulLin14` LUT + reciprocal tables in `halveSharpRGBAWithMode`, integer `*image.YCbCr` fast path in `MakePreview`, parallel `upsampleEXRPlane`, duplicate-`DecodeConfig` removal, O(1) precomputed `ShortcutAliasesFor`, ASCII-fast `FilterWithKind`/`fuzzyMatch` + `fastDisplayName`, and zero-alloc `historyEditCount()`. |
| **Material Budget (Zero Persistent Blur)** | `internal/ui/glass_budget_test.go` | Persistent Welcome/Inspect chrome and docked filmstrip use clean solid/native OS Mica surfaces with **`0` frosted-glass draws** (zero Fit/Zoom jumping). `fluentAcrylic` runs only on transient menus, popovers, command palette, toasts & floating Pure Canvas HUD (disabled under `ReduceTransparency`). |
| **RAW ABI v4 & Cross-Platform `purego`** | `tools/winraw` (`aicsiy-raw.dll` / `libaicsiy_raw.{dylib,so}`) | ABI v4 provides handle reuse (half-size & full-res share unpack), atomic cancellation (`-100`), L2-tiled AVX2 **RCD** & Fujifilm **X-Trans Markesteijn** (1/3-pass) demosaicing, DNG `OpcodeList2` GainMap lens shading, `ProfileHueSatMapData1/2`, `ProfileToneCurve`, Display P3 / Adobe RGB output & optional 5×5 YCbCr chroma denoise; loaded via zero-CGO `purego` on macOS and Linux |
| **`winthumb` Streaming & Conditional Registration** | `tools/winthumb` (`aicsiy-thumb.dll`) | `ComStreamReader` (`AgileReference<IStream>` + STA fallback) operates via on-demand `Read + Seek`, eliminating 64 MiB eager full-file buffering; adds pure-Rust DDS **BC1–BC7 / BC6H** decoders, 9-format **Camera RAW** embedded preview extraction, and conditional Win10/LTSC registration for `.webp`, `.heic`, `.avif`, and `.jxl` when OS/Store decoders are absent (with live COM/WIC stub probing, orphaned CLSID recovery, `IInitializeWithFile` & `AppContainer (RX)` ACL) |
| **Multi-OS Display ICC & GPU LUT** | `winicc_{windows,darwin,linux}.go` + `internal/radiance` | Windows **WCS** per-user/system-wide queries + `WM_DISPLAYCHANGE` watcher, macOS `purego` CoreGraphics, Linux `purego` X11 `_ICC_PROFILE` + `colord` fallback; full ICC v4 `mAB`/`mBA`/`mpet` float pipelines; on-demand GPU Display ICC 3D LUT (`SetDisplayICCLUT`) synced with `ThumbStore` ICC generations |
| **Zero-Lock Watching & Fast Sorting** | `SHChangeNotifyRegister` + `LCMapStringEx` + lazy-LRU `ThumbStore` | Zero-handle-lock Windows Shell push notifications on local fixed/RAM volumes (skipping UNC/SMB shares); `LCMapStringEx` precomputed binary sort keys turn `O(N log N)` Win32 syscalls into pure-Go `bytes.Compare`; atomic-tick lazy LRU in `ThumbStore`; isolated `IShellItemImageFactory` cloud-placeholder STA pool with per-directory circuit breaker (3 timeouts → 30s cooldown) |
| **macOS & Linux Local Patches** | `patches/mygo-hdr.patch` | Alongside Windows D3D11 FP16 HDR (20s cooldown revert to 8-bit SDR + TDR/sleep-wake/RDP recovery), `IDXGIDevice3::Trim()`, embedded DXBC, and `WM_QUERYENDSESSION`, adds macOS Metal & Linux OpenGL 16-bit UNORM/FP16 textures, GLSL/MSL hardware linear sampling, evictable texture sweeps, `SVG.ImageRegion`, and Linux `areaRenderer.Idle()` / `Trim()` |
| **Security Hardening & Official Updater** | `wincom.DLL` + `SetDefaultDllDirectories` + `sensitive_temp.go` + `update*.go` | All Windows system DLLs resolve via `wincom.DLL()` (absolute `System32` paths) plus startup `SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_SYSTEM32)` against CWE-427; updater exclusively uses direct official GitHub Releases HTTPS with strict SHA-256 verification (aborts on mismatch); edited exports replace via sibling temp files and scrub stale EXIF `IFD1` thumbnails; sensitive temp files and cold-start leftovers are zero-wiped before removal |

## Building, Testing & Automation

### Prerequisites & Builds

Requires **Go 1.27.4** (`CGO_ENABLED=0`) on Windows 10/11 x64 for full native support. *(Tip: `testdata/samples/` contains ~140 MiB of real high-resolution RAW/HDR test images; use `git clone --depth=1` for a faster checkout.)*

```powershell
# Windows Pure-Go Release Build (21.31 MiB, FP16 HDR & 6 Precompiled Shaders)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# Optional Windows x64 Rust extensions (aicsiy-raw.dll and aicsiy-thumb.dll)
powershell -ExecutionPolicy Bypass -File scripts/build-native.ps1 -TargetOS windows -TargetArch amd64

# Windows ARM64 binary + optional ARM64 extension DLLs (self-contained gnullvm or MSVC)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1 -TargetArch arm64
powershell -ExecutionPolicy Bypass -File scripts/build-native.ps1 -TargetOS windows -TargetArch arm64 -RustTarget aarch64-pc-windows-gnullvm -SkipTests

# Optional Unix pure-Rust RAW library (libaicsiy_raw.dylib / libaicsiy_raw.so)
pwsh -File scripts/build-native.ps1 -TargetOS darwin -TargetArch arm64 -SkipTests
pwsh -File scripts/build-native.ps1 -TargetOS linux -TargetArch amd64 -SkipTests

# Fast development run
go run ./scripts/patch_mygo.go | Out-Null
$env:CGO_ENABLED = "0"
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./cmd/aicsiy "testdata\samples\01_polar_lights_5k.jpg"
```

Use PowerShell 7 to cross-compile from any desktop host. Linux uses system GTK 3 and OpenGL, macOS uses Metal, and Windows uses D3D11, WIC, and installed RAW codecs. All three platforms support optional ABI v4 true-RAW development when the corresponding pure-Rust library (`aicsiy-raw.dll` / `libaicsiy_raw.dylib` / `libaicsiy_raw.so`) is placed beside the binary; otherwise macOS and Linux fall back to camera-embedded RAW previews.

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
# Regenerate all 6 precompiled shader tables or Windows PE icon resources
go run -modfile build/go.hdr.mod ./scripts/gen_shaders.go
go run ./scripts/genicon.go
```

[`scripts/gen_screenshots.go`](../scripts/gen_screenshots.go) captures 29 English and Chinese screenshots at `2560×1600`. Direct3D 11 renders 21 scenes offscreen, including both viewer themes with the Floating preset. MyGo's tester scrolls to Photo Appearance and Scroll Wheel and selects Floating and Pan for four additional screenshots; it also uses pointer and keyboard input to capture Pure Canvas navigation and the floating Inspector in both languages. The script creates a temporary CBZ from four sample images for the archive scene and removes it after capture.

```powershell
$out = "$env:TEMP\aicsiy-shots-raw"
go run ./scripts/patch_mygo.go | Out-Null
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./scripts/gen_screenshots.go -out $out
# For only the four Pure Canvas controls screenshots, add -pure-only.

# Convert to 1440x900 WebP (requires Python 3 + Pillow)
python -c "
import os
from PIL import Image
src_root = r'$out'
for rel in ['pure-canvas'] + [f'{l}/{n}' for l in ('en','zh') for n in ('viewer','viewer-light','compare','archive','inspector','quickedit','crop','annotate','gallery','settings','photo-appearance','scroll-wheel','pure-navigation','pure-inspector')]:
    sp = os.path.join(src_root, rel.replace('/', os.sep) + '.png')
    dp = os.path.join('docs', 'screenshots', rel.replace('/', os.sep) + '.webp')
    with Image.open(sp) as im:
        im.convert('RGB').resize((1440, 900), Image.Resampling.LANCZOS).save(dp, 'WEBP', quality=90, method=6)
"
```

### Release Packaging ([package.ps1](../scripts/package.ps1) & [release.yml](../.github/workflows/release.yml))

```powershell
$env:ISCC_PATH = 'C:\Program Files\Inno Setup 7\ISCC.exe'
./scripts/package.ps1 -RequireInstaller -RequireArm64
./scripts/test-installer.ps1
# Static validation without ISCC.exe (checks .iss directives, Winget parity, .syso COFF & PE headers)
./scripts/test-installer.ps1 -StaticOnly
```

In PowerShell on Windows x64, set `ISCC_PATH` to your Inno Setup 7 compiler or pass `-IsccPath` to both scripts. Packaging emits the **amd64 and arm64 installers first** in `build/SHA256SUMS.txt`, followed by both portable ZIPs, binaries, and `THIRD-PARTY-NOTICES.txt`. It verifies PE machine headers (`0x8664` / `0xAA64`), `ProductVersion`, and the 30 MiB cap, and writes synced versions/hashes into `build/winget/` (rejecting unresolved placeholders). Inno Setup 7.1.1 uses `SetupArchitecture=x64` (native ARM64EC `islzma-Arm64EC.dll` on Windows 11 ARM64) with `ArchitecturesAllowed=arm64` / `ArchitecturesInstallIn64BitMode=arm64` (`MinVersion=10.0.22000`) for the ARM64 installer and `x64compatible` (`MinVersion=10.0.17763`) for x64. Omit `-RequireInstaller` / `-RequireArm64` for portable or amd64-only local builds.

Run `./scripts/test-installer.ps1` in a Windows profile without an existing aicsiy installation or registration. It simulates a previous installation using the current binary and version `0.0.0`, upgrades silently, then checks the executable, extension DLLs, license files, 37 file associations, and uninstall cleanup.

Select **Actions → Release → Run workflow** on GitHub to download and verify Inno Setup 7.1.1 x64, cross-build Windows amd64 & ARM64 extension DLLs (`aarch64-pc-windows-msvc`), run Windows tests, package both installers & both portable ZIPs, and upload the `aicsiy-windows` artifact. Pushing a `v*` tag matching the application version also builds macOS (`arm64`/`amd64` `.dmg` + `.tar.gz` via [`scripts/package-macos.sh`](../scripts/package-macos.sh) and [`packaging/macos/Info.plist.tmpl`](../packaging/macos/Info.plist.tmpl) with all 37 image + 11 archive `CFBundleDocumentTypes`, `UTImportedTypeDeclarations`, `/Applications` symlink, and `libaicsiy_raw.dylib`) and Linux (`ubuntu-latest` `amd64` & `ubuntu-24.04-arm` `arm64` `.AppImage` via SHA-256-verified `appimagetool` 1.9.1 + `.tar.gz` with `libaicsiy_raw.so`), appends all desktop hashes to `SHA256SUMS.txt`, renders bilingual release notes via [`scripts/release-notes.ps1`](../scripts/release-notes.ps1), and publishes the GitHub Release (installers listed first).

### Versioning & Changelog Workflow

`aicsiy` uses a single root index ([`CHANGELOG.md`](../CHANGELOG.md)) pointing to per-version and unreleased files under `changelog/<version>/{en-US,zh-CN}.md`:

- **Everyday development**: Update [`changelog/unreleased/en-US.md`](../changelog/unreleased/en-US.md) and [`changelog/unreleased/zh-CN.md`](../changelog/unreleased/zh-CN.md) (`Added` / `Changed` / `Fixed` / `Performance & Maintenance`). Relative links inside those files resolve from their own directory (for example `../../docs/GUIDE.md`).
- **Preparing a release**:
  1. Finalize `changelog/unreleased/{en-US,zh-CN}.md` and archive them to `changelog/<version>/{en-US,zh-CN}.md` with top heading `# <version> - YYYY-MM-DD`.
  2. Insert the new version under `<!-- releases:start -->` in [`CHANGELOG.md`](../CHANGELOG.md), keep `[Unreleased]`, and reset `changelog/unreleased/{en-US,zh-CN}.md` to `# Unreleased`.
  3. Sync the version across [`internal/app/state.go`](../internal/app/state.go), [`mygo.json`](../mygo.json), [`packaging/winget/*.yaml`](../packaging/winget/aicsiy.aicsiy.yaml), and README changelog links, then run `go run ./scripts/genicon.go` and `./scripts/release-notes.ps1 -Version <version>` to verify the generated GitHub Release body before tagging `v<version>`.

---

[← User Guide](GUIDE.md) · [Back to README](../README.md) · [Performance & Verification →](PERFORMANCE.md)
