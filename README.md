<div align="center">
  <img src="resources/icon.png" width="84" alt="aicsiy icon" />

  <h1>aicsiy</h1>

  <p>
    <strong>All I Can See Is You</strong> · <code>/ˈaɪ.siː/</code><br />
    A zero-occlusion darkroom image viewer &amp; 120Hz quick-edit workstation built in pure Go.
  </p>

  <p>
    <a href="https://github.com/KHWLGH/aicsiy/releases"><img src="https://img.shields.io/github/v/release/KHWLGH/aicsiy?include_prereleases&style=flat-square&logo=github&label=Release&color=0EA5E9" alt="GitHub Release" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/releases"><img src="https://img.shields.io/github/downloads/KHWLGH/aicsiy/total?style=flat-square&logo=github&label=Downloads&color=10B981" alt="GitHub Downloads" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KHWLGH/aicsiy/ci.yml?branch=main&style=flat-square&logo=githubactions&logoColor=white&label=CI" alt="CI Status" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/blob/main/LICENSE"><img src="https://img.shields.io/github/license/KHWLGH/aicsiy?style=flat-square&label=License&color=334155" alt="License" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/stargazers"><img src="https://img.shields.io/github/stars/KHWLGH/aicsiy?style=flat-square&logo=github&label=Stars&color=F59E0B" alt="GitHub Stars" /></a>
    <a href="https://awesomemygo.dev/apps/aicsiy"><img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo" /></a>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/LINUX%20DO-Community-0F172A?style=flat-square&logo=linux&logoColor=white" alt="LINUX DO Community" /></a>
  </p>

  <p>
    <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a> &nbsp;|&nbsp;
    <a href="#download">Download</a> ·
    <a href="docs/GUIDE.md">User Guide</a> ·
    <a href="docs/DEVELOPMENT.md">Development</a> ·
    <a href="CHANGELOG.md">Changelog</a>
  </p>
</div>

---

## Interface Showcase

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/en/viewer-light.webp" />
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/en/viewer.webp" />
    <img src="docs/screenshots/en/viewer.webp" alt="aicsiy Fluent 2 Viewer with Dark and Light Themes" width="100%" />
  </picture>
  <br />
  <sub><strong>Fluent 2 Desktop Viewer</strong> — Follow-System / <a href="docs/screenshots/en/viewer.webp">Dark</a> / <a href="docs/screenshots/en/viewer-light.webp">Light</a> themes (auto-adapts to GitHub theme), symmetric 40px seamless bars, centered workspace tabs, zero-shift bottom navigation, floating filmstrip, and idle auto-hide chrome.</sub>
</p>

<p align="center">
  <img src="docs/screenshots/en/quickedit.webp" alt="120Hz Quick Edit and Split Compare" width="100%" />
  <br />
  <sub><strong>120Hz Quick Edit &amp; Split Compare (<code>E</code>)</strong> — Live GPU grading sliders, film presets, Tone Curves, 6-Band HSL, and draggable curtain compare.</sub>
</p>

<p align="center">
  <img src="docs/screenshots/en/crop.webp" alt="Crop and 3D Rotary Straighten Tick Wheel" width="100%" />
  <br />
  <sub><strong>Rotary Tick Wheel &amp; 3-Card Crop (<code>C</code>)</strong> — Cylindrical rotary straighten dial, Straighten Ruler, 3D keystone correction, and Export Size resize.</sub>
</p>

