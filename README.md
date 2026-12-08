<div align="center">
  <img src="resources/icon.png" width="88" alt="aicsiy icon" />

  <h1>aicsiy</h1>

  <p>
    <strong>All I Can See Is You</strong> · <code>/ˈaɪ.siː/</code><br />
    A zero-occlusion darkroom image viewer &amp; 120Hz quick-edit workstation built in pure Go.
  </p>

  <p>
    <a href="https://github.com/KHWLGH/aicsiy/releases">
      <img src="https://img.shields.io/github/v/release/KHWLGH/aicsiy?include_prereleases&style=flat-square&logo=github&label=Release&color=0EA5E9" alt="GitHub Release" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy/stargazers">
      <img src="https://img.shields.io/github/stars/KHWLGH/aicsiy?style=flat-square&logo=github&label=Stars&color=F59E0B" alt="GitHub Stars" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy/commits/main">
      <img src="https://img.shields.io/github/last-commit/KHWLGH/aicsiy/main?style=flat-square&logo=git&logoColor=white&label=Last%20Commit&color=10B981" alt="GitHub Last Commit" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy/issues">
      <img src="https://img.shields.io/github/issues/KHWLGH/aicsiy?style=flat-square&logo=github&label=Issues&color=6366F1" alt="GitHub Issues" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy">
      <img src="https://img.shields.io/github/repo-size/KHWLGH/aicsiy?style=flat-square&label=Repo%20Size&color=475569" alt="GitHub Repo Size" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy/blob/main/LICENSE">
      <img src="https://img.shields.io/github/license/KHWLGH/aicsiy?style=flat-square&label=License&color=334155" alt="GitHub License" />
    </a>
  </p>

  <p>
    <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a> · <a href="CHANGELOG.md">Changelog / 更新日志</a>
  </p>

  <p>
    <a href="#interface-showcase">Showcase</a> ·
    <a href="#core-capabilities">Capabilities</a> ·
    <a href="#tech-stack">Tech Stack</a> ·
    <a href="#supported-formats">Formats</a> ·
    <a href="#performance-architecture">Performance</a> ·
    <a href="#keyboard-shortcuts">Shortcuts</a> ·
    <a href="#build--test">Build &amp; Test</a> ·
    <a href="#project-structure">Structure</a>
  </p>
</div>

---

## Overview

Inspired by r-906's *"あなたしか見えないの" (All I Can See Is You)*, **aicsiy** puts the photograph first—zero cluttered toolbars, zero Electron/WebView bloat, and zero C/C++ toolchains. Built on [`egoist/mygo`](https://github.com/egoist/mygo) with custom Kage GPU shaders, it compiles into a single **~20 MB** pure-Go binary delivering native **Windows 11 System Mica**, **Liquid Glass** optics, **full-sensor camera RAW**, **native FP16 HDR**, and **120Hz** editing.

> **Highlights at a glance**
> - **Single ~20 MB Binary**: Pure Go (`CGO_ENABLED=0`) with zero external DLLs or runtime dependencies, plus true **Portable Mode** (`portable.txt`).
> - **37 Supported Extensions**: Standard rasters, animated GIF/APNG/WebP, tiled SVG, Photoshop PSD, AVIF / HEIC / JXL, OpenEXR HDR, `.cur` / `.dib`, and 9 camera RAW formats.
> - **120Hz GPU Pipeline**: Real-time color grading, monotone cubic curves, 6-band HSL, split-curtain compare, 11-tool annotations, and safe non-destructive / atomic export.
> - **Daily-Driver Ergonomics**: Zero-occlusion Pure Canvas, Fit-Width long-image reading, Explorer-exact Pinyin sorting, OLE drag-out, OneDrive cloud-safe browsing, and Windows Default Apps & Shell Print integration.

---

## Interface Showcase

