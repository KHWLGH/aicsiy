**English** | [简体中文](zh-CN.md)

# 1.0.0 - 2026-12-13

First public release of **aicsiy** — a zero-occlusion native GPU darkroom image viewer and 120Hz quick-edit workstation built in pure Go (`CGO_ENABLED=0`) with zero C/C++ runtime dependencies and an ~16.85 MiB standalone Windows x64 executable ([User Guide](../../docs/GUIDE.md)).

## Added

### Studio Darkroom Interface & Viewing Experience

- **Unified Studio Darkroom & Fluent 2 Acrylic chrome**: Symmetric 40px docked top/bottom bars, mathematically centered flush workspace tabs (`Gallery | View | Edit`), chromeless empty canvas, full-window Light Table Gallery, 3-band desktop confirmation dialogs, and a full-window 6-pane Settings Center (`General`, `Appearance`, `Viewing`, `Export`, `Shortcuts`, `About`) with Follow-System / Custom accent colors, live English / Simplified Chinese switching, and `Reduce Transparency` / `Increase Contrast` accessibility toggles.
- **Three darkroom backdrops & single-pass GPU Acrylic**: Includes `System Mica` (Windows 11 DWM Mica / macOS Vibrancy), photo-reactive Oklab `Ambient Glow`, and color-neutral `Studio Matte`; floating overlays, filmstrip, and popovers use a single-pass GPU `fluentAcrylic` shader, paired with idle auto-hide chrome (`2.2s` idle / `0.6s` pointer leave without shifting the canvas).
- **Zero-occlusion Pure Canvas & viewing ergonomics**: Edge-to-edge Pure Canvas mode (`Tab`, hover-reveal `<` / `>` and window buttons), `F11` Fullscreen with `Esc` exit, Fit-Width long-image mode (`2`), no-upscale small-image Fit, Lock Zoom & Pan (`L`), Light/Dark transparency checkerboard (`Shift+G`), persisted `Always on Top`, slideshow, mouse side-button and two-finger horizontal touchpad navigation, and 52 customizable keyboard shortcuts ([Shortcuts Reference](../../docs/GUIDE.md#keyboard-and-mouse-shortcuts)).

### 37 Viewing Formats, Native FP16 HDR & Color Management

- **37 extensions with zero C/C++ dependencies**: Covers common raster formats (PNG, APNG, JPEG, WebP, GIF, BMP, DIB, TIFF, ICO, CUR), async tiled sharp SVG, next-gen formats (AVIF, HEIC, HEIF, JPEG XL), professional formats (Photoshop PSD, OpenEXR, DDS, TGA, QOI, Krita KRA, JPEG XR), and 9 camera RAW formats (DNG, CR2, CR3, NEF, ARW, RAF, ORF, RW2, PEF); includes O(1)-RAM streaming animated WebP, animation pixel-bomb caps, and zero-clone async multi-page TIFF stepping ([Formats, RAW and HDR](../../docs/GUIDE.md#formats-raw-and-hdr)).
- **Progressive full-sensor camera RAW**: Displays embedded previews immediately on Windows and seamlessly upgrades in-place to full-resolution sensor development via Windows WIC / Microsoft Raw Image Decoder (automatically falling back to camera-embedded previews on macOS and Linux).
- **Native Windows FP16 HDR & multi-monitor ICC**: Drives a Direct3D 11 FP16 scRGB swap chain via a lean local patch to render linear OpenEXR, CICP PQ/HLG (PNG / HEIC / AVIF / JXL), and ISO 21496-1 Gain-Map AVIF directly on GPU; supports dynamic HDR/SDR monitor switching, live per-monitor Windows ICC profiles, SDR CICP Display P3 / BT.2020 conversion, and CPU-graded preview fallback when hardware GPU acceleration is unavailable.

### Read-Only Archive Browsing

- **Built-in & extended archive formats**: Browse ZIP / CBZ and TAR / TAR.GZ (`.tgz`) / TAR.BZ2 (`.tbz2`) out of the box with zero external dependencies; installing 7-Zip or NanaZip automatically adds 7z / CB7, RAR / CBR, TAR.XZ / TAR.ZST, and password-protected archives ([Archive browsing](../../docs/GUIDE.md#archive-browsing)).
- **Chapter sorting, cancellation & encrypted isolation**: Loads archive listings asynchronously with `Esc` cancellation and `F5` refresh (preserving unlocked session passwords), sorts nested directories in natural chapter order, enforces case-sensitive entry identity on Windows, encrypts solid-archive spill caches with AES-256-GCM, cleans up temporary encrypted print files on exit, and saves Quick Edit outputs cleanly outside the archive.

### 120Hz Quick Edit, Crop, 11-Tool Annotate & Pro Inspector

- **Same-window 120Hz Quick Edit (`E`)**: Focused single-image editing for the active frame/page with 14 live GPU light/color/detail sliders, RGB & Luma monotone cubic Tone Curves, 6-Band HSL Color Mixer, 7 adjustable-intensity film presets, cross-image recipe copy/paste (`Ctrl+Shift+C/V`), clipping warnings (`J`), split-curtain compare, and hold `\` to preview the original.
- **Crop & Geometry (`C`)**: Borderless 3D cylindrical rotary straighten tick wheel, Straighten Ruler, 3D perspective keystone correction, 90° lossless/raster rotation and flips, aspect presets, and undoable Export Size resizing.
- **Dedicated 11-tool Annotate workspace (`A`)**: Select/Pan, Arrow, Line, Rectangle, Ellipse, Pen, Highlighter, Step Counter, multiline inline Text (with searchable CJK/EN system font picker), 3-shape × 3-mode Mosaic (including scene-linear HDR mosaic), 120Hz dual-mode Eraser, HSV/Hex color picker, and drag-reorderable layers.
- **Pro Inspector (`I`)**: Live 128-bin RGB/Luma histogram with tonal telemetry, Oklab K-Means++ 5-swatch palette, and click-to-copy image specs and EXIF / GPS / IPTC / XMP metadata.
- **Safe Save & 11 export formats**: Promotes **Save As...** as the primary action and guards read-only, animated, multi-page, HDR, clipboard, and archive sources against accidental overwrite; supports per-save EXIF/GPS privacy stripping, atomic temp-file writes, graceful exit save flushing, and export to PNG, JPEG, lossless `VP8L` WebP, 16-bit BT.2020/PQ HDR PNG, AVIF, HEIC, TIFF, BMP, ICO, TGA, QOI, and crisp upscaled raster output for small SVGs.

### Performance Architecture & Desktop Integration

- **Precompiled shaders & bounded GPU cache**: Embeds 5 precompiled Kage shaders (`present`, `hdr_present`, `grade`, `fluentAcrylic`, `alphaGrid`) with DEFLATE-compressed HLSL / D3D11 bytecode, paired with a `960 MiB` `RingCache` (`GOGC=200`, `GOMEMLIMIT=1.5GiB`), directional `[+1..+4, -1..-2]` prefetch, 320-slot true-LRU `ThumbStore`, persistent Windows WIC COM 256-row strip decoding pool, `OpenPathsFast` instant single-file opening in huge directories, and OneDrive cloud-placeholder safety ([Architecture & Development](../../docs/DEVELOPMENT.md)).
- **Everyday desktop workflow**: Explorer-exact `StrCmpLogicalW` Pinyin sorting, native OLE drag-out with thumbnail preview from the topbar filename, `F2` rename, Recycle Bin and `Shift+Delete` permanent delete confirmation with watcher debounce, multi-instance windows (`Ctrl+N`) with per-session named-pipe IPC and burst open coalescing, Windows Print & Set Wallpaper (with HDR/CMYK SDR conversion), JumpList, live-PID multi-instance crash logging, and manual-only Update Check in **Settings → About** (zero background telemetry).

### Portable Mode, Distribution & Verification

- **True Portable Mode**: Placing `portable.txt` next to `aicsiy.exe` keeps `settings.json`, the `ShaderCache/` DXBC shader cache, and `logs/` strictly inside the application directory with zero `%APPDATA%` / `%LOCALAPPDATA%` writes.
- **Cross-platform packages & licensing**: Licensed under MIT ([LICENSE](../../LICENSE)) with bundled `THIRD-PARTY-NOTICES.txt` and `SHA256SUMS.txt`; ships a Windows x64 Inno Setup 7.1.1 installer (native light/dark wizard, `/CURRENTUSER` & `/ALLUSERS` modes, unified `HKCU`/`HKLM` association registration for 37 extensions), Windows x64 & arm64 portable ZIPs, experimental Linux / macOS `tar.gz` archives, and multi-file Winget manifests.
- **Automated CI & Release checks**: GitHub Actions verifies Windows (default, precompiled-shader, and HDR test suites plus unattended install, upgrade, file-association, and uninstall tests), Linux (`xvfb` tests plus real-window sample launch check), and macOS builds and tests.