> More screenshots in the **[User Guide](docs/GUIDE.md#workspace-and-editing)**: [Light Theme](docs/GUIDE.md#darkroom-viewer) · [Pure Canvas](docs/GUIDE.md#pure-canvas-mode) · [Pro Inspector & RAW](docs/GUIDE.md#pro-inspector) · [11-Tool Annotate](docs/GUIDE.md#11-tool-annotate-workspace) · [Gallery Grid](docs/GUIDE.md#gallery-grid-and-safe-saving) · [6-Pane Settings](docs/GUIDE.md#6-pane-settings-center)

## Why aicsiy

The Windows x64 executable is about **16.96 MiB**. Windows, macOS and Linux releases build for amd64 and arm64 with `CGO_ENABLED=0` and a **30 MiB** limit per executable. [Benchmark and visual results](docs/PERFORMANCE.md)

- **Zero-Occlusion Fluent 2 Studio**: Native Dark / Light / Follow-System themes with Windows 11 DWM rounded frames, glare-free GPU **Fluent 2 Acrylic** popovers, solid WinUI 3 dialogs, System/Custom accent colors, chromeless empty canvas, zero-shift bottom bar, idle auto-hide (`2.2s`), and edge-to-edge **Pure Canvas (`Tab`)**.
- **37 viewing and 11 export formats** include camera RAW, AVIF/HEIC/JXL, EXR, PSD, tiled SVG, animated WebP/GIF/APNG, lossless `VP8L` WebP and 16-bit HDR PNG. [Formats & HDR reference](docs/GUIDE.md#formats-raw-and-hdr)
- **Browse archives** directly in ZIP/CBZ and TAR / TAR.GZ / TAR.BZ2 files. Install 7-Zip or NanaZip for 7z, RAR, TAR.XZ/ZST, and encrypted archives. Save edits to a separate file. [Archive browsing](docs/GUIDE.md#archive-browsing)
- **Native FP16 HDR & Color Accuracy**: Direct3D 11 FP16 scRGB output for OpenEXR, PQ/HLG, and Gain-Map AVIF alongside live per-monitor ICC profile management.
- **120Hz Quick Edit, Crop & Annotate**: Same-window GPU grading, tone curves, 6-band HSL, cylindrical rotary straighten tick wheel, 3D keystone, 11 markup tools, and atomic overwrite guards.
- **Everyday Desktop Ergonomics**: Explorer-exact Pinyin sorting, native OLE drag-out, OneDrive placeholder safety, full-window 6-pane Settings & Light Table Gallery, SHA-256 verified built-in updates (**Settings → About**, opt-in auto-check off by default), and **52 customizable shortcuts** in the [Shortcuts Reference](docs/GUIDE.md#keyboard-and-mouse-shortcuts).

## Download

Get the latest builds from **[GitHub Releases](https://github.com/KHWLGH/aicsiy/releases/latest)** (Tier-1 Windows 10/11 x64 plus Windows arm64 and experimental Linux/macOS archives; *[build from source](docs/DEVELOPMENT.md#prerequisites--builds)*).

| Package | Artifact | Notes |
| :--- | :--- | :--- |
| **Windows x64 Portable ZIP** *(Recommended)* | `aicsiy-v*-windows-amd64-portable.zip` | Includes `portable.txt` beside `aicsiy.exe` so `settings.json`, `ShaderCache/`, and `logs/` stay local with zero `%APPDATA%` / `%LOCALAPPDATA%` writes. |
| **Windows x64 Installer** | `aicsiy-v*-windows-amd64-setup.exe` | The Inno Setup 7 wizard follows the system theme. Install for one or all users and choose whether to show aicsiy in **Open With** and **Default Apps**. |
| **Windows arm64 Portable ZIP** | `aicsiy-v*-windows-arm64-portable.zip` | Portable build for Windows on ARM with `portable.txt` and license notices. |
| **Linux / macOS Archives** *(Experimental)* | `aicsiy-{linux,darwin}-{amd64,arm64}.tar.gz` | Pure-Go binaries with license notices (macOS binary is unsigned/unnotarized). |
| **SHA-256 Checksums** | `SHA256SUMS.txt` | Verification hashes for all release packages (verify SHA-256 if unsigned Windows builds trigger SmartScreen). |

## Documentation

| Guide | What You Will Find |
| :--- | :--- |
| **[User Guide & Reference](docs/GUIDE.md)** | Portable/installer setup, all workspace modes, 37+11 formats, HDR/ICC, and all 52 shortcuts & gestures |
| **[Architecture & Development](docs/DEVELOPMENT.md)** | Full tech stack, Mermaid pipeline, 5 precompiled Kage shaders, build/tests, headless screenshots & CI |

See also **[CHANGELOG.md](CHANGELOG.md)** (latest **[1.1.1](changelog/1.1.1/en-US.md)** · [简体中文](changelog/1.1.1/zh-CN.md)) and **[testdata/samples/](testdata/samples/README.md)** for the 28-family test corpus.

## Tech Stack & Quick Build

<p>
  <img src="https://img.shields.io/badge/Go-1.27%2B%20(CGO__ENABLED%3D0)-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27+ Pure Go" />
  <a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/UI-egoist%2Fmygo-0EA5E9?style=flat-square&logo=github&logoColor=white" alt="egoist/mygo" /></a>
  <img src="https://img.shields.io/badge/Shaders-Kage%20GPU-7C3AED?style=flat-square" alt="Kage GPU Shaders" />
  <img src="https://img.shields.io/badge/GPU-Direct3D%2011%20%C2%B7%20FP16%20HDR-1E293B?style=flat-square" alt="Direct3D 11 FP16 HDR" />
  <img src="https://img.shields.io/badge/Windows-DWM%20Fluent%202%20%C2%B7%20WIC-0369A1?style=flat-square" alt="Windows DWM Fluent 2 and WIC" />
</p>

Requires **Go 1.27+** (`CGO_ENABLED=0`) with zero C/C++ toolchains. See **[Architecture & Development](docs/DEVELOPMENT.md)** for the full codec breakdown, cross-platform builds, shader regeneration, headless D3D11 screenshots, and packaging.

```powershell
# Windows Pure-Go release build (~16.96 MiB, FP16 HDR + precompiled shaders)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# Static analysis and test suite
$env:CGO_ENABLED = "0"
go vet -modfile build/go.hdr.mod ./...
go test -modfile build/go.hdr.mod -count=1 ./...
```

## Community, License & Credits

- **LINUX DO Community**: Thanks to [**LINUX DO**](https://linux.do/) — discuss, share feedback, and report issues on LINUX DO or [GitHub Discussions](https://github.com/KHWLGH/aicsiy/discussions).
- **License**: Released under the [MIT License](LICENSE).
- **Third-Party Notices**: The installer and portable ZIP include `THIRD-PARTY-NOTICES.txt` with Go component licenses. The Windows installer uses [Inno Setup](https://jrsoftware.org/isinfo.php).
- **UI Engine**: Built with [`egoist/mygo`](https://github.com/egoist/mygo).
- **Name Inspiration**: Named after r-906's *"あなたしか見えないの" (All I Can See Is You)*.
- **Sample Corpus**: High-resolution test media attributed in [testdata/samples/README.md](testdata/samples/README.md).
