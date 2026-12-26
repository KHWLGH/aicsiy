**English** | [简体中文](zh-CN.md)

# 1.3.0 - 2026-12-26

This release brings upgraded color and codec engines, overhauled Dual Compare and Gallery batch workflows, expanded Quick Edit and 12-tool annotation, broader desktop packaging, and stability and performance improvements (see the [User Guide](../../docs/GUIDE.md) and [Development Guide](../../docs/DEVELOPMENT.md)).

## Added

- **Dual Compare Overhaul (4 Layouts & Dedicated Shortcuts)**: Added **Top / Bottom** and real-time **Pixel Diff Heatmap** (`Shift+D`, rendering `|A - B| × 4`) alongside Side-by-Side and Split Curtain, plus compare shortcuts `Q` (switch focus), `X` (swap A/B), `W` (cycle layout), `K` (toggle sync zoom), and `Shift+D` (diff heatmap).
- **Streamlined Gallery & Multi-Select Batch Operations**:
  - **Single-Row Toolbar & Dropdowns**: Replaced the two-row toolbar with a single bar featuring search and count on the left plus compact `Filter ▾` (type, thumbnail size, select all) and `Sort ▾` (6 modes incl. **Date Taken** and **Shuffle** / **Reshuffle**) dropdowns on the right; removed overlapping hover tooltips.
  - **Filter Syntax**: Combine tokens with filename search: `ext:cr3`, `ext:jpg,png`, `-ext:gif`, `type:raw`, `>4k`, `<1080p`, `w>2000`, `h>1000`.
  - **Multi-Select Batch Ops**: Added **Batch Rename** (`{name}`, `{n}`, `{n:03}`, `{date}` tokens, start number & live preview), **Batch Convert & Export** (format, quality, folder & privacy strip), **Batch Move to Trash**, and direct 2-up **Dual Compare**.
  - **Removed Heavy Features**: Removed Session Culling (Pick/Reject/stars), Quick Triage (`M` / 1–9), and 2×2 Quad Compare to keep the app lightweight.
- **Quick Edit, Custom Presets, `.cube` 3D LUT, Spot Heal & 12-Tool Annotate**:
  - **Grading & Retouching**: Expanded to **8-Band HSL** (adding `Purple` and `Magenta`) and **16 sliders** (adding `Denoise` and `Film Grain`) with click-to-type numeric entry; added **Custom Presets** (save/rename/delete/import/export with preview thumbnails), **`.cube` 3D LUT** loading with intensity control, non-destructive **Spot Heal** brush (scroll-adjusted radius), **Smart Trim**, and **Nearest-Neighbor** pixel-art export scaling.
  - **Export Frames, Watermarks & Size Estimate**: Save adds live output size estimation, per-save format/quality overrides, 3 **EXIF Photo Frames** (`Darkroom`, `Gallery White`, `Minimal Bar`), and 4-corner opacity-adjustable **Text Watermarks**.
  - **Annotate (`A`)**: Added **Spotlight (`G`)** (Rounded Rect / Ellipse with adjustable backdrop dim), single-key switching for all 12 tools, text alignment (`Left` / `Center` / `Right`), custom step counter start number, `Ctrl+D` layer duplication, and Arrow (`1px`) / `Shift+Arrow` (`5px`) nudging.
- **Reading, Measurement & Desktop Tools**:
  - **Split Eyedropper & Pixel Ruler (`Shift+I`)**: Separated into two dedicated tools — **Eyedropper** (`11×11` magnifier, 2-line color card, clickable `HEX | RGB | HSL`, 1px/10px arrow-key nudge, click/`Enter` copy) and **Pixel Ruler** (unobstructed canvas with no loupe, `Shift` 0°/45°/90° snap, draggable endpoints, click-to-copy badge, `Clear`/`Backspace`/`Delete`). Both support Space/middle-drag pan, scroll zoom, and right-click exit.
  - **Dual-Page Reading (`3`)**: Cycles Single Page, Dual Page (L → R), and Manga Dual Page (R → L), showing wide spreads solo automatically.
  - **System OCR & QR Scanner**: Native Windows 10/11 OCR plus a built-in QR code decoder (Versions 1–10, rotation/perspective & inverted codes, copy and open link).
  - **Inspector & Privacy Tools**: Added in-place **Basic EXIF Editor** (JPEG / PNG / WebP / TIFF date, description, artist, copyright), **RGB Parade** and histogram level hover readout, separate Shadow / Highlight clip indicators, **GPS Altitude & Map Jump** (OpenStreetMap / Google Maps / AMap), one-click **Export Without EXIF / GPS…**, Recent Files, `0.25x–2.0x` animation playback speed & PNG frame extraction, and Shuffle / Auto Pure Canvas slideshow options.