<p align="center">
  <img src="docs/screenshots/en/viewer.webp" alt="aicsiy Darkroom Viewer with Ambient Glow and Liquid Glass" width="100%" />
  <br />
  <sub><strong>Darkroom Viewer &amp; Liquid Glass</strong> — Ambient Glow aura extracted from the active photo, floating Liquid Glass capsules, bottom filmstrip, and quick action bar.</sub>
</p>

<p align="center">
  <img src="docs/screenshots/pure-canvas.webp" alt="aicsiy Pure Canvas Mode" width="100%" />
  <br />
  <sub><strong>Pure Canvas Mode (<code>Tab</code>)</strong> — Hides all floating toolbars, filmstrip, and window chrome so the photograph fills the stage edge-to-edge with zero occlusion—<em>All I Can See Is You</em> (move cursor to the bottom edge to reveal the exit pill).</sub>
</p>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/en/inspector.webp" alt="Pro Inspector and Camera RAW" width="100%" />
      <br />
      <strong>Pro Inspector &amp; Full-Sensor RAW (<code>I</code>)</strong><br />
      <sub>128-bin RGB/Luma histogram, Oklab 5-swatch palette, 3×2 Bento specs, and full EXIF on full-sensor Canon CR2 RAW.</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/en/quickedit.webp" alt="120Hz Quick Edit and Split Compare" width="100%" />
      <br />
      <strong>120Hz Quick Edit &amp; Split Compare (<code>E</code>)</strong><br />
      <sub>Live GPU grading sliders, intensity-adjustable film presets, Tone Curves, 6-Band HSL, and interactive curtain compare.</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/en/crop.webp" alt="Crop and Liquid Glass Straighten Dial" width="100%" />
      <br />
      <strong>Straighten Dial &amp; Framing (<code>C</code>)</strong><br />
      <sub>Centerline Liquid Glass arc straighten dial, Straighten Ruler, 3D perspective keystone, multi-aspect crop, and composition grids.</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/en/annotate.webp" alt="11-Tool Annotate Workspace" width="100%" />
      <br />
      <strong>11-Tool Annotate Workspace (<code>A</code>)</strong><br />
      <sub>Zoomable canvas with arrows, shapes, step counters, CJK/EN system-font text, 3×3 mosaic, dual-mode eraser, and reorderable layers.</sub>
    </td>
  </tr>
</table>

<details>
  <summary><strong>More Screenshot: Settings Center &amp; Liquid Glass Appearance (<code>Ctrl+,</code>)</strong></summary>
  <br />
  <p align="center">
    <img src="docs/screenshots/en/settings.webp" alt="Settings Center and Appearance" width="90%" />
    <br />
    <sub>Live EN/ZH localization, Clear/Frosted Liquid Glass material style, continuous tint slider, accessibility toggles, and 3 darkroom backdrops.</sub>
  </p>
</details>

---

## Core Capabilities

