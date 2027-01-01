<div align="center">
  <img src="resources/icon.png" width="84" alt="aicsiy icon" />

  <h1>aicsiy</h1>

  <p>
    <strong>All I Can See Is You</strong> · <code>/ˈaɪ.siː/</code><br />
    A clean, native GPU image viewer and lightweight editor built in pure Go.
  </p>

  <p>
    <a href="https://github.com/KHWLGH/aicsiy/releases"><img src="https://img.shields.io/github/v/release/KHWLGH/aicsiy?include_prereleases&style=flat-square&logo=github&label=Release&color=0EA5E9" alt="GitHub Release" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/releases"><img src="https://img.shields.io/github/downloads/KHWLGH/aicsiy/total?style=flat-square&logo=github&label=Downloads&color=10B981" alt="GitHub Downloads" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KHWLGH/aicsiy/ci.yml?branch=main&style=flat-square&logo=githubactions&logoColor=white&label=CI" alt="CI Status" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/blob/main/LICENSE"><img src="https://img.shields.io/github/license/KHWLGH/aicsiy?style=flat-square&label=License&color=334155" alt="License" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/stargazers"><img src="https://img.shields.io/github/stars/KHWLGH/aicsiy?style=flat-square&logo=github&label=Stars&color=F59E0B" alt="GitHub Stars" /></a>
    <br />
    <a href="https://awesomemygo.dev/apps/aicsiy"><img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo" /></a>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/LINUX%20DO-Community-0F172A?style=flat-square&logo=linux&logoColor=white" alt="LINUX DO Community" /></a>
  </p>

  <p>
    <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
    &nbsp;|&nbsp;
    <a href="#download">Download</a> ·
    <a href="docs/GUIDE.md">User Guide</a> ·
    <a href="docs/DEVELOPMENT.md">Development</a> ·
    <a href="docs/PERFORMANCE.md">Performance</a> ·
    <a href="CHANGELOG.md">Changelog</a>
  </p>
</div>

---

## Interface Showcase

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/en/viewer-light.webp" />
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/en/viewer.webp" />
    <img src="docs/screenshots/en/viewer.webp" alt="aicsiy Viewer in Dark and Light Themes" width="100%" />
  </picture>
  <br />
  <sub><strong>Viewer</strong> — The <a href="docs/screenshots/en/viewer.webp">dark</a> and <a href="docs/screenshots/en/viewer-light.webp">light</a> examples use the Floating preset with 16 px corners and a standard shadow. Press <code>T</code> to hide the filmstrip.</sub>
</p>

<p align="center">
  <img src="docs/screenshots/en/quickedit.webp" alt="Quick Edit and Split Compare" width="100%" />
  <br />
  <sub><strong>Quick Edit (<code>E</code>)</strong> — 16 GPU grading sliders, custom presets &amp; <code>.cube</code> 3D LUTs, Tone Curves, 8-Band HSL, Spot Heal, and split compare.</sub>
</p>

<p align="center">
  <img src="docs/screenshots/en/crop.webp" alt="Crop, Straighten, and Perspective Correction" width="100%" />
  <br />
  <sub><strong>Crop and Straighten (<code>C</code>)</strong> — Straighten dial, level ruler, perspective correction, Smart Trim, and output resize.</sub>
</p>

