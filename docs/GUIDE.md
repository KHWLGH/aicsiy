[← aicsiy](../README.md) · **User Guide** · [Development](DEVELOPMENT.md) · [Performance](PERFORMANCE.md) · [Changelog](../CHANGELOG.md) | [简体中文](GUIDE.zh-CN.md)

# User Guide & Reference

[Getting Started](#getting-started) · [Workspace & Editing](#workspace-and-editing) · [Archive Browsing](#archive-browsing) · [Formats, RAW & HDR](#formats-raw-and-hdr) · [Keyboard & Mouse Shortcuts](#keyboard-and-mouse-shortcuts)

**aicsiy** brings viewing, EXIF and color inspection, grading, cropping and annotation into one window, adapting rendering pace to native high-refresh displays (120 Hz / 144 Hz / 240 Hz+). Actual frame rates depend on the display, GPU and image workload.

## Getting Started

| Launch Option | How to Use |
| :--- | :--- |
| **Portable Mode** | Extract `aicsiy-v*-windows-amd64-portable.zip` and keep `portable.txt` (and optional `aicsiy-raw.dll`) next to `aicsiy.exe`. Stores `settings.json`, temporary `updates/` downloads (auto-cleaned after updates), and `logs/` locally (all 5 DXBC shaders are embedded in release builds with no disk shader cache required) with zero `%APPDATA%` / `%LOCALAPPDATA%` writes. |
| **Installer** | Run `aicsiy-v*-windows-amd64-setup.exe` for one or all users; upgrades automatically close running `aicsiy.exe` instances gracefully via Windows Restart Manager. You can add aicsiy to **Open With** / **Default Apps** and optionally enable Explorer thumbnails (`aicsiy-thumb.dll`) for PSD/EXR/DDS/TGA/QOI/KRA/SVG (and JXL when absent). To make it your default viewer, select it in Windows **Default Apps**. |
| **Command Line** | `aicsiy.exe "D:\Photos\IMG_001.CR3"` loads the selected photo while scanning its folder in the background. You can also pass a folder or multiple photo paths. |

## Workspace and Editing

[Darkroom Viewer](#darkroom-viewer) · [Dual-Image Compare](#dual-image-compare) · [Pure Canvas](#pure-canvas-mode) · [Pro Inspector](#pro-inspector) · [Quick Edit](#120hz-quick-edit) · [Crop & Dial](#crop-and-straighten-dial) · [Annotate](#11-tool-annotate-workspace) · [Gallery & Save](#gallery-grid-and-safe-saving) · [Settings](#6-pane-settings-center)

### Darkroom Viewer

<p align="center">
  <img src="screenshots/en/viewer.webp" alt="Fluent 2 Dark Theme Viewer" width="100%" />
  <br />
  <sub><strong>Fluent 2 Desktop Viewer (Dark Theme)</strong> — Follow-System / Dark / Light themes, symmetric 40px seamless bars, centered workspace tabs, zero-shift bottom navigation, floating filmstrip (<code>T</code>), and idle auto-hide chrome.</sub>
</p>

<p align="center">
  <img src="screenshots/en/viewer-light.webp" alt="Fluent 2 Light Theme Viewer" width="100%" />
  <br />
  <sub><strong>Fluent 2 Desktop Viewer (Light Theme, cycle with <code>B</code>)</strong> — Neutral daylight canvas (<code>#F3F3F5</code>), native Windows 11 light rounded frames, and high-contrast controls.</sub>
</p>

- **Unified 40px Seamless Top Bar**: Draggable file identity on the left (click to open **Command Palette** `Ctrl+K`; accent dot marks unsaved edits; `index/total` counter & HDR badge), mathematically centered flush workspace tabs (**Gallery `G`** · **View** · **Edit `E`**), and **Dual-Image Compare (`C`)**, **Inspector (`I`)**, **Settings (`Ctrl+,`)** (with a subtle dot when an update is found) & Windows 11 Snap-Layouts window controls on the right (adapting automatically to native macOS traffic lights / Linux CSD).
- **Symmetric 40px Zero-Shift Bottom Bar**: Dimensions, format badge, and left-anchored inline animation / multi-page controls (`Space`, `,`, `.`) on the left so the mathematically centered Previous / Next navigation + CW/CCW `90°` preview rotation cluster never shifts across formats; continuous logarithmic zoom slider, percentage popover, **Bottom Filmstrip (`T`)**, and **Pure Canvas (`Tab`)** on the right.
- **Floating Filmstrip & Chromeless Empty Canvas**: Press `T` to reveal the floating filmstrip tray (which auto-collapses smoothly when zooming in); opening with no image shows a clean chromeless canvas ready for drag-and-drop or `Ctrl+V` paste.
- **Auto-Hide Toolbar When Idle**: Enabled by default in **Settings → Viewing**. Fades chrome cleanly after `2.2s` of pointer stillness (`0.6s` after leaving the window) without changing `SafeInsets` or image scale.
- **Viewing Aids**: **Fit Width (`2`)** for vertical long images with wheel scroll, **Lock Zoom & Pan (`L`)** across switches, and **Light/Dark Transparency Grid (`Shift+G`)**.

### Dual-Image Compare

<p align="center">
  <img src="screenshots/en/compare.webp" alt="Read-Only Dual-Image Compare with Inspector A/B Diff" width="100%" />
  <br />
  <sub><strong>Read-Only Dual-Image Compare (<code>C</code>)</strong> — Side-by-Side &amp; Split Curtain layouts, Fit-relative Sync Zoom &amp; Pan, Hold-<code>\</code> Flicker peek, theme-aware filmstrip A/B badges, and Inspector A/B specs diff.</sub>
</p>

- **Quick Entry**: Open from the Level-1 Inspect context menu, press **`C`**, click the top-bar Compare icon, **`Ctrl+Click`** another filmstrip thumbnail, right-click any item in the Filmstrip or Gallery (**Compare with Current**), or run it from the Command Palette (`Ctrl+K`).
- **Side-by-Side & Split Curtain**: Compare two images side by side (with a subtle divider stopping cleanly above the filmstrip and a calm empty Slot B prompt on single-image folders) or drag the Split Curtain handle. Both panes accept independent drag-and-drop replacement, independent arrow-key stepping on the focused slot, and live animated image playback/frame-stepping (GIF / APNG / animated WebP, AVIF, HEIF, JXL via `Space`, `,`, and `.`, synchronized across both slots while Sync Lock is enabled).
- **Sync Lock & Flicker Peek**: Fit-relative **Sync Zoom & Pan** stays enabled by default (toggleable) and transfers smoothly across Side-by-Side ↔ Split Curtain. **Hold `\`** to peek at the opposite image in-place inside the focused pane (or full-frame in Split Curtain).
- **Inspector A/B Diff & Read-Only Safety**: Expanding **Inspector (`I`)** adds an A/B focus capsule and a compact specs diff card (resolution, file size with signed `%` delta, format / color profile). Compare mode is strictly read-only (`Delete`, `Shift+Delete`, `F2` rename, and slideshow are disabled; the slot-aware right-click menu exposes Replace, Copy, Show in Folder, layout toggle, Swap, Sync, View, and Exit).

### Pure Canvas Mode

<p align="center">
  <img src="screenshots/pure-canvas.webp" alt="Pure Canvas Mode" width="100%" />
  <br />
  <sub><strong>Pure Canvas Mode (<code>Tab</code>)</strong> — Hides all bars, filmstrip, and window controls edge-to-edge on a distraction-free theme-matched canvas.</sub>
</p>

Press **`Tab`** to hide the top/bottom bars, filmstrip, slideshow HUD, and window controls edge-to-edge on a distraction-free backdrop following the active Dark (`#121214`) or Light (`#EFEFF2`) theme — *All I Can See Is You*. Move the cursor to the bottom edge to reveal the floating acrylic exit bar, or top-right for window controls.

### Pro Inspector

<p align="center">
  <img src="screenshots/en/inspector.webp" alt="Pro Inspector with Full-Sensor Canon CR2 RAW" width="100%" />
  <br />
  <sub><strong>Pro Inspector &amp; Full-Sensor RAW (<code>I</code> / <code>Alt+Enter</code>)</strong> — 128-bin RGB/Luma histogram, Oklab 5-swatch palette, 3×2 specs, and full EXIF.</sub>
</p>

- **128-Bin Histogram (`ALL / L / R / G / B`)** displays `Avg Luma`, `Shadows %`, and `Highlights %` as you adjust color.
- **Oklab 5-Swatch Palette**: Perceptual K-Means++ palette in Oklab space; click any swatch to copy its Hex value.
- **Click-to-Copy Specs & Full EXIF**: Copies `Dimensions`, `Megapixels`, `Format`, `Color Space`, `File Size`, `VRAM / RAM`, `Aspect Ratio`, `Alpha Channel`, `Density`, `Modified`, full Camera EXIF (`Aperture`, `Shutter`, `ISO`, `Focal`, `35mm Equiv`, `Exposure Bias`, `White Balance`, `Metering`, `Camera`, `Lens`, `Captured`, `Software`, `Artist`, `GPS Coords`), and provides **Reveal in Explorer**.

### 120Hz Quick Edit

<p align="center">
  <img src="screenshots/en/quickedit.webp" alt="120Hz Quick Edit and Split Curtain Compare" width="100%" />
  <br />
  <sub><strong>120Hz Quick Edit &amp; Split Compare (<code>E</code>)</strong> — Live GPU grading sliders, film presets, Tone Curves, 6-Band HSL, and draggable curtain compare.</sub>
</p>

Morphs in place (`E`) into a unified **Adjust**, **Crop (`C`)**, and **Annotate (`A`)** workspace with full Undo (`Ctrl+Z`), Redo (`Ctrl+Y` / `Ctrl+Shift+Z`), and **Edit History** timeline jumping:

- **14 GPU Sliders in Semantic Cards (`grade.kage`)**: Grouped into tonal cards — **Light** (`Sliders` / `Curve` inline switch: `Exposure` `-2..+2 EV`, `Contrast`, `Highlights`, `Shadows`, `Whites`, `Blacks`), **Color** (`Global` / `HSL` inline switch: `Warmth`, `Tint`, `Vibrance`, `Saturation`), and **Detail** (`Clarity`, `Dehaze`, `Sharpness`, `Vignette`).
- **Filter Presets (`0%–100%` Intensity)**: `Original`, `Vivid`, `Golden`, `Nordic`, `Mono`, `Punchy`, `Fuji`, and `Cinema`.
- **Tone Curves & 6-Band HSL**: Monotone cubic spline curves (`Master`, `R`, `G`, `B`) on a 256×1 GPU LUT with **horizontal and vertical dragging for both black/white-point endpoints and interior knots** (double-click resets/removes a knot), plus Hue/Saturation/Luminance for `Red`, `Orange`, `Yellow`, `Green`, `Aqua`, `Blue`.
- **Calibration & Compare**: `Auto` enhance, `Picker` neutral-gray white balance, clipping warning (`J`), draggable Split Curtain Compare, **Hold `\`** Original preview, and recipe copy/paste (`Ctrl+Shift+C` / `Ctrl+Shift+V`).

### Crop and Straighten Dial

<p align="center">
  <img src="screenshots/en/crop.webp" alt="Crop Sidebar and 3D Rotary Straighten Tick Wheel" width="100%" />
  <br />
  <sub><strong>Rotary Tick Wheel &amp; 3-Card Crop (<code>C</code>)</strong> — Borderless cylindrical straighten dial, Straighten Ruler, 3D keystone correction, and Export Size resize.</sub>
</p>

- **3D Cylindrical Rotary Tick Wheel**: Embedded directly inside the docked 52px Crop console to scrub **Straighten (`-45° .. +45°`)** or switch to **Vertical / Horizontal Perspective (`±30`)** 3D keystone correction, with foreshortened perspective ticks, zero-snap, and double-click reset.
- **Straighten Ruler (`Level`)**: Drag along any horizon or vertical line on canvas to auto-level.
- **3 Grouped Crop Cards**:
  1. **Aspect**: 3×4 borderless tonal matrix (`Free`, `Orig`, `1:1`, `16:9`, `4:3`, `3:2`, `4:5`, `5:4`, `21:9`, `2.35:1`, `A4`, `Custom`) + portrait/landscape **Swap (`X`)** + custom `W:H`.
  2. **Dimensions & Export Size**: Exact pixel crop inputs with optional lock + collapsible **Export Size (`Resize`)** tracked in Undo history.
  3. **Grid & Framing**: `Thirds`, `Golden`, `Spiral` (`Shift+O` quadrant flip), `Diag`, `Cross`, `Off` (`O` cycle) + `Center`, `Fill Canvas`, and non-destructive `Full Image` bounds reveal.

### 11-Tool Annotate Workspace

<p align="center">
  <img src="screenshots/en/annotate.webp" alt="11-Tool Annotate Workspace" width="100%" />
  <br />
  <sub><strong>11-Tool Annotate Workspace (<code>A</code>)</strong> — Arrows, shapes, step counters, searchable CJK/EN system-font text, 3×3 privacy mosaic, dual eraser, and layers.</sub>
</p>

- **Tools**: `Select / Pan`, `Arrow`, `Line`, `Rectangle`, `Ellipse`, `Freehand Pen`, `Highlighter`, `Step Counter`, `Text`, `Mosaic`, and `Eraser`.
- **Text & Font Picker**: 5 callout styles (`Plain`, `Card`, `Solid`, `Outline`, `Ribbon`), multiline (`Shift+Enter`), Bold/Italic/Underline, and searchable CJK/EN **System Font Picker**.
- **Privacy Mosaic & Dual Eraser**: `Rect / Ellipse / Brush` × `Pixelate / Blur / Crystal` filters (incl. scene-linear HDR mosaic); Partial cutout vs Object erase; Photoshop-style ink layer combining or **New Layer** split; reorderable layer stack and HSV/Hex swatches (`[` / `]` for sizing).

### Gallery Grid and Safe Saving

<p align="center">
  <img src="screenshots/en/gallery.webp" alt="Gallery Grid over 28 Sample Formats" width="100%" />
  <br />
  <sub><strong>Gallery Grid (<code>G</code>) &amp; Safe Saving (<code>Ctrl+S</code>)</strong> — Instant filter, Explorer-exact Pinyin sort, and 120-item/page thumbnails across all 28 sample families.</sub>
</p>

- **One image at a time.** Adjust, Crop and Annotate keep the current image and page selected. Press `E` to finish editing, then use the arrow keys in View. To reuse a grade, copy the recipe with `Ctrl+Shift+C`, switch images, enter Quick Edit and paste with `Ctrl+Shift+V`.
- **Gallery and navigation.** Gallery (`G`) supports filename filtering, sorting, and virtualized 120-image pages (mounting and loading thumbnails only for visible rows plus a 1-row overscan). If you have unsaved changes, opening Gallery, choosing another image from the command palette, replacing the current image or closing the window lets you save, discard or cancel. Cancel keeps your edits.
- **Safe saving.** In Quick Edit, press `Ctrl+S` to save a copy or overwrite the current file when supported. You can strip EXIF/GPS metadata. Wait for the image to finish loading before saving. For animations and multi-page files, Save As exports the current frame or page. Editing pauses during a save. If the write fails, you can retry.
- **Windows Explorer Workflow & Wallpaper Studio**: Native **OLE drag-out** with thumbnail preview, `F2` rename, Recycle Bin / Permanent Delete confirmation, clipboard paste (`Ctrl+V`), Shell Print (`Ctrl+P`), OneDrive cloud safety, and **Set as Desktop Wallpaper** (context menu or Command Palette `Ctrl+K`) opening an interactive Fluent 2 framing modal with per-monitor targeting (`IDesktopWallpaper` COM), toggleable taskbar safe-area overlay, Fill/Fit/Center/Stretch modes, scroll-wheel zoom, drag-to-pan, auto/custom Hex matte fill, and WYSIWYG rendering (including active edits and archive images).

### 6-Pane Settings Center

<p align="center">
  <img src="screenshots/en/settings.webp" alt="Full-Window 6-Pane Settings Studio and Appearance" width="100%" />
  <br />
  <sub><strong>Full-Window 6-Pane Settings Studio (<code>Ctrl+,</code>)</strong> — EN/ZH localization, Follow-System / Dark / Light themes, System/Custom accent colors, built-in updater, 53 shortcuts, and diagnostics.</sub>
</p>

| Pane | Configurable Options |
| :--- | :--- |
| **General** | Language (`System Auto`, `简体中文`, `English`), Opening Images (`Ask`, `Replace`, `New Window`), `Always On Top`, `Confirm Before Delete`, **Archive Browsing** (7-Zip/NanaZip engine status & solid spill quota), **RAW Engine** status (`Rust Multi-Core RAW` / `Windows WIC`), **Explorer Thumbnail Extension** toggle (safe per-extension HKCU registration for PSD/EXR/DDS/TGA/QOI/KRA/SVG & conditional JXL with live COM/WIC stub probing, orphaned CLSID recovery, `PerceivedType="image"` fallback, `IInitializeWithFile`, and AppContainer `(RX)` ACL; tray-resident third-party file managers such as Arke may require a full restart to refresh cached handler lookups), `Windows Open With` (`HKCU`/`HKLM` detection), **Default Apps** |
| **Appearance** | Theme (`Follow System`, `Dark`, `Light` live window preview cards), **Interface Scale** (`90/100/110/125/150%` presets + `75%–200%` custom input, independent of OS DPI with invariant canvas pixel zoom), **Accent Color** (`Follow System` / `Custom` swatches & Hex), `Transparency Grid` (`Dark` / `Light`), `Reduce Transparency`, `Increase Contrast` |
| **Viewing** | `Open Mode`, `Auto-Hide Toolbar When Idle`, `Bottom Filmstrip`, `Zoom Minimap`, `Initial Zoom`, `Don't Upscale Small Images`, `Lock Zoom Across Images`, `Pixelated Crisp Zoom`, `ICC Color Management`, `Scroll Wheel`, `Loop Folder Navigation`, `Slideshow Interval` (`2s–30s`) |
| **Export** | `Default Format` (`Auto`, `PNG`, `JPEG`, `WebP`, `AVIF`, `JXL`, `HEIC`), `Lossy Quality` (`60%–100%`; WebP uses lossless VP8L), `Keep EXIF Metadata` |
| **Shortcuts** | Live filter, keycap recorder, overlapping-scope conflict resolution, per-row Reset/Unbind across all 53 shortcuts |
| **About** | Brand hero card & `Star on GitHub`, **Software Updates** (manual check, opt-in 24h auto-check off by default with silent background failure handling, pre-release channel, optional **GitHub Acceleration Mirror** supporting `https://host/` prefix or `https://host/?url={url}` template with live **Test** latency probe, automatic direct fallback, and no prefilled proxy URL, release notes preview, streaming download with SHA-256 verification, portable consented replace / installer launch with unsaved-edit check and graceful app exit, automatic cleanup of consumed/outdated packages in `updates/`, and skip version), complete 37+11 format badge registry, and diagnostics (`Copy Info`, reveal config, open crash `logs/`) |

## Archive Browsing

<p align="center">
  <img src="screenshots/en/archive.webp" alt="Browsing four photos inside a CBZ archive" width="100%" />
  <br />
  <sub><strong>Direct Archive Browsing</strong> — Open ZIP/CBZ and TAR series directly in place, with optional 7-Zip / NanaZip support for 7z, RAR, TAR.XZ/ZST, and encrypted archives.</sub>
</p>

Select an archive with **Open Image**, drop one archive onto the window, or run `aicsiy.exe "D:\Photos\Album.cbz"`. Look for **Archive** in the title bar and use the arrow keys or filmstrip to turn pages. Press `Esc` to cancel a password prompt. Archive entries are read-only. Use **Save As** to keep edits outside the archive. Rename, delete and overwrite are available for ordinary files.

Archive contents load in the background. Press `Esc` to cancel. If loading fails, you can keep browsing the previous images. Press `F5` to refresh the list and stay on the current entry if it still exists. Copy Path copies the archive path. Printing creates a temporary PNG. To use another application, save a copy outside the archive first.

- Built-in zero-dependency readers handle unencrypted Store/Deflate ZIP/CBZ and TAR / TAR.GZ (`.tgz`) / TAR.BZ2 (`.tbz2`); nested folders sort in natural chapter order.
- 7z/CB7, RAR/CBR, TAR.XZ (`.txz`) / TAR.ZST (`.tzst`), encrypted archives, and other ZIP compression methods require the 7-Zip or NanaZip command-line tool (RAR / Zstd support depends on the tool version). Check detection under **Settings → General → Archive Browsing**.
- The same panel lets you limit temporary disk space for solid archives to 128, 256 (default), 512, or 1024 MiB. Encrypted solid archives use AES-256-GCM for temporary cache files (cleared on switch/close), and temporary print PNGs from encrypted archives are removed on exit. *(Note: external 7-Zip / NanaZip CLI decryption passes the password via child process arguments, an inherent limitation of the 7z CLI.)*

## Formats, RAW and HDR

**aicsiy** decodes **37 viewing extensions** and exports **11 image formats** purely in Go (`CGO_ENABLED=0`), pairing persistent Windows WIC SIMD acceleration with native pure-Go codecs and FP16 scRGB HDR rendering.

### All 37 Viewing Extensions (`app.SupportedFormatGroups()`)

| Group | Count | Extensions | Decode Mechanism |
| :--- | :---: | :--- | :--- |
| **Standard, Animated & Vector** | **13** | `.png`, `.apng`, `.jpg`, `.jpeg`, `.jpe`, `.jfif`, `.webp`, `.gif`, `.bmp`, `.dib`, `.tif`, `.tiff`, `.svg` | Single-pass oriented WIC COM SIMD strip streaming with pure-Go fallback; 2-slot ring-buffer streaming animated WebP & guarded GIF/APNG; multi-page TIFF; headerless `.dib`; async zoom-invariant tiled SVG |
| **Next-Gen & HDR** | **4** | `.avif`, `.heic`, `.heif`, `.jxl` | Pure-Go `gav1d` (AVIF), `h265` (HEIC/HEIF), `jxl` (JPEG XL) + WIC acceleration for 8-bit SDR HEIC; preserves ICC, CICP PQ/HLG & Gain Maps |
| **Professional & Assets** | **11** | `.exr`, `.psd`, `.dds`, `.tga`, `.ico`, `.cur`, `.qoi`, `.kra`, `.jxr`, `.wdp`, `.hdp` | `displayWindow`-accurate OpenEXR; layered PSD (RGB/Gray/CMYK); `.dds`; RLE `.tga`; multi-size `.ico`/`.cur`; `.qoi`; Krita `.kra`; WIC JPEG XR (`.jxr/.wdp/.hdp`) |
| **Camera RAW (True-RAW)** | **9** | `.cr2`, `.cr3`, `.nef`, `.arw`, `.dng`, `.raf`, `.orf`, `.rw2`, `.pef` | Optional pure-Rust multi-core `aicsiy-raw.dll` (ABI v3) runs two-tier same-source true-RAW development (fast half-size first paint + 150ms debounced 5×5 MHC full-res upgrade, zero JPEG color flash) with DNG dual-illuminant calibration, Display P3 direct output & 16-bit export source decoding; falls back cleanly to Windows WIC and embedded previews. [Benchmark & CIEDE2000 details](PERFORMANCE.md) |

### All 11 Export Extensions (`app.SupportedExportExts()`)

Supported export formats: `.png`, `.jpg`, `.jpeg`, `.webp`, `.avif`, `.jxl`, `.heic`, `.heif`, `.tif`, `.tiff`, `.bmp`.

- **Lossless WebP (`VP8L`)**: Encoded natively in pure Go (`internal/editor/webp_encode.go`), bit-exact and unaffected by the lossy quality slider.
- **16-Bit HDR PNG (`cICP`)**: Exports OpenEXR, PQ/HLG, and Gain-Map HDR sources to 16-bit **BT.2020/PQ** PNG with standard `cICP` metadata.
- **Lossless JPEG Orientation**: Clean 90°/180°/270° saves preserve JPEG compressed fidelity and complete EXIF blocks where applicable.
- **Atomic Saves & Overwrite Safety**: Writes via temporary sibling file before atomic replace; blocks accidental in-place overwrite of read-only formats, animations, multi-page containers, HDR sources, and temporary clipboard images.
- **Metadata Privacy Toggle**: Keeps EXIF/XMP/ICC by default (**Settings → Export**), with per-save **Strip EXIF / GPS privacy metadata** inside the Save modal (retaining ICC for color accuracy).

### Native FP16 HDR & Multi-Monitor ICC

- **Direct3D 11 FP16 scRGB Swap Chain** (`patches/mygo-hdr.patch`): Automatically activates float composition (`hdr_present.kage`) on Windows HDR monitors, reverts cleanly to 8-bit SDR after a 20-second cooldown when returning to SDR assets (reclaiming FP16 VRAM and restoring display ICC), and recovers seamlessly from GPU device resets (TDR / sleep-wake / RDP).
- **Supported HDR Pipelines**: Linear `OpenEXR` floats, CICP `PQ (ST 2084)` & `HLG`, and **ISO 21496-1 Gain-Map AVIF** weighted by the monitor's Windows HDR SDR white level (`MonitorDisplayColorInfo`).
- **Display ICC & Color Accuracy (`internal/radiance`)**: Reads active per-monitor Windows ICC profiles (incl. secondary displays) with tightened sRGB/identity checks, 16-bit Matrix `InFine`/`InCoarse` TRC, 33³ `uint16` 3D LUT + Sakamoto tetrahedral interpolation, `float64` 4D CMYK CLUT, ISO 18619 Black Point Compensation, PNG `gAMA`/`cHRM` & JPEG EXIF `R03` Adobe RGB fallbacks, and linear-light 14-bit Lanczos-3 mipmaps + GPU Lanczos-16 downscaling (without double-profiling PSD CMYK assets).
- **Cloud-Placeholder Thumbnails**: Unhydrated OneDrive / iCloud Files On-Demand placeholders load previews via Windows `IShellItemImageFactory` without downloading original files, upgrading automatically once opened alongside a ~200ms delayed loading pill.

### High-Resolution Sample Corpus & 37-Extension Compat Suite

All primary format families are verified by `TestRepositoryHighResFormatSamplesCompatibility` against **28 high-resolution CC0 / Public Domain / BSD-3-Clause files** in [`testdata/samples/`](../testdata/samples/README.md), complemented by lightweight **37/37 extension compatibility fixtures** in `testdata/compat/` (incl. layered PSD, CMYK JPEG, multi-page 16-bit TIFF, animated WebP/AVIF/JXL, HDR PQ PNG, archives & malformed inputs):

```powershell
go test -modfile build/go.hdr.mod -v ./internal/decoder -run TestRepositoryHighResFormatSamplesCompatibility
```

## Keyboard and Mouse Shortcuts

All **53 shortcuts** can be searched, rebound, unbound, or individually reset in **Settings → Shortcuts (`Ctrl+,`)**. Rebinding a key already assigned in an overlapping scope (`Global`, `Inspect`, `Editing`, `Crop`) automatically unbinds the conflicting action.

> [!NOTE]
> On macOS builds (`GOOS=darwin`), `Ctrl` in `Mod+...` bindings maps automatically to `⌘ Command`.

### Viewing & Stage (26 Actions)

| Action | Default | Ergonomic Aliases | Scope |
| :--- | :--- | :--- | :--- |
| Previous Image | `←` | `A`, `PgUp`, Mouse Back | Inspect |
| Next Image | `→` | `D`, `PgDn`, Mouse Forward | Inspect |
| Fit to Window | `0` | `F` | Global |
| Actual Size 1:1 | `1` | — | Global |
| Fit Width (Long Image) | `2` | — | Global |
| Lock Zoom & Pan on Switch | `L` | — | Inspect |
| Toggle Light / Dark Alpha Grid | `Shift+G` | — | Global |
| Zoom In | `+` (`=`) | — | Global |
| Zoom Out | `-` | — | Global |
| Pure Canvas Mode | `Tab` | — | Global |
| Fullscreen | `F11` | `Esc` exits | Global |
| Toggle Inspector | `I` | `Alt+Enter` | Global |
| Bottom Filmstrip | `T` | — | Inspect |
| Pin Always On Top | `P` | — | Inspect |
| Pixelated Crisp Zoom | `Z` | — | Global |
| Appearance Theme | `B` | Cycles Follow System / Dark / Light | Global |
| Toggle Gallery Grid | `G` | — | Inspect |
| Dual-Image Compare | `C` | Read-only Side-by-Side / Split | Inspect |
| Start / Stop Slideshow | `S` | — | Inspect |
| Play / Pause Animation or Slideshow | `Space` | — | Inspect |
| Previous Frame / Page | `,` | — | Inspect |
| Next Frame / Page | `.` | — | Inspect |
| Rename Current Image | `F2` | — | Inspect |
| Refresh Folder & Image | `F5` | — | Inspect |
| Move to Trash | `Delete` | — | Inspect |
| Permanently Delete Image | `Shift+Delete` | Confirmation prompt | Inspect |

### Quick Edit & Annotate (13 Actions)

| Action | Default | Ergonomic Aliases | Scope |
| :--- | :--- | :--- | :--- |
| Enter / Exit Quick Edit | `E` | — | Global |
| Crop Tab | `C` | — | Editing |
| Annotate Tab | `A` | — | Editing |
| Hold Original Preview | `\` (Hold) | — | Editing |
| Clipping Warning | `J` | — | Editing |
| Swap Landscape / Portrait Aspect | `X` | — | Crop |
| Cycle Composition Grid | `O` | `Shift+O` flips Golden Spiral | Crop |
| Rotate 90° Clockwise | `R` | — | Global |
| Rotate 90° Counter-Clockwise | `Shift+R` | — | Global |
| Flip Horizontal | `H` | — | Global |
| Flip Vertical | `V` | — | Global |
| Copy Grading Recipe | `Ctrl+Shift+C` | — | Editing |
| Paste Grading Recipe | `Ctrl+Shift+V` | — | Editing |

### File & System (14 Actions)

| Action | Default | Ergonomic Aliases | Scope |
| :--- | :--- | :--- | :--- |
| Open Image... | `Ctrl+O` | — | Global |
| Open Image in New Window... | `Ctrl+Shift+O` | — | Global |
| New Window | `Ctrl+N` | — | Global |
| Close Window | `Ctrl+W` | — | Global |
| Save / Save As Sheet | `Ctrl+S` | — | Global |
| Overwrite Original (Atomic) | `Ctrl+Shift+S` | Guarded on read-only/anim/HDR | Editing |
| Copy Image | `Ctrl+C` | — | Global |
| Copy File Object | `Ctrl+Alt+C` | Explorer file object (Windows) | Global |
| Paste | `Ctrl+V` | Clipboard bitmap or file paths | Global |
| Print Image | `Ctrl+P` | Windows Shell Print | Global |
| Undo | `Ctrl+Z` | — | Editing |
| Redo | `Ctrl+Y` | `Ctrl+Shift+Z` | Editing |
| Command Palette | `Ctrl+K` | — | Global |
| Settings | `Ctrl+,` | — | Global |

### Fixed Mouse, Trackpad & Canvas Gestures

| Input | Behavior |
| :--- | :--- |
| **Hold `\`** (Compare) | Flicker peek — swap opposite image in-place (or full-frame in Split Curtain) |
| **`Ctrl+Click` Filmstrip Thumb** | Enter Dual-Image Compare with current image (A) and clicked thumbnail (B) |
| **Wheel / Trackpad Pinch** | Cursor-anchored zoom (or vertical scroll in **Fit Width `2`**; switchable to navigation in Settings) |
| **Two-Finger Horizontal Swipe** | Next / previous image navigation |
| **Left / Middle / Right Drag** | Smooth pan when zoomed (`Space + Drag` inside Annotate) |
| **Double-Click Canvas** | Toggle cursor-centered `Fit Stage ↔ Actual 1:1` |
| **Drag Header Filename** | Native **OLE Drag-Out** with thumbnail preview into Explorer or other apps (Windows) |
| **`Home` / `End`** | Jump to first / last image in folder |
| **`[` / `]`** (Annotate) | Shrink / enlarge Brush, Highlighter, Mosaic Brush, or Eraser |
| **`Shift` + Draw** (Annotate) | Snap Line to `45°` increments; constrain Square or Circle |
| **`Enter` / `Shift+Enter`** (Text) | Commit annotation / insert newline |
| **`Esc`** | Close active modal → exit Pure Canvas → exit Fullscreen → step back from Crop/Annotate/Edit |

---

[← Back to README](../README.md) · [Architecture & Development →](DEVELOPMENT.md)