| Pillar | What You Get |
| :--- | :--- |
| **Darkroom & Liquid Glass** | Three backdrops (`System Mica` on Windows 11 22H2+ / desktop tinting, `Ambient Glow` with Oklab photo aura & calm studio welcome, `Studio Matte`), GPU Liquid Glass (`Clear` / `Frosted`, continuous tint, live `Reduce Transparency`, `Increase Contrast`), true zero-occlusion Pure Canvas (`Tab`), Fit-Width reading (`2`), Lock Zoom/Pan (`L`), Light/Dark alpha grid (`Shift+G`), OLE drag-out, and multi-instance windows (`Ctrl+N`) with configurable open behavior. |
| **37 Extensions · RAW · HDR** | Pure-Go (`CGO_ENABLED=0`) decoding across 37 image extensions including Photoshop PSD, AVIF, HEIC, JXL, OpenEXR (`displayWindow`-aware), streaming animated WebP/GIF/APNG, async tiled SVG, `.cur`/`.dib`, and 9 camera RAWs; `<10ms` RAW preview upgrading seamlessly in-place to full-sensor WIC RAW; full ICC + SDR CICP Display P3/BT.2020 management, native Windows FP16 scRGB HDR display & 16-bit BT.2020/PQ PNG export. |
| **120Hz Quick Edit (`E`)** | Centerline Liquid Glass straighten dial, Straighten Ruler, 3D perspective keystone, crop, flip & output Resize (with Undo); 14 live GPU sliders, monotone cubic Tone Curves, 6-Band HSL mixer, 7 intensity-adjustable film presets, recipe copy/paste, clipping warning (`J`), split-curtain & hold-`\` compare, plus safe Save As / atomic overwrite modal with per-save format, quality, alpha matte & privacy EXIF stripping. |
| **11-Tool Annotate (`A`)** | Dedicated zoomable annotation workspace with Select, Arrow, Line, Rect, Ellipse, Pen, Highlighter, Step Counter, searchable CJK/EN System Font Text, 3×3 multi-shape/mode Mosaic, 120Hz auto-hiding dual-mode Eraser, continuous Brush/Eraser sizing, and drag-reorderable layers. |
| **Pro Inspector (`I`)** | Live 128-bin RGB/Luma column histogram (updates at 120Hz while grading), Oklab K-Means++ 5-swatch palette, and click-to-copy 3×2 Bento spec & full camera EXIF cards (lens, exposure, 35mm equiv, WB, metering, GPS, VRAM estimate). |

---

## Tech Stack

<p>
  <strong>Language &amp; Runtime</strong><br />
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27+" />
  <img src="https://img.shields.io/badge/Pure%20Go-CGO__ENABLED%3D0-0284C7?style=flat-square&logo=go&logoColor=white" alt="Pure Go" />
  <img src="https://img.shields.io/badge/FFI-ebitengine%2Fpurego-0F766E?style=flat-square&logo=github&logoColor=white" alt="purego" />
</p>

<p>
  <strong>UI Framework &amp; GPU Rendering</strong><br />
  <a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/UI%20Framework-egoist%2Fmygo%20v0.10-0EA5E9?style=flat-square&logo=github&logoColor=white" alt="egoist/mygo" /></a>
  <img src="https://img.shields.io/badge/Shaders-Kage%20GPU-7C3AED?style=flat-square" alt="Kage GPU Shaders" />
  <img src="https://img.shields.io/badge/Windows%20GPU-Direct3D%2011%20%C2%B7%20FP16%20HDR-1E293B?style=flat-square" alt="Direct3D 11" />
  <img src="https://img.shields.io/badge/macOS%20GPU-Metal-1E293B?style=flat-square&logo=apple&logoColor=white" alt="Metal" />
  <img src="https://img.shields.io/badge/Linux%20GPU-OpenGL-1E293B?style=flat-square&logo=opengl&logoColor=white" alt="OpenGL" />
  <img src="https://img.shields.io/badge/Typography-go--text%2Ftypesetting-475569?style=flat-square" alt="go-text/typesetting" />
</p>

<p>
  <strong>Native OS Interop &amp; Pure-Go Codec Stack</strong><br />
  <img src="https://img.shields.io/badge/Windows%20Native-DWM%20System%20Mica%20%C2%B7%20WIC%20COM-0369A1?style=flat-square" alt="Windows DWM and WIC" />
  <img src="https://img.shields.io/badge/AVIF-gav1d-0D9488?style=flat-square" alt="gav1d" />
  <img src="https://img.shields.io/badge/HEIC%2FHEIF-h265-0D9488?style=flat-square" alt="h265" />
  <img src="https://img.shields.io/badge/JPEG%20XL-jxl-0D9488?style=flat-square" alt="jxl" />
  <img src="https://img.shields.io/badge/DDS%2FJXR%2FKRA%2FQOI%2FTGA-picsetgo-0D9488?style=flat-square" alt="picsetgo" />
  <img src="https://img.shields.io/badge/Raster-golang.org%2Fx%2Fimage-00ADD8?style=flat-square&logo=go&logoColor=white" alt="x/image" />
</p>

| Layer | Technologies | Role in `aicsiy` |
| :--- | :--- | :--- |
| **Core Language** | `Go 1.27+` (`CGO_ENABLED=0`) | Zero-CGO single static binary, lock-free concurrency, low-pause GC tuning (`GOGC=200`, `GOMEMLIMIT=1.5GiB`). |
| **UI & Windowing** | [`egoist/mygo`](https://github.com/egoist/mygo), `go-text/typesetting` | Immediate-mode native GPU UI layout, multi-instance windows, HiDPI CJK/EN text shaping, native file dialogs & clipboard. |
| **GPU & Shaders** | `Kage` (`grade.kage`, Liquid Glass), `Direct3D 11` / `Metal` / `OpenGL` | 120Hz real-time optical refraction, color grading, curves, 6-band HSL, clipping overlay, and FP16 scRGB HDR swap chain. |
| **OS Integration** | `ebitengine/purego`, Win32 `DWM` / `WIC` COM vtables | Zero-CGO native Windows 11 System Mica, persistent WIC SIMD decoding, full-sensor camera RAW, OLE drag-out, Explorer `StrCmpLogicalW` sorting, JumpList, Shell Print & Default Apps. |
| **Codec Pipeline** | `gav1d`, `h265`, `jxl`, `picsetgo`, `golang.org/x/image`, custom pure-Go | 37-extension native decoding including Photoshop PSD, AVIF, HEIC, JPEG XL, OpenEXR, async tiled SVG, streaming animated WebP, APNG, DDS, TGA, QOI, KRA, CUR/DIB, and 9 RAWs. |
| **Color Science** | Custom `internal/radiance` & `internal/imgmeta` | CICP / PQ / HLG / linear OpenEXR / ISO 21496-1 Gain-Map processing, Oklab K-Means++ palette extraction, and zero-dep EXIF/RAW parsing. |

---

## Supported Formats

All **37 image extensions** are verified by automated regression tests against the CC0/open-licensed high-resolution corpus in [`testdata/samples/`](testdata/samples/README.md).

| Category | Formats | Notes |
| :--- | :--- | :--- |
| **Standard Raster** | `JPEG` (`.jpg/.jpeg/.jpe/.jfif`), `PNG`, `WebP`, `BMP` (`.bmp/.dib`), `TIFF` (`.tif/.tiff`), `ICO`, `CUR` | Native Windows WIC SIMD strip acceleration for SDR rasters with automatic pure-Go fallback; multi-page TIFF/ICO navigation & page export. |
| **Animated & Vector** | `GIF`, `APNG`, `Animated WebP`, `SVG` | Streaming O(1)-RAM animated WebP + pixel-bomb guarded GIF/APNG playback with loop-count & frame stepping; async zoom-invariant tiled SVG rendering. |
| **Next-Gen & Pro** | `Photoshop PSD`, `AVIF`, `HEIC`, `HEIF`, `JPEG XL (JXL)`, `OpenEXR`, `JPEG XR (JXR/.wdp/.hdp)`, `DDS`, `TGA`, `QOI`, `Krita (KRA)` | Full ICC / CMYK / Grayscale / SDR CICP color management; `displayWindow`-accurate OpenEXR; native WIC acceleration for 8-bit SDR `HEIC / JXR` and pure-Go `gav1d` / `h265` / `jxl` for 10/12-bit & HDR. |
| **Native HDR** | Linear `EXR`, CICP `PQ / HLG` (`PNG / HEIC / AVIF / JXL`), ISO 21496-1 `Gain-Map AVIF` | Direct GPU shader decoding on FP16 scRGB swap chain (Windows HDR); automatic tone mapping on SDR displays. |
| **Camera RAW (9)** | `CR2`, `CR3`, `NEF`, `ARW`, `DNG`, `RAF`, `ORF`, `RW2`, `PEF` | Instant `<10ms` embedded preview upgrading seamlessly in-place to full-sensor development via Windows `Microsoft Raw Image Decoder` / WIC. |

---

## Performance Architecture

Every millisecond between double-clicking a photo and pixels-on-screen is engineered for zero perceived latency—strictly in pure Go:

| Stage | Engineering Mechanism | Performance Target / Result |
| :--- | :--- | :--- |
| **Cold Start** | Concurrent precompilation of Frame-1 shaders (`stagePill` + `grade.kage`) with `.dxbc` disk cache; 0ms direct hardware texture fallback while warming. | Zero Frame-1 stall |
| **Huge-Folder Open** | `OpenPathsFast` decodes the target photo immediately while scanning & naturally sorting sibling directory files asynchronously. | **~0.05ms** prime in 10k-file folders |
| **High-Res Decode** | Persistent locked-thread WIC COM pool reusing `IWICImagingFactory` + L3-friendly `sync.Pool` 256-row strip buffers & bounds-check-free parallel unpacking. | **~48ms** for 5K JPEG (`5278×3519`, `3.1×` stdlib); **~1ms** thumbnails |
| **Photo Switching** | Asymmetric directional prefetch (`[0, +1, +2, -1, +3, +4, -2]`), background Fit mipmaps (`≤1280px`), 0ms cached-thumb bridging & `<90ms` quiet spinner suppression. | **0ms** main-thread `DisplayBitmap` & zero flash |
| **120Hz Grading** | `GradeEvaluator` hoists recipe constants & color matrices out of pixel loops; parallelized EXR & WYSIWYG CPU export. | **~0.5ms** live 128-bin graded histogram per frame |

---

## Keyboard Shortcuts

All shortcuts can be inspected or customized in **Settings → Shortcuts (`Ctrl+,`)**.

| Category | Shortcut | Action |
| :--- | :--- | :--- |
| **Navigation & Zoom** | `←` / `→`, `PgUp` / `PgDn`, Mouse Side Buttons, Two-Finger Swipe | Previous / next / first / last image (preserves per-image edits) |
| | `Wheel` / `Pinch` / `Double-Click` | Cursor-anchored stepless zoom / toggle `Fit ↔ 1:1` (vertical scroll in Fit Width) |
| | `0` / `1` / `2` / `L` / `+` / `-` / `Z` | Fit stage / 1:1 / Fit Width (long image) / Lock Zoom & Pan / Zoom / Pixel zoom |
| **View & Windows** | `Tab` / `F11` (`Esc` exits) / `P` / `Shift+G` | Pure Canvas / Fullscreen / Pin always on top / Light-Dark transparency grid |
| | `I` / `T` / `G` / `B` | Toggle Inspector / Filmstrip / Gallery Grid / Cycle darkroom backdrop |
| | `Ctrl+N` / `Ctrl+W` / `Ctrl+K` / `Ctrl+,` | New window / Close window / Command Palette / Settings (incl. manual Update Check) |
| **Quick Edit & Annotate** | `E` / `C` / `A` / `Esc` | Toggle Quick Edit / Crop tab / Annotate workspace / Back one level |
| | `R` / `Shift+R` / `X` / `O` | Rotate 90° CW / CCW / Swap crop aspect / Cycle crop grid |
| | Hold `\` / `J` / `[` `]` | Hold to compare Original / Clipping warning / Brush & Eraser size |
| | `Ctrl+Shift+C` / `Ctrl+Shift+V` | Copy / paste color grading recipe across images |
| **File & Clipboard** | `Ctrl+O` / `Ctrl+Shift+O` / `Ctrl+V` / `F2` | Open image / Open in new window / Paste image or file / Rename file |
| | `Ctrl+C` / `Ctrl+S` / `Ctrl+Shift+S` | Copy edited image / Save modal (Save As primary) / Atomic overwrite original |
| | `Ctrl+Z` / `Ctrl+Y` / `Delete` / `Shift+Delete` | Undo / Redo / Move to Recycle Bin / Permanent delete (with confirmation) |

---

## Build & Test

### Prerequisites & Platform Support
- **Go 1.27+** (`CGO_ENABLED=0` — no GCC, MinGW, MSVC, or CMake required)
- **Windows 10/11 (Primary Tier-1 Platform)**: Full D3D11 + FP16 HDR, Windows 11 22H2+ DWM System Mica, WIC RAW/HEIC/JXR acceleration, OLE drag-out, Shell Print, Default Apps, and Inno Setup / Winget / Portable ZIP packaging.
- **macOS / Linux (Experimental Pure-Go Builds)**: Compile cleanly without CGO for core viewing, color grading, and annotations; Windows-specific shell commands (Wallpaper, Print, Open With, Default Apps) are hidden automatically.

### 1. Windows Pure-Go Release & Packaging (with Native FP16 HDR)

```powershell
# Applies patches/mygo-hdr.patch into OS module cache and builds build/aicsiy.exe
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# Packages Portable ZIP (with portable.txt), optional Inno Setup installer, SHA256SUMS.txt & Winget manifests
powershell -ExecutionPolicy Bypass -File scripts/package.ps1 -SkipBuild
```

> **Portable Mode**: Place an empty `portable.txt` file (included in the Portable ZIP) next to `aicsiy.exe` to keep `settings.json`, shader cache, and crash logs inside the executable's directory with zero writes to `%APPDATA%`.

### 2. Zero-Patch & Cross-Platform Builds

```bash
# Standard zero-patch Windows build (works out of the box without running build.ps1)
CGO_ENABLED=0 go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy

