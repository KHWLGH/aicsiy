<p align="center">
  <img src="resources/icon.png" width="84" alt="aicsiy icon" />
</p>

<h1 align="center">aicsiy</h1>

<p align="center">
  <strong>All I Can See Is You</strong> · <code>/ˈaɪ.siː/</code><br />
  A zero-occlusion darkroom image viewer &amp; 120Hz quick-edit workstation built in pure Go.
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-Pure%20Go%20(CGO__ENABLED%3D0)-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Pure Go" />
  <img src="https://img.shields.io/badge/GPU-Direct3D%2011%20%7C%20Metal%20%7C%20OpenGL-1E293B?style=flat-square" alt="Native GPU" />
  <img src="https://img.shields.io/badge/Formats-28%20Native%20%C2%B7%209%20RAW%20%C2%B7%20HDR-0EA5E9?style=flat-square" alt="Formats" />
  <img src="https://img.shields.io/badge/Version-v0.1.0--dev-334155?style=flat-square" alt="Version" />
</p>

<p align="center">
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a> · <a href="CHANGELOG.md">Changelog / 更新日志</a>
</p>

---

Inspired by r-906's *"あなたしか見えないの" (All I Can See Is You)*, **aicsiy** puts the photograph first: no heavy toolbars, no Electron/WebView overhead, and zero C/C++ toolchains. Built on [`egoist/mygo`](https://github.com/egoist/mygo) with custom Kage GPU shaders, it ships as a single ~17.5 MB pure-Go binary delivering native **Windows 11 Dark Acrylic**, **Liquid Glass** optics, **full-sensor RAW**, **FP16 HDR**, and **120Hz** editing.

---

## Core Capabilities

