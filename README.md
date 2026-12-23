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

> More screenshots in the **[User Guide](docs/GUIDE.md#workspace-and-editing)**: [Light Theme](docs/GUIDE.md#darkroom-viewer) · [Dual-Image Compare](docs/GUIDE.md#dual-image-compare) · [Pure Canvas](docs/GUIDE.md#pure-canvas-mode) · [Pro Inspector & RAW](docs/GUIDE.md#pro-inspector) · [11-Tool Annotate](docs/GUIDE.md#11-tool-annotate-workspace) · [Gallery Grid](docs/GUIDE.md#gallery-grid-and-safe-saving) · [6-Pane Settings](docs/GUIDE.md#6-pane-settings-center) · [Archive Browsing](docs/GUIDE.md#archive-browsing)

## Why aicsiy

- **Zero-Occlusion Fluent 2 Studio**: Native Dark / Light / Follow-System themes with Windows 11 DWM rounded frames, glare-free GPU **Fluent 2 Acrylic** popovers, solid WinUI 3 dialogs, System/Custom accent colors, chromeless empty canvas, zero-shift bottom bar, idle auto-hide (`2.2s`), and edge-to-edge **Pure Canvas (`Tab`)**.
- **37 Viewing & 11 Export Formats**: Includes fast multi-core camera RAW (`aicsiy-raw.dll`, ABI v3 DNG dual-illuminant / Display P3 / 16-bit), AVIF/HEIC/JXL, EXR, PSD, tiled SVG, animated WebP/GIF/APNG, lossless `VP8L` WebP, and 16-bit HDR PNG ([Formats & HDR Reference](docs/GUIDE.md#formats-raw-and-hdr)).
- **Native FP16 HDR & Color Accuracy**: Direct3D 11 FP16 scRGB output for OpenEXR, PQ/HLG, and Gain-Map AVIF, live per-monitor ICC with ISO 18619 BPC and 33³ tetrahedral 3D LUTs, PNG `gAMA`/`cHRM` & JPEG EXIF Adobe RGB fallbacks, and linear-light Lanczos mipmaps & GPU downscaling.
- **120Hz Quick Edit, Crop & Annotate**: Same-window GPU grading, tone curves, 6-band HSL, cylindrical rotary straighten tick wheel, 3D keystone, 11 markup tools, and atomic overwrite guards.
- **Direct Archive Browsing**: Browse ZIP/CBZ and TAR / TAR.GZ / TAR.BZ2 out of the box; install 7-Zip or NanaZip for 7z, RAR, TAR.XZ/ZST, and encrypted archives, saving edits cleanly outside the archive ([Archive Browsing](docs/GUIDE.md#archive-browsing)).
- **Read-Only Dual-Image Compare (`C`)**: Side-by-Side & Split Curtain views (`Ctrl+Click` filmstrip thumb, Level-1 context menu, or `C`), normalized Fit-relative Sync Zoom & Pan, Hold-`\` Flicker peek, Inspector A/B specs diff, and disabled Delete/Rename safeguards.
- **Everyday Desktop Ergonomics**: Explorer-exact Pinyin sorting, native OLE drag-out, OneDrive/iCloud cloud-placeholder thumbnails & delayed loading pill, optional Windows Explorer thumbnail extension (`aicsiy-thumb.dll` for PSD/EXR/DDS/TGA/QOI/KRA/SVG/JXL), in-app **Custom UI Scale (`75%–200%`)** independent of OS DPI, interactive per-monitor **Desktop Wallpaper Crop & Framing** (`IDesktopWallpaper` COM + taskbar guide), full-window 6-pane Settings & Light Table Gallery, SHA-256 verified built-in updates with optional custom HTTPS GitHub acceleration mirror & live connection test (**Settings → About**, auto-check off by default, silent background failures), and **53 customizable shortcuts** ([Shortcuts Reference](docs/GUIDE.md#keyboard-and-mouse-shortcuts)).
- **Pure-Go Single Binary & Performance**: Main `aicsiy.exe` is built with `CGO_ENABLED=0` and zero C/C++ runtime dependencies (~**18.07 MiB** on Windows x64 with embedded precompiled DXBC shaders and zero runtime `d3dcompiler_47.dll`); optional pure-Rust companion DLLs (`aicsiy-raw.dll` `5.73 MiB`, `aicsiy-thumb.dll` `3.69 MiB`) use OS/UCRT-only imports. Windows, macOS, and Linux amd64/arm64 releases enforce a **30 MiB** cap per executable ([Performance & Visual Verification](docs/PERFORMANCE.md)).

## Download

Get the latest builds from **[GitHub Releases](https://github.com/KHWLGH/aicsiy/releases/latest)** (Tier-1 Windows 10/11 x64 plus Windows arm64 and experimental Linux/macOS archives; *[build from source](docs/DEVELOPMENT.md#prerequisites--builds)*).

| Package | Artifact | Notes |
| :--- | :--- | :--- |
| **Windows x64 Portable ZIP** *(Recommended)* | `aicsiy-v*-windows-amd64-portable.zip` | Includes `portable.txt` and `aicsiy-raw.dll` beside `aicsiy.exe` so `settings.json`, temporary `updates/` downloads (auto-cleaned after updates), and `logs/` stay local (DXBC shaders are embedded in the binary) with zero `%APPDATA%` / `%LOCALAPPDATA%` writes. |
| **Windows x64 Installer** | `aicsiy-v*-windows-amd64-setup.exe` | The Inno Setup 7 wizard follows the system theme and gracefully closes running instances during upgrades via Windows Restart Manager. Install for one or all users, show aicsiy in **Open With** / **Default Apps**, and optionally enable `aicsiy-thumb.dll` Explorer thumbnails (PSD/EXR/DDS/TGA/QOI/KRA/SVG & conditional JXL). |
| **Windows arm64 Portable ZIP** | `aicsiy-v*-windows-arm64-portable.zip` | Portable build for Windows on ARM with `portable.txt` and license notices. |
| **Linux / macOS Archives** *(Experimental)* | `aicsiy-{linux,darwin}-{amd64,arm64}.tar.gz` | Pure-Go binaries with license notices (macOS binary is unsigned/unnotarized). |
| **SHA-256 Checksums** | `SHA256SUMS.txt` | Verification hashes for all release packages (verify SHA-256 if unsigned Windows builds trigger SmartScreen). |

## Documentation

| Document | What You Will Find |
| :--- | :--- |
| **[User Guide & Reference](docs/GUIDE.md)** | Portable/installer setup, all workspace modes, archive browsing, 37+11 formats, HDR/ICC, and all 53 shortcuts & gestures |
| **[Architecture & Development](docs/DEVELOPMENT.md)** | Full tech stack, rendering pipeline, 5 precompiled Kage shaders, build/tests, headless GPU screenshots & release workflow |
| **[Performance & Visual Verification](docs/PERFORMANCE.md)** | `v1.2.0` vs `v1.1.6` RAW/thumbnail/grading/CIEDE2000 benchmarks plus historical memory/VRAM baselines, visual equivalence & binary sizes |
| **[Changelog](CHANGELOG.md)** | Bilingual release index — latest **[1.2.1](changelog/1.2.1/en-US.md)** · [简体中文](changelog/1.2.1/zh-CN.md) |
| **[Test Sample Corpus](testdata/samples/README.md)** | 28 high-resolution CC0 / Public Domain / BSD-3-Clause format samples with source attribution |

## Build from Source

Built with **Go 1.27+** (`CGO_ENABLED=0`), [`egoist/mygo`](https://github.com/egoist/mygo), **Kage GPU Shaders**, **Direct3D 11 FP16 HDR**, and **Windows DWM Fluent 2 & WIC** — requiring zero C/C++ toolchains. See **[Architecture & Development](docs/DEVELOPMENT.md)** for the full codec breakdown, cross-platform builds, shader regeneration, headless D3D11 screenshots, and packaging.

```powershell
# Windows Pure-Go release build (~18.07 MiB, FP16 HDR + embedded DXBC shaders)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# Optional pure-Rust companion DLLs (aicsiy-raw.dll + aicsiy-thumb.dll)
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
- **Third-Party Notices**: The installer and portable ZIP include `THIRD-PARTY-NOTICES.txt` with Go component licenses. The Windows installer uses [Inno Setup](https://jrsoftware.org/isinfo.php).
- **UI Engine**: Built with [`egoist/mygo`](https://github.com/egoist/mygo).
- **Name Inspiration**: Named after r-906's *"あなたしか見えないの" (All I Can See Is You)*.
- **Sample Corpus**: High-resolution test media attributed in [testdata/samples/README.md](testdata/samples/README.md).