- **HDR, Pro Formats & Multi-OS Support**:
  - **UltraHDR JPEG & Apple HDR HEIC**: Full parsing and display-headroom-weighted HDR fusion for UltraHDR JPEG, Apple HDR HEIC, and Gain-Map AVIF.
  - **OpenEXR / PSD / BigTIFF**: Added PIZ, B44/B44A, and DWAA/DWAB OpenEXR decompression; upgraded PSD/PSB with 32-bit float HDR, white-matte cleanup, and visible-layer compositing fallback when saved without a composite preview; added 64-bit BigTIFF multi-page and EXIF/ICC support.
  - **Upgraded RAW Extension Library**: `aicsiy-raw.dll` now reuses unpacked RAW handles for faster upgrades (with cancellation, RCD & Fujifilm X-Trans demosaicing, DNG lens shading/tone curve, Adobe RGB output, and optional chroma denoise); macOS and Linux gain dynamic loading for `libaicsiy_raw.{dylib,so}`.
  - **Dual-Mode WebP & Full HDR Export**: Built-in pure-Go lossy **VP8** encoder (quality `<100` uses VP8; `100` or lossless uses **VP8L**); added 10-bit HDR HEIC / AVIF and lossless HDR JXL export with luminance metadata, plus ordered dithering for 16→8-bit down-exports.
  - **Lossless JPEG Rotation & Flip**: MCU-aligned Baseline JPEGs rotate/flip losslessly and reset Orientation to `1`; non-MCU or progressive JPEGs fall back safely to Orientation tags.
  - **Nested Archives & CJK Detection**: Transparently opens nested archives up to depth 2 with size/count limits and encrypted temp caches; added automatic CJK filename encoding detection with manual override (`Auto`, `UTF-8`, `GB18030`, `Shift-JIS`, `Big5`, `EUC-KR`, `CP437`) and custom 7-Zip / NanaZip CLI path.
  - **Multi-OS Display ICC**: Windows, macOS, and Linux all read live per-display ICC profiles with ICC v4 float support and GPU-accelerated display calibration.
  - **Native Windows ARM64 Installer**: Added `aicsiy-v*-windows-arm64-setup.exe` and ARM64 portable ZIP (`10.0.22000+`) with native ARM64 executable and extension DLLs, seamless migration from emulated x64 installs, 64-bit registry view safety, and blocked HTTPS-to-HTTP download redirects.
  - **macOS & Linux Desktop Support**: Added macOS Apple Vision / Linux `tesseract` OCR, multi-monitor wallpaper, CUPS printing, folder watching, single-instance IPC, `.icloud` placeholder hints, OS dark-mode detection, `⌘ Command` shortcut glyphs (incl. `Alt+` → `⌥`), platform-aware UI copy, macOS Dock icon and close-to-hide / Dock-reopen behavior, coalesced multi-file opening, unified macOS `.dmg` / `.tar.gz` packaging (all 37 image + 11 archive formats, macOS 13.0 minimum), and Linux `.AppImage` / `.tar.gz` packages (full 29-MIME `.desktop` integration and optional RAW library).

## Changed