| Pillar | What You Get |
| :--- | :--- |
| **Darkroom & Liquid Glass** | Three backdrops (`Dark Acrylic`, `Ambient Glow` with photo color aura & static silk welcome, `Studio Matte`), GPU Liquid Glass (`Clear` / `Frosted`, continuous tint, `Reduce Transparency`, `Increase Contrast`), Pure Canvas (`Tab`), iOS camera-style zoom scrubber, and true multi-instance windows (`Ctrl+N`). |
| **28 Formats · RAW · HDR** | Pure-Go (`CGO_ENABLED=0`) decoding across 28 formats including AVIF, HEIC, JXL, OpenEXR, SVG, and 9 camera RAWs; `<10ms` RAW preview upgrading seamlessly in-place to full-sensor WIC RAW; native Windows FP16 scRGB HDR display & 16-bit BT.2020/PQ PNG export. |
| **120Hz Quick Edit (`E`)** | Centerline Liquid Glass straighten dial, Straighten Ruler, 3D perspective keystone, crop & flip; 14 live GPU sliders, monotone cubic Tone Curves, 6-Band HSL mixer, 7 intensity-adjustable film presets, recipe copy/paste, clipping warning (`J`), split-curtain & hold-`\` compare. |
| **11-Tool Annotate (`A`)** | Dedicated zoomable annotation workspace with Select, Arrow, Line, Rect, Ellipse, Pen, Highlighter, Step Counter, searchable CJK/EN System Font Text, 3×3 multi-shape/mode Mosaic, 120Hz auto-hiding dual-mode Eraser, continuous Brush/Eraser sizing, and drag-reorderable layers. |
| **Pro Inspector (`I`)** | Live 128-bin RGB/Luma column histogram (updates at 120Hz while grading), Oklab K-Means++ 5-swatch palette, and click-to-copy 3×2 Bento spec & full camera EXIF cards (lens, exposure, 35mm equiv, WB, metering, GPS, VRAM estimate). |

---

## Supported Formats (28 Native · Zero CGO)

| Category | Formats | Notes |
| :--- | :--- | :--- |
| **Standard Raster** | `JPEG`, `PNG`, `WebP`, `BMP`, `TIFF`, `ICO` | Native Windows WIC SIMD strip acceleration for SDR `JPEG / PNG / TIFF / WebP` with automatic pure-Go fallback. |
| **Animated & Vector** | `GIF`, `APNG`, `Animated WebP`, `SVG` | Hardware-accelerated playback; zoom-invariant tiled SVG rendering. |
| **Next-Gen & Pro** | `AVIF`, `HEIC`, `HEIF`, `JPEG XL (JXL)`, `OpenEXR`, `JPEG XR (JXR)`, `DDS`, `TGA`, `QOI`, `Krita (KRA)` | Native WIC acceleration for 8-bit SDR `HEIC / JXR`; pure-Go `gav1d` / `h265` / `jxl` for 10/12-bit, sequences & HDR. |
| **Native HDR** | Linear `EXR`, CICP `PQ / HLG` (`PNG / HEIC / AVIF / JXL`), ISO 21496-1 `Gain-Map AVIF` | Direct GPU shader decoding on FP16 scRGB swap chain (Windows HDR); automatic tone mapping on SDR displays. |
| **Camera RAW (9)** | `CR2`, `CR3`, `NEF`, `ARW`, `DNG`, `RAF`, `ORF`, `RW2`, `PEF` | Instant `<10ms` embedded preview -> seamless in-place full-sensor development via Windows `Microsoft Raw Image Decoder` / WIC. |

---

## Performance Architecture

Every millisecond between double-clicking a photo and pixel-on-screen is engineered for zero perceived latency—strictly in pure Go:

- **Concurrent Cold Start**: Primary Frame-1 shaders (`stagePill` + `grade.kage`) precompile & load `.dxbc` disk caches in parallel with Win32/D3D11 window creation; unmodified SDR photos fall back to a 0ms hardware texture path if shader compilation is still warming.
- **0.05ms Huge-Folder Open**: Opening a photo inside a 10,000-image directory primes and decodes the active photo immediately while scanning sibling files asynchronously (`OpenPathsFast`).
- **Persistent WIC Pool & L3 Strip Streaming**: Locked-thread COM worker pool reuses `IWICImagingFactory` and pooled 256-row strip buffers (`sync.Pool`) with bounds-check-eliminated parallel unpacking—decoding a 5K JPEG (`5278×3519`) in **~48ms** (`3.1×` faster than Go stdlib) and generating thumbnails in **~1ms**.
- **Directional Prefetch & Zero-Flash Switching**: Asymmetric momentum window (`[0, +1, +2, -1, +3, +4, -2]`) adapts to navigation direction; background Fit mipmaps (`≤1280px`) keep main-thread `DisplayBitmap` at `0ms`; cached thumbnails bridge cold switches at `0ms` with `<90ms` quiet spinner suppression.
- **120Hz Grading Telemetry**: Precomputed `GradeEvaluator` hoists recipe constants outside pixel loops, keeping live graded 128-bin histograms at **~0.5ms** per frame.

---

## Keyboard Shortcuts

All shortcuts can be inspected or customized in **Settings → Shortcuts (`Ctrl+,`)**.

| Category | Shortcut | Action |
| :--- | :--- | :--- |
| **Navigation & Zoom** | `←` / `→`, `PgUp` / `PgDn`, `Home` / `End` | Previous / next / first / last image (preserves per-image edits) |
| | `Wheel` / `Pinch` / `Double-Click` | Cursor-anchored stepless zoom / toggle `Fit ↔ 1:1` |
| | `0` / `1` / `+` / `-` / `Z` | Fit stage / Actual size (1:1) / Zoom in & out / Crisp pixel zoom |
| **View & Windows** | `Tab` / `F11` / `P` | Pure Canvas / Fullscreen / Pin always on top |
| | `I` / `T` / `B` | Toggle Inspector / Folder filmstrip / Cycle darkroom backdrop |
| | `Ctrl+N` / `Ctrl+W` / `Ctrl+K` / `Ctrl+,` | New window / Close window / Command Palette / Settings |
| **Quick Edit & Annotate** | `E` / `C` / `A` / `Esc` | Toggle Quick Edit / Crop tab / Annotate workspace / Back one level |
| | `R` / `Shift+R` / `X` / `O` | Rotate 90° CW / CCW / Swap crop aspect / Cycle crop grid |
| | Hold `\` / `J` / `[` `]` | Hold to compare Original / Clipping warning / Brush & Eraser size |
| | `Ctrl+Shift+C` / `Ctrl+Shift+V` | Copy / paste color grading recipe across images |
| **File & Clipboard** | `Ctrl+O` / `Ctrl+Shift+O` / `Ctrl+V` | Open image / Open in new window / Paste image or file |
| | `Ctrl+C` / `Ctrl+S` / `Ctrl+Shift+S` | Copy edited image / Save prompt / Atomic overwrite original |
| | `Ctrl+Z` / `Ctrl+Y` / `Delete` | Undo / Redo / Delete annotation (or Recycle Bin in Inspect) |

---

## Build & Test

### Requirements
- **Go 1.24+** (`CGO_ENABLED=0` — no GCC, MinGW, MSVC, or CMake required)
- **Windows 10/11** recommended for full D3D11 Dark Acrylic, WIC RAW/HEIC/JXR acceleration, and FP16 HDR

```powershell
# 1. Windows pure-Go release with native HDR support (applies patches/mygo-hdr.patch into OS cache)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# 2. Run full test suite (all packages, headless UI tests, 28-format compatibility & export parity)
$env:CGO_ENABLED = "0"
go test -modfile build/go.hdr.mod -count=1 ./...
go test -modfile build/go.hdr.mod -tags aicsiy_hdrtest ./internal/editor
```

```bash
# Standard zero-patch build (works out of the box without running build.ps1)
CGO_ENABLED=0 go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy

# Cross-compile for macOS / Linux (CGO_ENABLED=0)
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy

# Optional: regenerate multi-DPI icon.ico and Windows PE .syso resources
go run scripts/genicon.go
```

---

## Project Structure

```text
aicsiy/
├── cmd/aicsiy/          # Entry point, window lifecycle, CLI fast-open & Windows JumpList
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
└── scripts/             # Pure-Go patch applier, release build & icon generator
```

---

## Credits

- Built with [`egoist/mygo`](https://github.com/egoist/mygo) — native Go GPU UI framework.
- Title inspired by r-906 — *"あなたしか見えないの" (All I Can See Is You)*.