# Cross-compile for macOS / Linux (Pure Go)
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy

# Optional: regenerate multi-DPI icon.ico and Windows PE .syso resources
go run scripts/genicon.go
```

### 3. Run Full Test Suite

```powershell
# All packages, headless UI tests, 28-format compatibility & WYSIWYG export parity
$env:CGO_ENABLED = "0"
go test -modfile build/go.hdr.mod -count=1 ./...
go test -modfile build/go.hdr.mod -tags aicsiy_hdrtest ./internal/editor
```

---

## Project Structure

```text
aicsiy/
├── cmd/aicsiy/          # Entry point, window lifecycle, CLI fast-open & Windows JumpList
├── docs/screenshots/    # Bilingual (en/ & zh/) HiDPI software showcase captures
├── internal/
│   ├── app/             # Application state, async playlist hydration, settings & shortcuts
│   ├── cache/           # Directional RingCache, async ThumbStore, Oklab palette & histograms
│   ├── decoder/         # 28-format pipeline, persistent WIC pool, RAW & mipmap pyramids
│   ├── editor/          # 120Hz Kage GPU grading shader, WYSIWYG CPU export & annotations
│   ├── imgmeta/         # Zero-dependency EXIF, RAW preview & embedded thumbnail parser
│   ├── radiance/        # CICP / PQ / HLG / OpenEXR / Gain-Map linear color science
│   ├── ui/              # Liquid Glass chrome, darkroom stage, Quick Edit, Annotate & Settings
│   ├── i18n/            # Live Simplified Chinese & English localization
│   ├── platform/        # OS file dialogs, clipboard, Recycle Bin & HKCU file associations
│   └── wincom/          # Minimal pure-Go COM vtable helpers for Windows WIC
├── patches/             # Lean local patch (mygo-hdr.patch) for FP16 HDR & GPU16 textures
├── resources/           # Embedded application icon & Windows PE resources
├── scripts/             # Pure-Go patch applier, release build & icon generator
└── testdata/samples/    # 28-format CC0/open-licensed high-resolution test corpus
```

---

## Changelog & Credits

- **Release Notes**: See [CHANGELOG.md](CHANGELOG.md) for detailed bilingual version history.
- **Sample Attribution**: See [testdata/samples/README.md](testdata/samples/README.md) for upstream sources and CC0 / Public Domain / BSD-3-Clause notices.
- **Native GPU UI**: Built with [`egoist/mygo`](https://github.com/egoist/mygo).
- **Name Inspiration**: r-906 — *"あなたしか見えないの" (All I Can See Is You)*.