- **Installers Recommended First**: Promoted Windows x64 and ARM64 installers ahead of portable ZIPs across READMEs, guides, release notes, asset ordering, and `SHA256SUMS.txt`.
- **Direct Official GitHub Releases Updates**: Removed third-party update mirrors; updates now check and download exclusively over HTTPS from official GitHub Releases with strict SHA-256 verification (aborting on mismatch).
- **Windows Security Hardening & Temp Cleanup**: Restricted system DLL loading to `System32` absolute paths to protect portable setups from DLL search-order hijacking; temporary files created for encrypted archives are wiped before exit.
- **Explorer Thumbnail Extension Overhaul**: Switched `aicsiy-thumb.dll` to on-demand streaming reads (removing eager 64 MiB buffering) for large PSD/EXR/DDS/KRA/RAW files; added DDS BC1–BC7/BC6H, 9-format RAW previews, and automatic handling of WebP / HEIC / AVIF / JXL on Win10/LTSC when system codecs are absent.
- **72-Shortcut Layout**: Consolidated shortcuts to **72** primary actions (60 customizable in Settings, 12 annotation tool keys configurable in `settings.json`, plus 13 built-in secondary shortcuts), with a collapsible toggle and conflict-override indicators.
- **Subtle Bottom Notifications**: Replaced stacked toasts with a single non-stacking bottom notice (`~1.6s` click-through for status, `~5s` click-to-copy and dismissible for errors) and silenced noisy toggle/navigation messages.
- **UI & Privacy Polish**: Added **Fit Height** and custom `%` input to the zoom popover, docked Gallery sorting cleanly at mid-desktop widths, and automatically stripped stale unedited embedded thumbnails from edited exports.

## Fixed

- **RAW Loading & Resource Lifecycle**: Fixed RAW livelock/cancellation races during rapid browsing and cross-platform texture disposal edge cases.
- **Compare & Interaction Polish**: Fixed Compare focus sync, zoom popover focus and trackpad inertia edges, rename/delete sync, and end-of-slideshow notices.
- **Thumbnail Color Sync & Cloud Isolation**: Refreshed thumbnails when display ICC profiles change and isolated cloud-placeholder previews so offline cloud/SMB folders cannot block local thumbnails.
- **Stability & Bounds Safety**: Fixed invalid floating-point propagation in ICC/LUT/JXL clamping and viewport math; hardened tar, HEIC/AVIF, and TIFF/EXIF bounds checks; fixed SVG region-render races; cleared stale caches on rename/delete and partial malformed config leaks; fixed auto-hide and Gallery shortcut modal guards, marquee cancellation cleanup, compare/wallpaper nil guards, encrypted-archive clipboard tracking, and save-size estimate caching.
- **Pre-Release Hardening**: Fixed bitmap disposal races and unpatched build compatibility; cleaned up Eyedropper/Ruler labels and unused localization entries; fixed the Crop `Smart Trim` button overlapping its divider; reset Settings scroll position per category; condensed verbose profile names in the Compare Inspector; improved macOS registration refresh and Finder reveal behavior; guarded multi-file open coalescing during shutdown; canceled stale full-res Eyedropper decodes on image switch; prevented Eyedropper shortcuts from intercepting keys in Pure Canvas; required absolute paths for custom RAW library overrides; and validated the architecture flag in the macOS packager.

## Performance & Maintenance

- **On-Demand Large Image Decoding & Async Tiling**: Large static images (`>4.5MP`) decode at viewport size first to sharply lower memory usage and upgrade to full resolution only on zoom, edit, or pixel sampling (with pure-Go JPEG/BMP fallback on macOS/Linux); added background raster/SVG tiling, HDR linear mipmaps, and idle GPU VRAM reclamation.
- **Faster Folder Watching & Sorting**: Switched Windows folder watching to handle-free Shell push notifications (skipping network shares), precomputed sort keys to cut OS syscalls, and reduced thumbnail cache lock contention.
- **Precompiled Shaders & Cross-Platform Graphics**: Precompiled all **6** GPU shaders (adding the diff heatmap shader; `55.5 KiB` compressed bytecode total) and expanded macOS Metal / Linux OpenGL support for high-bit-depth textures, hardware linear sampling, and idle cleanup.
- **Binary Sizes & Verification**: Windows x64 `aicsiy.exe` is **`20.77 MiB`** (below the 30 MiB cap), `aicsiy-raw.dll` is **`6.17 MiB`**, and `aicsiy-thumb.dll` is **`4.65 MiB`**; expanded automated tests and refreshed all 21 rendered screenshots.
