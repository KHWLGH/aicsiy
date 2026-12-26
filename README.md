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
  <sub><strong>120Hz Quick Edit &amp; Split Compare (<code>E</code>)</strong> — 16 live GPU grading sliders, custom presets &amp; <code>.cube</code> 3D LUTs, Tone Curves, 8-Band HSL, Spot Heal, and draggable curtain compare.</sub>
</p>

<p align="center">
  <img src="docs/screenshots/en/crop.webp" alt="Crop and 3D Rotary Straighten Tick Wheel" width="100%" />
  <br />
  <sub><strong>Rotary Tick Wheel &amp; 3-Card Crop (<code>C</code>)</strong> — Cylindrical rotary straighten dial, Straighten Ruler, 3D keystone correction, Smart Trim, and Export Size resize.</sub>
</p>

> More screenshots in the **[User Guide](docs/GUIDE.md#workspace-and-editing)**: [Light Theme](docs/GUIDE.md#darkroom-viewer) · [Dual Compare](docs/GUIDE.md#dual-compare) · [Pure Canvas](docs/GUIDE.md#pure-canvas-mode) · [Pro Inspector & RAW](docs/GUIDE.md#pro-inspector) · [12-Tool Annotate](docs/GUIDE.md#12-tool-annotate-workspace) · [Gallery & Batch Ops](docs/GUIDE.md#gallery-batch-ops-and-safe-saving) · [6-Pane Settings](docs/GUIDE.md#6-pane-settings-center) · [Archive Browsing](docs/GUIDE.md#archive-browsing)

## Why aicsiy

- **Zero-Occlusion Fluent 2 Studio**: Native Dark / Light / Follow-System themes with Windows 11 DWM rounded frames, glare-free GPU **Fluent 2 Acrylic** popovers, solid WinUI 3 dialogs, System/Custom accent colors, chromeless empty canvas, zero-shift bottom bar, idle auto-hide (`2.2s`), and edge-to-edge **Pure Canvas (`Tab`)**.
- **37 Viewing & 11 Export Formats**: Includes fast multi-core camera RAW (`aicsiy-raw.dll`, ABI v4 RCD / X-Trans Markesteijn / DNG dual-illuminant & HueSatMap / Display P3 & Adobe RGB / 16-bit, plus cross-platform `purego` loading on macOS/Linux), AVIF/HEIC/JXL, OpenEXR (incl. PIZ/B44/DWA), layered PSD/PSB, BigTIFF, async tiled SVG, animated WebP/GIF/APNG (`0.25x–2.0x` speed & PNG frame extraction), pure-Go lossy `VP8` & lossless `VP8L` WebP, 16-bit HDR PNG / 10-bit HDR HEIC·AVIF·JXL, true lossless JPEG 8×8 DCT transforms, and lossless in-place EXIF editing ([Formats & HDR Reference](docs/GUIDE.md#formats-raw-and-hdr)).
- **Native FP16 HDR & Color Accuracy**: Direct3D 11 FP16 scRGB output for OpenEXR, PQ/HLG, **UltraHDR JPEG**, **Apple HDR HEIC**, and ISO 21496-1 Gain-Map AVIF; live multi-OS display ICC (Windows WCS, macOS CoreGraphics, Linux X11/colord), full ICC v4 `mAB`/`mBA`/`mpet`, ISO 18619 BPC, GPU Display ICC 3D LUTs, and linear-light Lanczos mipmaps.
- **120Hz Quick Edit, Crop & 12-Tool Annotate**: Same-window 16-slider GPU grading (incl. Denoise & Film Grain), **Custom Presets**, **`.cube` 3D LUTs**, Tone Curves, **8-Band HSL**, non-destructive Spot Heal, cylindrical rotary straighten tick wheel, Smart Trim, EXIF Photo Frames & Corner Watermarks, **12 markup tools** (adding Spotlight & dedicated single-key tool shortcuts), and atomic overwrite guards.
- **Dual Compare (`C`)**: Side-by-Side, Top-Bottom, Split Curtain, and **Pixel Diff Heatmap (`Shift+D`, `compareDiff` GPU shader)** with normalized Fit-relative Sync Zoom & Pan, Hold-`\` Flicker peek, Inspector A/B specs diff, and read-only safeguards.
- **Streamlined Gallery & Batch Ops (`G`)**: Single-row 40px top bar with live search + count on the left and two compact dropdowns (`Filter ▾` for type/thumbnail size/select all & `Sort ▾` for 6 sort modes + asc/desc/reshuffle) on the right, composable filter syntax (`ext:`, `type:`, `>4k`, `<1080p`), and multi-select Batch Pattern Rename/Convert/Trash/Dual Compare.
- **Inspection, Reading & Quiet HUD Notifications**: Split **Eyedropper (`11×11` loupe, clickable `HEX`/`RGB`/`HSL`, arrow-key nudge)** & **Pixel Ruler (unobstructed canvas, `Shift` 0°/45°/90° snap, draggable endpoints, click-to-copy badge, right-click exit)** (`Shift+I`), **Dual-Page Comic/Manga Reading (`3`, LTR & Manga RTL with auto-solo spreads)**, native **System OCR** (Windows WinRT, macOS Apple Vision, Linux `tesseract`) & pure-Go **QR Code Scanner**, Inspector RGB Parade & GPS map jump, Recent Files, **quiet bottom-center single-slot HUD notices** (`1.6s` non-blocking / `5s` copyable errors, zero stacking), and **2-level nested archives with CJK multi-encoding detection** ([Archive Browsing](docs/GUIDE.md#archive-browsing)).
- **Everyday Desktop Ergonomics & Security**: Fast `LCMapStringEx` logical sorting (pure-Go fallback on Unix), zero-lock folder watching (`SHChangeNotifyRegister` / `kqueue` / `inotify`), native OLE drag-out, OneDrive/iCloud cloud-placeholder detection, optional Windows Explorer thumbnail extension (`aicsiy-thumb.dll` streaming Seek for PSD/EXR/DDS BC1–BC7·BC6H/TGA/QOI/KRA/SVG/RAW & conditional Win10/LTSC WebP/HEIC/AVIF/JXL), Linux `.desktop` integration, in-app **Custom UI Scale (`75%–200%`)**, interactive multi-monitor **Desktop Wallpaper Crop & Framing** (Windows COM / macOS CoreGraphics + `osascript` / Linux `xrandr` + DE auto-detect), CUPS printing on macOS/Linux, official GitHub Releases HTTPS direct fail-closed SHA-256 updates (**Settings → About**), `System32` DLL search-path hardening, and **72 shortcuts** ([Shortcuts Reference](docs/GUIDE.md#keyboard-and-mouse-shortcuts)).
- **Pure-Go Single Binary & Size Discipline**: Main `aicsiy.exe` is built with `CGO_ENABLED=0` and zero C/C++ runtime dependencies (**`20.77 MiB`** on Windows x64 with **6** embedded precompiled DXBC shaders and zero runtime `d3dcompiler_47.dll`); optional pure-Rust companion DLLs (`aicsiy-raw.dll` **`6.17 MiB`**, `aicsiy-thumb.dll` **`4.65 MiB`**) use OS/UCRT-only imports. All release builds enforce a **30 MiB** cap per executable ([Performance & Visual Verification](docs/PERFORMANCE.md)).

## Download

Get the latest builds from **[GitHub Releases](https://github.com/KHWLGH/aicsiy/releases/latest)** (recommended **Windows 10/11 Installer** for x64 & ARM64, plus portable ZIPs and macOS/Linux packages; *[build from source](docs/DEVELOPMENT.md#prerequisites--builds)*).

| Package | Artifact | Notes |
| :--- | :--- | :--- |
| **Windows x64 Installer** *(Recommended)* | `aicsiy-v*-windows-amd64-setup.exe` | Recommended for most Windows PCs. The theme-aware Inno Setup 7 wizard upgrades running instances gracefully via Windows Restart Manager, installs for one or all users, adds aicsiy to **Open With** / **Default Apps**, supports seamless in-app updates, and optionally enables `aicsiy-thumb.dll` Explorer thumbnails (PSD/EXR/DDS/TGA/QOI/KRA/SVG/RAW & conditional Win10/LTSC WebP/HEIC/AVIF/JXL). |
| **Windows ARM64 Installer** *(Recommended for ARM)* | `aicsiy-v*-windows-arm64-setup.exe` | Native ARM64 Inno Setup 7 installer for Windows 11 on ARM (`10.0.22000+`) — installs into native 64-bit `Program Files` and Registry with native ARM64 `aicsiy.exe`, `aicsiy-raw.dll`, and `aicsiy-thumb.dll`, migrates cleanly from emulated x64 installs, supports Restart Manager upgrades, **Open With** / **Default Apps**, and Explorer thumbnails. |
| **Windows x64 Portable ZIP** | `aicsiy-v*-windows-amd64-portable.zip` | Zero-install portable alternative. Includes `portable.txt` and `aicsiy-raw.dll` beside `aicsiy.exe` so `settings.json`, `presets/`, temporary `updates/` downloads (auto-cleaned after updates), and `logs/` stay local (all 6 DXBC shaders are embedded in the binary) with zero `%APPDATA%` / `%LOCALAPPDATA%` writes. |
| **Windows ARM64 Portable ZIP** | `aicsiy-v*-windows-arm64-portable.zip` | Zero-install portable alternative for Windows on ARM with `portable.txt`, optional ARM64 companion DLLs, and license notices. |
| **macOS Packages** | `aicsiy-v*-darwin-{arm64,amd64}.dmg` / `aicsiy-darwin-{arm64,amd64}.tar.gz` | Pure-Go `.app` bundle for macOS 13+ (ad-hoc signed/unnotarized; allow on first launch via Privacy & Security or `xattr -dr com.apple.quarantine`) with `⌘ Command` shortcuts, Apple Vision OCR, CoreGraphics ICC & multi-monitor wallpaper, `kqueue` watching, Unix-socket single instance, `.icloud` detection, and CUPS printing. |
| **Linux Packages** | `aicsiy-v*-linux-{amd64,arm64}.AppImage` / `aicsiy-linux-{amd64,arm64}.tar.gz` | Pure-Go desktop builds with `.desktop` integration, `inotify`+`epoll` watching, Unix-socket single instance, X11/`colord` ICC, optional `tesseract` OCR / CUPS `lp` / `xrandr` wallpaper, and GTK 3 / OpenGL rendering. |
| **SHA-256 Checksums** | `SHA256SUMS.txt` | Verification hashes for all release packages (verify SHA-256 if unsigned Windows builds trigger SmartScreen). |

## Documentation

| Document | What You Will Find |
| :--- | :--- |
| **[User Guide & Reference](docs/GUIDE.md)** | Installer & portable setup, all workspace modes (Dual Compare, Gallery, Batch, OCR/QR, Dual-Page, 12-Tool Annotate), nested archives, 37+11 formats, HDR/ICC, and all 72 shortcuts & gestures |
| **[Architecture & Development](docs/DEVELOPMENT.md)** | Full tech stack, rendering pipeline, 6 precompiled Kage shaders, RAW ABI v4, multi-OS ICC/patches, security hardening, build/tests & release workflow |
| **[Performance & Visual Verification](docs/PERFORMANCE.md)** | `v1.2.0` vs `v1.1.6` RAW/thumbnail/grading/CIEDE2000 benchmarks plus historical memory/VRAM baselines, visual equivalence & binary sizes |
| **[Changelog](CHANGELOG.md)** | Bilingual release index — latest **[1.3.0](changelog/1.3.0/en-US.md)** · [简体中文](changelog/1.3.0/zh-CN.md) · [Unreleased](changelog/unreleased/en-US.md) |
| **[Test Sample Corpus](testdata/samples/README.md)** | 28 high-resolution CC0 / Public Domain / BSD-3-Clause format samples with source attribution |

## Build from Source

Built with **Go 1.27+** (`CGO_ENABLED=0`), [`egoist/mygo`](https://github.com/egoist/mygo), **6 Precompiled Kage GPU Shaders**, **Direct3D 11 FP16 HDR**, and **Windows DWM Fluent 2 & WIC** — requiring zero C/C++ toolchains. See **[Architecture & Development](docs/DEVELOPMENT.md)** for the full codec breakdown, cross-platform builds, shader regeneration, headless D3D11 screenshots, and packaging.

```powershell
# Windows Pure-Go release build (~20.77 MiB, FP16 HDR + 6 embedded DXBC shaders)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# Optional pure-Rust companion DLLs (aicsiy-raw.dll 6.17 MiB + aicsiy-thumb.dll 4.65 MiB)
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
- **Third-Party Notices**: Windows installers and portable ZIPs include `THIRD-PARTY-NOTICES.txt` covering Go components and optional companion libraries (`aicsiy-raw.dll` / `aicsiy-thumb.dll`); macOS and Linux packages bundle `THIRD-PARTY-NOTICES.txt` with `libaicsiy_raw.{dylib,so}` notices inside each archive. The Windows installer uses [Inno Setup](https://jrsoftware.org/isinfo.php).
- **UI Engine**: Built with [`egoist/mygo`](https://github.com/egoist/mygo).
- **Name Inspiration**: Named after r-906's *"あなたしか見えないの" (All I Can See Is You)*.
- **Sample Corpus**: High-resolution test media attributed in [testdata/samples/README.md](testdata/samples/README.md).