> More screenshots in the **[User Guide](docs/GUIDE.md#features)**: [Light Theme](docs/GUIDE.md#viewer) · [Dual Compare](docs/GUIDE.md#dual-compare) · [Pure Canvas](docs/GUIDE.md#pure-canvas-mode) · [Inspector](docs/GUIDE.md#inspector) · [Annotate](docs/GUIDE.md#annotate) · [Gallery & Batch Ops](docs/GUIDE.md#gallery-batch-operations-and-saving) · [Settings](docs/GUIDE.md#settings) · [Archive Browsing](docs/GUIDE.md#archive-browsing)

## Key Features

- **Wheel controls and photo appearance.** Set the wheel to zoom, switch images or pan. Press `2` to fit tall screenshots to the window width, or use `Shift+Wheel` to move across wide images. Preview rounded corners, shadows and outlines as you adjust them. [Scroll wheel](docs/GUIDE.md#scroll-wheel) · [Photo appearance](docs/GUIDE.md#photo-appearance)
- **Clean Distraction-Free Interface**: Follow-System / Dark / Light themes, 4 UI languages (`简体中文`, `繁體中文`, `English`, `日本語`), custom interface scaling (`75%–200%`), idle auto-hiding toolbars, and **Pure Canvas (`Tab`)** with hover-reveal side navigation and a floating photo inspector that never resizes the image.
- **37 Viewing & 11 Export Formats**: Covers everyday images, animated formats (`0.25x–2.0x` speed & frame export), SVG, AVIF/HEIC/JXL, OpenEXR, PSD/PSB, BigTIFF, and optional multi-core camera RAW decoding ([Formats, RAW and HDR](docs/GUIDE.md#formats-raw-and-hdr)).
- **Native HDR & Multi-Monitor Color**: Direct D3D11 FP16 output on Windows HDR displays (OpenEXR, PQ/HLG, UltraHDR JPEG, Apple HDR HEIC, Gain-Map AVIF), plus live per-display ICC color management on Windows, macOS, and Linux.
- **Quick Edit, Crop & 12-Tool Annotate**: Same-window 16-slider GPU grading, custom presets & `.cube` 3D LUTs, Tone Curves, 8-Band HSL, Spot Heal, straighten & perspective correction, Smart Trim, EXIF frames & watermarks, 12 annotation tools (incl. Spotlight), local draft recovery, and safe saving.
- **Dual Compare & Lightweight Gallery**: Press `C` for Side-by-Side, Top-Bottom, Split Curtain, or Pixel Diff Heatmap with synced zoom; press `G` for Gallery with filter syntax, 6 sort modes, and multi-select batch rename, convert, and trash.
- **Reading, Measurement & Direct Archives**: Split Eyedropper & Pixel Ruler (`Shift+I`), Dual-Page comic/manga reading (`3`), native system OCR & QR code scanning, plus direct browsing of ZIP/CBZ/TAR and 2-level nested archives with CJK encoding detection, reading progress, and bookmarks ([Archive Browsing](docs/GUIDE.md#archive-browsing)).
- **Desktop Integration & Small Single Binary**: Automatic folder watching, native drag-out, multi-monitor wallpaper framing, optional Windows Explorer thumbnails, optional **Low Resource Mode** with automatic minimize/idle reclamation, direct GitHub Releases updates with strict SHA-256 verification, and **72 shortcuts** ([Keyboard and Mouse Shortcuts](docs/GUIDE.md#keyboard-and-mouse-shortcuts)). Windows x64 `aicsiy.exe` is `21.31 MiB` with zero C/C++ runtime dependencies; every platform stays under **30 MiB**.

## Download

Get the latest builds from **[GitHub Releases](https://github.com/KHWLGH/aicsiy/releases/latest)** (recommended **Windows 10/11 Installer**, plus portable ZIPs and macOS/Linux packages; *[build from source](docs/DEVELOPMENT.md#prerequisites--builds)*).

| Package | Artifact | Notes |
| :--- | :--- | :--- |
| **Windows x64 Installer** *(Recommended)* | `aicsiy-v*-windows-amd64-setup.exe` | Best choice for most Windows PCs. Theme-aware setup wizard that closes running instances gracefully during upgrades, installs for one or all users, registers **Open With** / **Default Apps**, supports in-app updates, and optionally enables `aicsiy-thumb.dll` Explorer thumbnails. |
| **Windows ARM64 Installer** *(ARM Recommended)* | `aicsiy-v*-windows-arm64-setup.exe` | Native ARM64 installer for Windows 11 on ARM (`10.0.22000+`), bundling native ARM64 `aicsiy.exe`, `aicsiy-raw.dll`, and `aicsiy-thumb.dll`, with seamless migration from emulated x64 installs. |
| **Windows x64 Portable ZIP** | `aicsiy-v*-windows-amd64-portable.zip` | Zero-install alternative. Extract and run with `portable.txt` and `aicsiy-raw.dll` beside `aicsiy.exe`; settings, presets, logs, and update caches stay local with zero `%APPDATA%` / `%LOCALAPPDATA%` writes. |
| **Windows ARM64 Portable ZIP** | `aicsiy-v*-windows-arm64-portable.zip` | Zero-install alternative for Windows on ARM with `portable.txt`, optional ARM64 native libraries, and license notices. |
| **macOS Packages** | `aicsiy-v*-darwin-{arm64,amd64}.dmg` / `aicsiy-darwin-{arm64,amd64}.tar.gz` | `.app` bundle for macOS 13+ (ad-hoc signed, unnotarized — allow on first launch via Privacy & Security or `xattr -dr com.apple.quarantine`), with `⌘ Command` shortcuts, Apple Vision OCR, multi-display ICC/wallpaper, and CUPS printing. |
| **Linux Packages** | `Aicsiy-v*-{x86_64,aarch64}.AppImage` / `aicsiy-linux-{amd64,arm64}.tar.gz` | Pure-Go desktop builds with `.desktop` integration, multi-display ICC, optional `tesseract` OCR, CUPS printing, and `xrandr` wallpaper support. |
| **SHA-256 Checksums** | `SHA256SUMS.txt` | Verification hashes for all release packages (verify SHA-256 if unsigned Windows builds trigger SmartScreen). |

## Documentation

| Document | What You Will Find |
| :--- | :--- |
| **[User Guide & Reference](docs/GUIDE.md)** | Installer & portable setup, all features, archive browsing, 37 viewing & 11 export formats, HDR/ICC color management, and 72 shortcuts & gestures |
| **[Architecture & Development](docs/DEVELOPMENT.md)** | Tech stack, rendering pipeline, 6 precompiled shaders, RAW interface, security hardening, build/tests, and release packaging |
| **[Performance & Visual Verification](docs/PERFORMANCE.md)** | Live memory, RAW decoding, thumbnail, grading, color accuracy, and binary size benchmarks |
| **[Changelog](CHANGELOG.md)** | Bilingual release index — latest **[1.5.3](changelog/1.5.3/en-US.md)** · [简体中文](changelog/1.5.3/zh-CN.md) · [Unreleased](changelog/unreleased/en-US.md) |
| **[Test Sample Corpus](testdata/samples/README.md)** | 28 high-resolution CC0 / Public Domain / BSD-3-Clause format samples with source attribution |

## Build from Source

Built with **Go 1.27+** (`CGO_ENABLED=0`) and [`egoist/mygo`](https://github.com/egoist/mygo) — no GCC / MinGW / MSVC required. See **[Architecture & Development](docs/DEVELOPMENT.md)** for cross-platform builds, shaders, screenshot capture, and packaging.

```powershell
# Windows Pure-Go release build (21.31 MiB)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# Optional Windows x64 Rust extensions (aicsiy-raw.dll and aicsiy-thumb.dll)
powershell -ExecutionPolicy Bypass -File scripts/build-native.ps1

# Static analysis and test suite
$env:CGO_ENABLED = "0"
go vet -modfile build/go.hdr.mod ./...
go test -modfile build/go.hdr.mod -count=1 ./...
```

## Community

- **LINUX DO**: Thanks to [**LINUX DO**](https://linux.do/) — discuss, share feedback, and connect with fellow users.
- **GitHub Discussions & Issues**: Share ideas, ask questions, or report bugs in [GitHub Discussions](https://github.com/KHWLGH/aicsiy/discussions) and [Issues](https://github.com/KHWLGH/aicsiy/issues).
- **Awesome MyGo**: Listed on [**Awesome MyGo**](https://awesomemygo.dev/apps/aicsiy).

## License & Credits

- **License**: Released under the [MIT License](LICENSE).
- **Third-Party Notices**: All release packages include `THIRD-PARTY-NOTICES.txt` covering Go components and optional native libraries (`aicsiy-raw.dll` / `aicsiy-thumb.dll` / `libaicsiy_raw.{dylib,so}`). The Windows installer uses [Inno Setup](https://jrsoftware.org/isinfo.php).
- **UI Engine**: Built with [`egoist/mygo`](https://github.com/egoist/mygo).
- **Name Inspiration**: Named after r-906's *"あなたしか見えないの" (All I Can See Is You)*.
- **Sample Corpus**: High-resolution test media attributed in [testdata/samples/README.md](testdata/samples/README.md).
