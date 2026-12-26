[← aicsiy](../README.md) · **User Guide** · [Development](DEVELOPMENT.md) · [Performance](PERFORMANCE.md) · [Changelog](../CHANGELOG.md) | [简体中文](GUIDE.zh-CN.md)

# User Guide & Reference

[Getting Started](#getting-started) · [Workspace & Editing](#workspace-and-editing) · [Archive Browsing](#archive-browsing) · [Formats, RAW & HDR](#formats-raw-and-hdr) · [Keyboard & Mouse Shortcuts](#keyboard-and-mouse-shortcuts)

**aicsiy** brings viewing, dual and 2×2 quad comparison, culling and batch processing, pixel inspection, OCR/QR scanning, EXIF and color telemetry, grading, cropping, and 12-tool annotation into one window, adapting rendering pace to native high-refresh displays (120 Hz / 144 Hz / 240 Hz+). Actual frame rates depend on the display, GPU, and image workload.

## Getting Started

| Launch Option | How to Use |
| :--- | :--- |
| **Installer** *(Recommended)* | Run `aicsiy-v*-windows-amd64-setup.exe` (Windows 10 1809+ / 11 x64) or `aicsiy-v*-windows-arm64-setup.exe` (native Windows 11 on ARM, `10.0.22000+`; smoothly migrates emulated x64 installs) for one or all users; upgrades automatically close running `aicsiy.exe` instances gracefully via Windows Restart Manager and preserve your install scope (`/CURRENTUSER` vs `/ALLUSERS`) during in-app updates. Add aicsiy to **Open With** / **Default Apps** and optionally enable Explorer thumbnails (`aicsiy-thumb.dll`) for PSD/EXR/DDS/TGA/QOI/KRA/SVG/RAW (and WebP/HEIC/AVIF/JXL when system codecs are absent). To make it your default viewer, select it in Windows **Default Apps**. |
| **Portable Mode** | Zero-install alternative: extract `aicsiy-v*-windows-amd64-portable.zip` (or `windows-arm64-portable.zip`) and keep `portable.txt` (and optional companion DLLs) next to `aicsiy.exe`. Stores `settings.json`, `presets/` (custom grading presets), temporary `updates/` downloads (auto-cleaned after updates), and `logs/` locally (all 6 DXBC shaders are embedded in release builds with no disk shader cache required) with zero `%APPDATA%` / `%LOCALAPPDATA%` writes. |
| **macOS / Linux** | On macOS, open `aicsiy-v*-darwin-{arm64,amd64}.dmg` and drag `aicsiy.app` to Applications (ad-hoc signed/unnotarized). On Linux, run `aicsiy-v*-linux-{amd64,arm64}.AppImage` (with `chmod +x`) or extract the `.tar.gz` archive. |
| **Command Line** | `aicsiy.exe "D:\Photos\IMG_001.CR3"` loads the selected photo while scanning its folder in the background. You can also pass a folder, archive, or multiple photo paths. |

## Workspace and Editing

[Darkroom Viewer](#darkroom-viewer) · [Dual & 2×2 Quad Compare](#dual-and-2x2-quad-compare) · [Pure Canvas](#pure-canvas-mode) · [Pro Inspector](#pro-inspector) · [Quick Edit](#120hz-quick-edit) · [Crop & Dial](#crop-and-straighten-dial) · [12-Tool Annotate](#12-tool-annotate-workspace) · [Gallery Culling & Batch Ops](#gallery-culling-batch-ops-and-safe-saving) · [Settings](#6-pane-settings-center)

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

- **Unified 40px Seamless Top Bar**: Draggable file identity on the left (click to open **Command Palette** `Ctrl+K`; accent dot marks unsaved edits; `index/total` counter & HDR badge), mathematically centered flush workspace tabs (**Gallery `G`** · **View** · **Edit `E`**), and **Multi-Image Compare (`C`)**, **Inspector (`I`)**, **Settings (`Ctrl+,`)** (with a subtle dot when an update is found) & Windows 11 Snap-Layouts window controls on the right (adapting automatically to native macOS traffic lights / Linux CSD).
- **Symmetric 40px Zero-Shift Bottom Bar**: Dimensions, format badge, and left-anchored inline animation / multi-page controls (`Space`, `,`, `.`, plus **`0.25x–2.0x` playback speed** cycling and **Export Animation Frames** to PNG sequence) on the left so the centered Previous / Next navigation + CW/CCW `90°` preview rotation cluster never shifts across formats; continuous logarithmic zoom slider, zoom popover (with **Fit Width**, **Fit Height**, and **custom `%` input**), **Bottom Filmstrip (`T`)**, and **Pure Canvas (`Tab`)** on the right.
- **Floating Filmstrip, Recent Files & Chromeless Empty Canvas**: Press `T` to reveal the floating filmstrip tray (auto-collapses when zooming and shows live Pick/Reject/Star culling badges); opening with no image displays a clean chromeless canvas supporting drag-and-drop, `Ctrl+V` paste, and **Open Recent** quick reopening.
- **Auto-Hide Chrome & Slideshow**: Enabled by default in **Settings → Viewing** (`2.2s` stillness / `0.6s` pointer exit without shifting image scale). Press `S` to start a slideshow (`2s–30s` interval, **Shuffle order**, and **Auto Pure Canvas** options in Settings, with an end-of-folder notification).
- **Dual-Page Manga Reading & Analysis Tools**:
  - **Dual-Page Reading (`3`)**: Cycles `Single Page`, `Dual Page (L → R)`, and `Dual Page (Manga R → L)`, automatically showing wide double-page spreads solo.
  - **Pixel Loupe & Distance Ruler (`Shift+I`)**: On-demand 9×9 magnifier showing image pixel coordinates, `RGB`, `HEX`, `HSL`, and HDR nits; **left-click** copies the color (click format chip to cycle `HEX` / `RGB` / `HSL`) and **drag between two points** measures pixel distance `px`, `Δ(x, y)`, and angle `°`.
  - **System OCR & QR Code Scanner**: Run **Recognize Text (OCR)** (zero-CGO `Windows.Media.Ocr` on Windows 10/11, native Apple Vision `VNRecognizeTextRequest` on macOS with `tesseract` fallback, and `tesseract` CLI on Linux preferring `chi_sim+eng` / `chi_tra+eng` / `eng`, with Copy All) or **Scan QR Code** (pure-Go decoder for Versions 1–10 with rotation/perspective/inverted support, Copy, and Open Link) via Context Menu or Command Palette (`Ctrl+K`).
  - **Viewing Aids**: **Fit Width (`2`)** for vertical long images with wheel scroll, **Lock Zoom & Pan (`L`)** across switches, **Pixelated Crisp Zoom (`Z`)**, and **Light/Dark Transparency Grid (`Shift+G`)**.

### Dual and 2x2 Quad Compare

<p align="center">
  <img src="screenshots/en/compare.webp" alt="Read-Only Dual-Image Compare with Inspector A/B Diff" width="100%" />
  <br />
  <sub><strong>Read-Only Dual &amp; 2×2 Quad Compare (<code>C</code>)</strong> — Side-by-Side, Top-Bottom, Split Curtain, GPU Pixel Diff Heatmap (<code>Shift+D</code>), and 2×2 Quad Compare with Fit-relative Sync Zoom &amp; Pan, Hold-<code>\</code> Flicker peek, and Inspector A/B specs diff.</sub>
</p>

- **Quick Entry**: Open from the Level-1 Inspect context menu, press **`C`**, click the top-bar Compare icon, **`Ctrl+Click`** another filmstrip thumbnail, select `2` or `3–4` items in Gallery to launch **Compare 2 Selected** / **Quad Compare**, right-click any item (**Compare with Current**), or launch from the Command Palette (`Ctrl+K`).
- **Five Compare Layouts (`W` to Cycle)**:
  1. **Side-by-Side** & **Top / Bottom**: Compare photos horizontally or vertically; every pane accepts independent drag-and-drop replacement, independent arrow-key stepping on the focused slot, and synchronized animated playback (`Space`, `,`, `.`).
  2. **Split Curtain**: Drag the curtain divider directly across overlapping A/B frames.
  3. **Pixel Diff Heatmap (`Shift+D`)**: Zero-extra-VRAM `compareDiff` GPU shader rendering a real-time `|A - B| × 4` thermal difference heatmap to spot subtle compression artifacts, color shifts, or retouch deltas.
  4. **2×2 Quad Compare**: Inspect up to four images simultaneously (Slots A / B / C / D) for rapid photo culling, cycling focus with `Q`, replacing/removing individual slots via context menu, and inspecting any focused slot in Inspector.
- **Dedicated Compare Shortcuts & Sync Lock**: `ScopeCompare` provides dedicated keys — **`Q`** (switch focus), **`X`** (swap A/B), **`W`** (cycle layout), **`K`** (toggle Fit-relative Sync Zoom & Pan), and **`Shift+D`** (diff heatmap). **Hold `\`** to peek at the opposite image in-place inside the focused pane (or full-frame in Split Curtain).
- **Inspector A/B Diff & Read-Only Safety**: Expanding **Inspector (`I`)** adds a slot focus capsule and a compact specs diff card (resolution, file size with signed `%` delta, format / color profile). Compare mode is strictly read-only (`Delete`, `Shift+Delete`, `F2` rename, and slideshow are disabled).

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
  <sub><strong>Pro Inspector &amp; Full-Sensor RAW (<code>I</code> / <code>Alt+Enter</code>)</strong> — Interactive 128-bin Histogram &amp; RGB Parade, Oklab 5-swatch palette, 3×2 specs, GPS map jump, and basic EXIF editor.</sub>
</p>

- **Interactive 128-Bin Histogram & RGB Parade**: Switch between `ALL / L / R / G / B` and **RGB Parade**; hover anywhere on the graph to read exact `Level (0–255)` and `%`, alongside `Avg Luma`, `Shadows %`, `Highlights %`, and separate Shadow / Highlight clipping toggles.
- **Oklab 5-Swatch Palette**: Perceptual K-Means++ palette in Oklab space; click any swatch to copy its Hex value.
- **Specs, GPS Map Jump & Lossless Basic EXIF Editor**: Every spec copies on click (`Dimensions`, `Megapixels`, `Format`, `Color Space`, `File Size`, `VRAM / RAM`, `Aspect Ratio`, `Alpha Channel`, `Density`, `Modified`, and full Camera EXIF incl. `Altitude`, `Description`, `Copyright`, and `GPS Coords`).
  - Click **View on Map** next to GPS coordinates to open the capture location in OpenStreetMap, Google Maps, or AMap (configurable under **Settings → Viewing**).
  - Click **Edit** in the EXIF section (or run **Edit Basic EXIF Metadata…** in Command Palette) to losslessly edit `Date Taken`, `Description`, `Artist`, and `Copyright` in-place on JPEG / PNG / WebP / TIFF without re-encoding pixels.
  - Run **Export Without EXIF / GPS…** from Context Menu or Command Palette for a one-click privacy-stripped copy (retaining ICC color calibration).

### 120Hz Quick Edit

<p align="center">
  <img src="screenshots/en/quickedit.webp" alt="120Hz Quick Edit and Split Curtain Compare" width="100%" />
  <br />
  <sub><strong>120Hz Quick Edit &amp; Split Compare (<code>E</code>)</strong> — 16 live GPU grading sliders, custom presets &amp; <code>.cube</code> 3D LUTs, Tone Curves, 8-Band HSL, Spot Heal, and draggable curtain compare.</sub>
</p>

Morphs in place (`E`) into a unified **Adjust**, **Crop (`C`)**, and **Annotate (`A`)** workspace with full Undo (`Ctrl+Z`), Redo (`Ctrl+Y` / `Ctrl+Shift+Z`), and **Edit History** timeline jumping:

- **16 GPU Sliders in Semantic Cards (`grade.kage`)**: Grouped into tonal cards — **Light** (`Sliders` / `Curve` inline switch: `Exposure` `-2..+2 EV`, `Contrast`, `Highlights`, `Shadows`, `Whites`, `Blacks`), **Color** (`Global` / `HSL` inline switch: `Warmth`, `Tint`, `Vibrance`, `Saturation`), and **Detail** (`Clarity`, `Dehaze`, `Sharpness`, `Vignette`, **`Denoise`**, **`Film Grain`**). **Click any slider readout** to type an exact numeric value directly, or double-click a slider to reset to zero.
- **Built-in Presets, Custom Presets & `.cube` 3D LUTs**:
  - 8 built-in presets (`0%–100%` intensity): `Original`, `Vivid`, `Golden`, `Nordic`, `Mono`, `Punchy`, `Fuji`, and `Cinema`.
  - **Custom Presets**: Save current grades into `presets/*.json` with live 96×64 preview thumbnails; rename, delete, import, and export JSON presets.
  - **`.cube` 3D LUTs**: Load standard `.cube` 3D LUT files with a live `0%–100%` strength slider.
- **Tone Curves & 8-Band HSL**: Monotone cubic spline curves (`Master`, `R`, `G`, `B`) on a 256×1 GPU LUT with **horizontal and vertical dragging for both black/white-point endpoints and interior knots** (double-click resets/removes a knot), plus Hue/Saturation/Luminance across **8 bands** (`Red`, `Orange`, `Yellow`, `Green`, `Aqua`, `Blue`, **`Purple`**, **`Magenta`**).
- **Spot Heal, Calibration & Compare**: Non-destructive **Spot Heal Brush (`Heal`)** blends blemishes or sensor dust with surrounding texture (adjust radius with scroll wheel, right-click or `Esc` to exit); paired with `Auto` enhance, `Picker` neutral-gray white balance, Shadow/Highlight clipping warnings (`J`), draggable Split Curtain Compare, **Hold `\`** Original preview, and cross-window recipe copy/paste (`Ctrl+Shift+C` / `Ctrl+Shift+V`).

### Crop and Straighten Dial

<p align="center">
  <img src="screenshots/en/crop.webp" alt="Crop Sidebar and 3D Rotary Straighten Tick Wheel" width="100%" />
  <br />
  <sub><strong>Rotary Tick Wheel &amp; 3-Card Crop (<code>C</code>)</strong> — Borderless cylindrical straighten dial, Straighten Ruler, 3D keystone correction, Smart Trim, and Export Size resize.</sub>
</p>

- **3D Cylindrical Rotary Tick Wheel**: Embedded directly inside the docked 52px Crop console to scrub **Straighten (`-45° .. +45°`)** or switch to **Vertical / Horizontal Perspective (`±30`)** 3D keystone correction, with foreshortened perspective ticks, zero-snap, and double-click reset.
- **Straighten Ruler (`Level`) & Smart Trim**: Drag along any horizon or vertical edge on canvas to auto-level, or click **Smart Trim** to auto-detect and crop uniform solid or transparent borders.
- **3 Grouped Crop Cards**:
  1. **Aspect**: 3×4 borderless tonal matrix (`Free`, `Orig`, `1:1`, `16:9`, `4:3`, `3:2`, `4:5`, `5:4`, `21:9`, `2.35:1`, `A4`, `Custom`) + portrait/landscape **Swap (`X`)** + custom `W:H`.
  2. **Dimensions & Export Size**: Exact pixel crop inputs with optional lock + collapsible **Export Size (`Resize`)** tracked in Undo history, including a **Nearest-Neighbor (Pixel Art)** toggle for crisp hard pixel scaling.
  3. **Grid & Framing**: `Thirds`, `Golden`, `Spiral` (`Shift+O` quadrant flip), `Diag`, `Cross`, `Off` (`O` cycle) + `Center`, `Fill Canvas`, and non-destructive `Full Image` bounds reveal.

### 12-Tool Annotate Workspace

<p align="center">
  <img src="screenshots/en/annotate.webp" alt="12-Tool Annotate Workspace" width="100%" />
  <br />
  <sub><strong>12-Tool Annotate Workspace (<code>A</code>)</strong> — Arrows, shapes, step counters, searchable CJK/EN system-font text, 3×3 privacy mosaic, Spotlight, dual eraser, and layers.</sub>
</p>

- **All 12 Tools (with Dedicated `ScopeAnnotate` Shortcuts)**: `Select / Pan (S)`, `Arrow (W)`, `Line (L)`, `Rectangle (U)`, `Ellipse (O)`, `Freehand Pen (P)`, `Highlighter (K)`, `Step Counter (N)`, `Text (T)`, `Mosaic (M)`, **`Spotlight (G)`**, and `Eraser (X)`.
- **Spotlight Focus (`G`)**: Highlight key regions using a `Rounded Rect` or `Ellipse` cutout with adjustable `Backdrop Dim` intensity.
- **Text Alignment, Fonts & Step Start**: 5 callout styles (`Plain`, `Card`, `Solid`, `Outline`, `Ribbon`), **Left / Center / Right alignment**, multiline (`Shift+Enter`), Bold/Italic/Underline, searchable CJK/EN **System Font Picker**, and customizable **Start #** for Step Counters.
- **Privacy Mosaic, Dual Eraser & Precision Nudge**: `Rect / Ellipse / Brush` × `Pixelate / Blur / Crystal` filters (incl. scene-linear HDR mosaic); Partial cutout vs Object erase; Photoshop-style ink layer combining or **New Layer** split; reorderable layer stack with **`Ctrl+D` duplicate**, Arrow (`1px`) / `Shift+Arrow` (`5px`) nudging, and `[` / `]` brush/eraser sizing.

### Gallery Culling, Batch Ops and Safe Saving

<p align="center">
  <img src="screenshots/en/gallery.webp" alt="Gallery Grid over 28 Sample Formats" width="100%" />
  <br />
  <sub><strong>Gallery Grid (<code>G</code>), Session Culling &amp; Safe Saving (<code>Ctrl+S</code>)</strong> — Filter syntax, Pick/Reject/Star culling, multi-select batch ops, Explorer-exact sorting, and virtualized 120-item/page thumbnails.</sub>
</p>

- **Zero-Disk Session Culling**: Mark photos as **Pick (`Shift+P`)**, **Reject (`Shift+X`)**, **Clear (`U`)**, or rate **0–5 stars (`Ctrl+0`–`Ctrl+5`)** in View or Gallery. All marks live in RAM (zero databases, zero sidecar files), sync live across Stage, Filmstrip, and Gallery, and expose one-click **Select Picks** and **Triage Picks** in Gallery.
- **Gallery Sorting & Filter Query Syntax**:
  - 6 sort modes: `Name`, `Date Modified`, `File Size`, `File Type`, **`Date Taken`**, and **`Shuffle`** (with **Reshuffle**).
  - Quick filter capsules: `All`, `RAW`, `Animated`, `Static`, `Picked`, and `Rated`.
  - Composable filter syntax (combinable with fuzzy name search): `ext:cr3`, `ext:jpg,png`, `-ext:gif`, `type:raw` / `type:animated` / `type:static`, `flag:pick` / `flag:reject` / `flag:none`, `star>=3` / `star=5`, `>4k` / `>2k` / `<1080p`, `w>2000`, `h>1000`.
- **Multi-Select & Batch Operations**: Enter Gallery **Select** mode (or `Ctrl+Click` / `Shift+Click` / Select All) to run **Move To…**, **Copy To…**, **Batch Rename** (`{name}`, `{n}`, `{n:03}`, `{date}` pattern tokens, start number & live preview), **Batch Convert & Export** (format, quality, output directory & Strip EXIF/GPS), **Move to Trash**, or send `2` / `3–4` selected items straight into **Dual / 2×2 Quad Compare**.
- **Quick Triage Archiving (`M`)**: Assign up to 9 destination folders (slots `1–9`) in the popover or **Settings → General**, switch between `Move` and `Copy` mode, press `M` and hit **`1–9`** to sort images immediately, and press **`Ctrl+Z`** to undo the last move.
- **Single-Image Quick Edit & Safe Saving**: Adjust, Crop, and Annotate stay scoped to the current image/page (`Ctrl+Shift+C` / `Ctrl+Shift+V` copies/pastes color recipes across images). Pressing `Ctrl+S` opens the Save sheet with **live output size estimation**, per-save format/quality override, **Strip EXIF / GPS privacy metadata** (plus automatic scrubbing of stale EXIF `IFD1` thumbnails on edited exports), and collapsible **Frame & Watermark** options (`Darkroom`, `Gallery White`, `Minimal Bar` EXIF frames + 4-corner opacity-adjustable text watermarks). In-place overwrite is guarded on read-only formats, animations, multi-page files, HDR sources, and clipboard images.
- **Desktop Workflow & Wallpaper Studio**: On Windows, native **OLE drag-out** with thumbnail preview, `F2` rename, Recycle Bin / Permanent Delete confirmation, clipboard paste (`Ctrl+V`), Shell Print (`Ctrl+P`), and OneDrive cloud safety; macOS and Linux add native Finder/File Manager integration, CUPS `lp` printing, AppleScript Open With picker (macOS) / `gio`/`xdg-open` (Linux), and `.icloud` stub detection. **Set as Desktop Wallpaper** (context menu or `Ctrl+K`) supports multi-monitor targeting (`IDesktopWallpaper` COM on Windows, CoreGraphics + `osascript` on macOS, `xrandr` + GNOME/Cinnamon/MATE/KDE/XFCE/Hyprland/Sway/`feh`/`nitrogen` on Linux), taskbar/dock safe-area overlays, Fill/Fit/Center/Stretch framing, zoom/pan, auto/custom Hex matte, and WYSIWYG baking.

### 6-Pane Settings Center

<p align="center">
  <img src="screenshots/en/settings.webp" alt="Full-Window 6-Pane Settings Studio and Appearance" width="100%" />
  <br />
  <sub><strong>Full-Window 6-Pane Settings Studio (<code>Ctrl+,</code>)</strong> — EN/ZH localization, themes, Quick Triage folders, archive encoding, direct official updater, and shortcut management.</sub>
</p>

| Pane | Configurable Options |
| :--- | :--- |
| **General** | Language (`System Auto`, `简体中文`, `English`), Opening Images (`Ask`, `Replace`, `New Window`), `Always On Top`, `Confirm Before Delete`, **Quick Triage Folders** (slots 1–9), **Archive Browsing** (7-Zip/NanaZip engine status, **Custom Extractor Path**, solid spill quota `128M–1G`, **Archive Filename Encoding**), **RAW Engine** (`Rust Multi-Core RAW` ABI v4 / `Windows WIC` or Built-in Fallback), **Explorer Thumbnail Extension** (Windows-only per-extension HKCU toggle for core 7 formats PSD/EXR/DDS/TGA/QOI/KRA/SVG, RAW previews, and conditional Win10/LTSC JXL/WebP/HEIC/AVIF with live COM/WIC probing, orphaned CLSID recovery, `IInitializeWithFile` & AppContainer `(RX)` ACL), **Open With / `.desktop` Registration** (Windows Open With, Linux `~/.local/share/applications/aicsiy.desktop`, macOS `.app` bundle status), **Default Apps** |
| **Appearance** | Theme (`Follow System`, `Dark`, `Light` live window preview cards), **Interface Scale** (`90/100/110/125/150%` presets + `75%–200%` custom input, independent of OS DPI with invariant canvas pixel zoom), **Accent Color** (`Follow System` / `Custom` swatches & Hex), `Transparency Grid` (`Dark` / `Light`), `Reduce Transparency`, `Increase Contrast` |
| **Viewing** | `Open Mode`, `Auto-Hide Toolbar When Idle`, `Bottom Filmstrip`, `Zoom Minimap`, `Initial Zoom` (`Fit Stage` / **`Fit Width`** / `Actual 1:1`), `Don't Upscale Small Images`, `Lock Zoom Across Images`, `Pixelated Crisp Zoom`, `ICC Color Management`, `Scroll Wheel`, `Loop Folder Navigation`, `Slideshow Interval` (`2s–30s`), **`Shuffle Slideshow Order`**, **`Auto Pure Canvas in Slideshow`**, **`GPS Map Provider`** (`OpenStreetMap` / `Google Maps` / `AMap`) |
| **Export** | `Default Format` (`Auto`, `PNG`, `JPEG`, `WebP`, `AVIF`, `JXL`, `HEIC`), `Lossy Quality` (`60%–100%`; WebP uses pure-Go lossy VP8 below 100% and lossless VP8L at 100% / lossless), `Keep EXIF Metadata` |
| **Shortcuts** | Live filter, keycap recorder, overlapping-scope conflict resolution, per-row Reset/Unbind, plus collapsible **Secondary Ergonomic Keys** toggle & override badges (70 core actions in the UI panel + 12 dedicated Annotate tool keys registered in `shortcuts.go` / `settings.json`, **82 total**) |
| **About** | Brand hero card & `Star on GitHub`, **Software Updates** (manual check, opt-in 24h auto-check off by default with silent background failure handling, pre-release channel, **official GitHub Releases HTTPS direct download** with HTTP Range resume, release notes preview, mandatory fail-closed SHA-256 verification, portable consented replace with `--health-check` rollback / installer launch with unsaved-edit check and graceful app exit, automatic cleanup of consumed/outdated packages in `updates/`, and skip version), complete 37+11 format badge registry, and diagnostics (`Copy Info`, reveal config, open crash `logs/`) |

## Archive Browsing

<p align="center">
  <img src="screenshots/en/archive.webp" alt="Browsing four photos inside a CBZ archive" width="100%" />
  <br />
  <sub><strong>Direct Archive Browsing</strong> — Open ZIP/CBZ, TAR series, and 2-level nested archives with CJK encoding detection in place, plus optional 7-Zip / NanaZip support for 7z, RAR, TAR.XZ/ZST, and encrypted archives.</sub>
</p>

Select an archive with **Open Image**, drop one archive onto the window, or run `aicsiy.exe "D:\Photos\Album.cbz"`. Look for **Archive** in the title bar and use the arrow keys or filmstrip to turn pages. Press `Esc` to cancel a password prompt. Archive entries are read-only; use **Save As** to keep edits outside the archive. Rename, delete, and overwrite apply only to ordinary files.

Archive contents load in the background. Press `Esc` to cancel; if loading fails, you can keep browsing previous images. Press `F5` to refresh the list and stay on the current entry if it still exists. Copy Path copies the archive path. Temporary files materialized from encrypted archives (such as print or clipboard PNGs) are registered as sensitive temp files and zero-wiped before process exit.

- **Built-In Readers & Nested Archives**: Built-in zero-dependency readers handle unencrypted Store/Deflate ZIP/CBZ and TAR / TAR.GZ (`.tgz`) / TAR.BZ2 (`.tbz2`), and transparently expand **nested sub-archives up to depth 2** (e.g. `Collection.zip|Vol01.cbz|01.jpg`) under strict archive-bomb budgets (`64 MiB` per sub-archive, `256 MiB` total nested containers, `10,000` combined entries, `64` sub-archives max) in natural chapter order.
- **CJK Multi-Encoding Detection & Override**: Automatically votes across non-UTF-8 archive filenames to distinguish Simplified Chinese, Traditional Chinese, Japanese, and Korean archives; override manually under **Settings → General → Archive Filename Encoding** (`Auto`, `UTF-8`, `GB18030`, `Shift-JIS`, `Big5`, `EUC-KR`, `CP437`).
- **External 7-Zip / NanaZip & Custom Path**: 7z/CB7, RAR/CBR, TAR.XZ (`.txz`) / TAR.ZST (`.tzst`), encrypted archives, and other ZIP compression methods require 7-Zip or NanaZip CLI (`7zz`/`7zzs`/`7z`/`7za`, auto-scanning Homebrew `/opt/homebrew/bin`, `/usr/local/bin`, and `/opt/local/bin` on macOS plus standard paths on Linux; RAR/Zstd support depends on the tool version). Check detection or configure a custom `7z.exe` / `NanaZipC.exe` / `7zz` path under **Settings → General → Archive Browsing**.
- **Encrypted Spill Cache**: Set the temporary disk quota for solid archives to `128`, `256` (default), `512`, or `1024 MiB`. Locked solid archives and encrypted nested sub-archives keep temp spill files encrypted with **AES-256-GCM** and purge them on switch/close. *(Note: external 7-Zip / NanaZip CLI decryption passes the password via child process arguments, an inherent limitation of the 7z CLI.)*

## Formats, RAW and HDR

**aicsiy** decodes **37 viewing extensions** and exports **11 image formats** purely in Go (`CGO_ENABLED=0`), pairing persistent Windows WIC SIMD acceleration with native pure-Go codecs and FP16 scRGB HDR rendering.

### All 37 Viewing Extensions (`app.SupportedFormatGroups()`)

| Group | Count | Extensions | Decode Mechanism |
| :--- | :---: | :--- | :--- |
| **Standard, Animated & Vector** | **13** | `.png`, `.apng`, `.jpg`, `.jpeg`, `.jpe`, `.jfif`, `.webp`, `.gif`, `.bmp`, `.dib`, `.tif`, `.tiff`, `.svg` | Single-pass oriented WIC COM SIMD strip streaming with pure-Go fallback; **UltraHDR JPEG** (ISO 21496-1 APP2 & XMP `hdrgm:*`) Gain-Map HDR fusion; 2-slot ring-buffer streaming animated WebP & guarded GIF/APNG; multi-page TIFF & 64-bit **BigTIFF (`0x002B`)**; headerless `.dib`; zero-reparse async tiled SVG (`SVG.ImageRegion`) |
| **Next-Gen & HDR** | **4** | `.avif`, `.heic`, `.heif`, `.jxl` | Pure-Go `gav1d` (AVIF), `h265` (HEIC/HEIF), `jxl` (JPEG XL) + WIC acceleration for 8-bit SDR HEIC + direct `FitProxy` decode; preserves ICC, CICP PQ/HLG, **Apple HDR HEIC**, and ISO 21496-1 Gain Maps |
| **Professional & Assets** | **11** | `.exr`, `.psd`, `.dds`, `.tga`, `.ico`, `.cur`, `.qoi`, `.kra`, `.jxr`, `.wdp`, `.hdp` | `displayWindow`-accurate OpenEXR with **PIZ / B44 / B44A / DWAA / DWAB**; layered PSD/PSB (RGB/Gray/CMYK, 32-bit float HDR, white-matte unmatting & `Lr16`/visible-layer compositing fallback); `.dds`; RLE `.tga`; multi-size `.ico`/`.cur`; `.qoi`; Krita `.kra`; WIC JPEG XR (`.jxr/.wdp/.hdp`) |
| **Camera RAW (True-RAW)** | **9** | `.cr2`, `.cr3`, `.nef`, `.arw`, `.dng`, `.raf`, `.orf`, `.rw2`, `.pef` | Optional pure-Rust multi-core `aicsiy-raw.dll` (Windows) or `libaicsiy_raw.{dylib,so}` (macOS/Linux via zero-CGO `purego`), running **ABI v4** two-tier same-source true-RAW development (fast half-size first paint + L2-tiled AVX2 **RCD** / Fujifilm **X-Trans Markesteijn** full-res upgrade with atomic cancellation), full DNG `OpcodeList2` lens shading, dual-illuminant `ColorMatrix` & `ProfileHueSatMapData1/2`, `ProfileToneCurve`, direct **Display P3 / Adobe RGB** output, and genuine **16-bit** export source decoding; falls back cleanly to Windows WIC and embedded previews. [Benchmark & CIEDE2000 details](PERFORMANCE.md) |

### All 11 Export Extensions (`app.SupportedExportExts()`)

Supported export formats: `.png`, `.jpg`, `.jpeg`, `.webp`, `.avif`, `.jxl`, `.heic`, `.heif`, `.tif`, `.tiff`, `.bmp`.

- **Pure-Go Dual-Mode WebP (`VP8` & `VP8L`)**: Built-in zero-CGO WebP encoder (`internal/editor/webp_encode.go`) writes lossy **VP8** (with Alpha) below `100%` quality and bit-exact lossless **VP8L** at `100%` or lossless mode.
- **Multi-Format HDR Export & 16→8 Dithering**: Exports OpenEXR, PQ/HLG, UltraHDR, and Apple HDR sources as **16-bit BT.2020/PQ PNG** (`cICP` + `cLLI`/`mDCV`), **BT.2020/PQ HDR AVIF**, **lossless BT.2100/PQ JXL**, or **10-bit HDR HEIC**; 16-bit RAW/PNG/TIFF down-exports use 4×4 Bayer ordered dithering to prevent gradient banding.
- **True Lossless JPEG 8×8 DCT Transform**: MCU-aligned Baseline JPEGs perform true lossless 8×8 DCT block transposition/sign-flipping (resetting EXIF Orientation to `1` and supporting `StripEXIF`) so even EXIF-unaware viewers display rotated pixels directly; non-MCU or progressive JPEGs fall back safely to EXIF Orientation tagging.
- **Lossless In-Place EXIF Editing & Atomic Safety**: Edit core EXIF fields on JPEG / PNG / WebP / TIFF without pixel re-encoding; all writes replace atomically via sibling temp files, automatically scrub stale unedited EXIF `IFD1` thumbnails on edited exports, and guard read-only, animated, multi-page, HDR, and temporary clipboard images against accidental overwrite.
- **Metadata Privacy Toggle**: Keeps EXIF/XMP/IPTC/ICC by default (**Settings → Export**), with per-save **Strip EXIF / GPS privacy metadata** inside the Save modal and one-click **Export Without EXIF / GPS…** (always retaining ICC for color accuracy).

### Native FP16 HDR & Multi-OS ICC Color Management

- **Direct3D 11 FP16 scRGB Swap Chain** (`patches/mygo-hdr.patch`): Automatically activates float composition (`hdr_present.kage`) on Windows HDR monitors, reverts cleanly to 8-bit SDR after a 20-second cooldown when returning to SDR assets (reclaiming FP16 VRAM and restoring display ICC), and recovers seamlessly from GPU device resets (TDR / sleep-wake / RDP).
- **Complete HDR Pipelines**: Linear `OpenEXR` floats, CICP `PQ (ST 2084)` & `HLG`, plus **UltraHDR JPEG**, **Apple HDR HEIC**, and **ISO 21496-1 Gain-Map AVIF** weighted by live display HDR headroom (`DisplayHeadroom` / `MonitorDisplayColorInfo`).
- **Multi-OS Display ICC, ICC v4 & GPU 3D LUT (`internal/radiance`)**:
  - Reads active per-display ICC profiles across all platforms: Windows **WCS** (per-user/system-wide + `WM_DISPLAYCHANGE` live monitoring), macOS zero-CGO `purego` CoreGraphics, and Linux `purego` X11 `_ICC_PROFILE` with `colord` fallback, automatically syncing `ThumbStore` thumbnails when the monitor profile changes.
  - Supports full **ICC v4.3/v4.4** `mAB`/`mBA` and floating-point `mpet` (`multiProcessElementsType`), 16-bit Matrix TRC, 33³ `uint16` 3D LUT + Sakamoto tetrahedral interpolation, `float64` 4D CMYK CLUT, ISO 18619 Black Point Compensation, PNG `gAMA`/`cHRM` & JPEG EXIF `R03` Adobe RGB fallbacks, a guarded **GPU Display ICC 3D LUT** shader path, and linear-light 14-bit Lanczos mipmaps.
- **Cloud-Placeholder Thumbnails**: Unhydrated OneDrive / iCloud Files On-Demand placeholders load previews via an isolated `IShellItemImageFactory` STA pool with a per-directory timeout circuit breaker (without downloading originals or starving local thumbnails), upgrading automatically once opened alongside a ~200ms delayed loading pill.

### High-Resolution Sample Corpus & 37-Extension Compat Suite

All primary format families are verified by `TestRepositoryHighResFormatSamplesCompatibility` against **28 high-resolution CC0 / Public Domain / BSD-3-Clause files** in [`testdata/samples/`](../testdata/samples/README.md), complemented by lightweight **37/37 extension compatibility fixtures** in `testdata/compat/`:

```powershell
go test -modfile build/go.hdr.mod -v ./internal/decoder -run TestRepositoryHighResFormatSamplesCompatibility
```

## Keyboard and Mouse Shortcuts

**aicsiy** registers **82 shortcuts** in [`internal/app/shortcuts.go`](../internal/app/shortcuts.go) across 6 scopes (`Global`, `Inspect`, `Compare`, `Editing`, `Crop`, `Annotate`). All **70** Viewing, Compare, Quick Edit, and File/System actions can be searched, rebound, unbound, or reset in **Settings → Shortcuts (`Ctrl+,`)** (with a collapsible toggle for built-in **Secondary Ergonomic Keys**); the **12** dedicated Annotation Tool shortcuts (`ScopeAnnotate`) are active in Annotate mode and customizable via `settings.json` (`ann_tool_*`). Rebinding a key already assigned in an overlapping scope automatically unbinds the conflicting action.

> [!NOTE]
> On macOS builds (`GOOS=darwin`), `Ctrl` in `Mod+...` bindings maps automatically to `⌘ Command`, and UI shortcut hints render with `⌘`. Zoom also accepts `Mod+=` / `Mod+-` alongside bare `+` / `-`.

### Viewing, Reading & Culling (38 Actions)

| Action | Default | Ergonomic Aliases / Notes | Scope |
| :--- | :--- | :--- | :--- |
| Previous Image | `←` | `A`, `PgUp`, Mouse Back | Inspect |
| Next Image | `→` | `D`, `PgDn`, Mouse Forward | Inspect |
| Fit to Window | `0` | `F` | Global |
| Actual Size 1:1 | `1` | — | Global |
| Fit Width (Long Image) | `2` | — | Global |
| Toggle Dual-Page Reading | `3` | Single / Dual L→R / Manga R→L | Inspect |
| Lock Zoom & Pan on Switch | `L` | — | Inspect |
| Toggle Light / Dark Alpha Grid | `Shift+G` | — | Global |
| Zoom In | `+` (`=`) | — | Global |
| Zoom Out | `-` | — | Global |
| Pure Canvas Mode | `Tab` | — | Global |
| Fullscreen | `F11` | `Esc` exits | Global |
| Toggle Inspector | `I` | `Alt+Enter` | Global |
| Pixel Loupe & Ruler | `Shift+I` | 9×9 magnifier & drag ruler | Inspect |
| Bottom Filmstrip | `T` | — | Inspect |
| Pin Always On Top | `P` | — | Inspect |
| Pixelated Crisp Zoom | `Z` | — | Global |
| Appearance Theme | `B` | Cycles Follow System / Dark / Light | Global |
| Toggle Gallery Grid | `G` | — | Inspect |
| Dual-Image Compare | `C` | Enters read-only Multi-Image Compare | Inspect |
| Quick Triage Popover | `M` | Press `1–9` to file, `Ctrl+Z` to undo | Inspect |
| Start / Stop Slideshow | `S` | — | Inspect |
| Play / Pause Animation or Slideshow | `Space` | — | Inspect |
| Previous Frame / Page | `,` | — | Inspect |
| Next Frame / Page | `.` | — | Inspect |
| Rename Current Image | `F2` | — | Inspect |
| Refresh Folder & Image | `F5` | — | Inspect |
| Move to Trash | `Delete` | — | Inspect |
| Permanently Delete Image | `Shift+Delete` | Confirmation prompt | Inspect |
| Culling: Flag as Pick | `Shift+P` | In-memory session mark | Inspect |
| Culling: Flag as Reject | `Shift+X` | In-memory session mark | Inspect |
| Culling: Clear Mark | `U` | Clears Pick/Reject flag | Inspect |
| Culling: Clear Rating (0) | `Ctrl+0` | Clears star rating | Inspect |
| Culling: Rate 1 Star | `Ctrl+1` | Session star rating | Inspect |
| Culling: Rate 2 Stars | `Ctrl+2` | Session star rating | Inspect |
| Culling: Rate 3 Stars | `Ctrl+3` | Session star rating | Inspect |
| Culling: Rate 4 Stars | `Ctrl+4` | Session star rating | Inspect |
| Culling: Rate 5 Stars | `Ctrl+5` | Session star rating | Inspect |

### Multi-Image Compare (`ScopeCompare`, 5 Actions)

| Action | Default | Notes | Scope |
| :--- | :--- | :--- | :--- |
| Switch Compare Focus | `Q` | Cycles A / B (or A / B / C / D in 2×2 Quad) | Compare |
| Swap Compare Images (A ↔ B) | `X` | Swaps Slot A and Slot B | Compare |
| Toggle Compare Layout | `W` | Cycles Side-by-Side / Top-Bottom / Split / 2×2 Quad | Compare |
| Toggle Compare Sync Zoom | `K` | Toggles Fit-relative Sync Zoom & Pan | Compare |
| Pixel Diff Heatmap | `Shift+D` | Toggles GPU real-time diff heatmap (`\|A - B\| × 4`) | Compare |

### Quick Edit & Crop (13 Actions)

| Action | Default | Ergonomic Aliases / Notes | Scope |
| :--- | :--- | :--- | :--- |
| Enter / Exit Quick Edit | `E` | — | Global |
| Crop Tab | `C` | — | Editing |
| Annotate Tab | `A` | — | Editing |
| Hold Original Preview | `\` (Hold) | Momentary unedited peek | Editing |
| Clipping Warning | `J` | — | Editing |
| Swap Landscape / Portrait Aspect | `X` | — | Crop |
| Cycle Composition Grid | `O` | `Shift+O` flips Golden Spiral | Crop |
| Rotate 90° Clockwise | `R` | — | Global |
| Rotate 90° Counter-Clockwise | `Shift+R` | — | Global |
| Flip Horizontal | `H` | — | Global |
| Flip Vertical | `V` | — | Global |
| Copy Grading Recipe | `Ctrl+Shift+C` | Supports cross-window clipboard paste | Editing |
| Paste Grading Recipe | `Ctrl+Shift+V` | — | Editing |

### Annotation Tools (`ScopeAnnotate`, 12 Actions)

| Action | Default | Scope |
| :--- | :--- | :--- |
| Annotate: Select / Pan | `S` | Annotate |
| Annotate: Arrow | `W` | Annotate |
| Annotate: Line | `L` | Annotate |
| Annotate: Rectangle | `U` | Annotate |
| Annotate: Ellipse | `O` | Annotate |
| Annotate: Freehand Pen | `P` | Annotate |
| Annotate: Highlighter | `K` | Annotate |
| Annotate: Step Counter | `N` | Annotate |
| Annotate: Text | `T` | Annotate |
| Annotate: Mosaic | `M` | Annotate |
| Annotate: Spotlight | `G` | Annotate |
| Annotate: Eraser | `X` | Annotate |

### File & System (14 Actions)

| Action | Default | Ergonomic Aliases / Notes | Scope |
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
| Print Image | `Ctrl+P` | Windows Shell Print / macOS & Linux CUPS `lp` | Global |
| Undo | `Ctrl+Z` | Edit undo / undo last Quick Triage move | Editing |
| Redo | `Ctrl+Y` | `Ctrl+Shift+Z` | Editing |
| Command Palette | `Ctrl+K` | — | Global |
| Settings | `Ctrl+,` | — | Global |

### Fixed Mouse, Trackpad & Canvas Gestures

| Input | Behavior |
| :--- | :--- |
| **Hold `\`** (Compare) | Flicker peek — swap opposite image in-place (or full-frame in Split Curtain) |
| **`Ctrl+Click` Filmstrip Thumb** | Enter Dual-Image Compare with current image (A) and clicked thumbnail (B) |
| **`Ctrl+Click` / `Shift+Click`** (Gallery) | Multi-select individual items or contiguous ranges for batch ops or Dual/Quad Compare |
| **`1–9` / `Ctrl+Z`** (Quick Triage `M`) | Immediately Move/Copy to folder slot `1–9` / undo last move |
| **Click / Drag** (Pixel Loupe `Shift+I`) | Click to copy pixel color (HEX/RGB/HSL); drag between two points to measure distance & angle |
| **Wheel / Trackpad Pinch** | Cursor-anchored zoom (vertical scroll in **Fit Width `2`**; adjusts radius in **Spot Heal**; switchable to navigation in Settings) |
| **Two-Finger Horizontal Swipe** | Next / previous image navigation |
| **Left / Middle / Right Drag** | Smooth pan when zoomed (`Space + Drag` inside Annotate) |
| **Double-Click Canvas** | Toggle cursor-centered `Fit Stage ↔ Actual 1:1` |
| **Drag Header Filename** | Native **OLE Drag-Out** with thumbnail preview into Explorer or other apps (Windows) |
| **`Home` / `End`** | Jump to first / last image in folder |
| **`[` / `]`** (Annotate) | Shrink / enlarge Brush, Highlighter, Mosaic Brush, or Eraser |
| **`Ctrl+D` / Arrow Keys** (Annotate Selected) | Duplicate selected annotation / `1px` nudge (`Shift+Arrow` for `5px`) |
| **`Shift` + Draw** (Annotate) | Snap Line to `45°` increments; constrain Square or Circle |
| **`Enter` / `Shift+Enter`** (Text) | Commit annotation / insert newline |
| **`Esc`** | Close active modal → exit Pixel Loupe/Spot Heal → exit Pure Canvas → exit Fullscreen → step back from Compare/Crop/Annotate/Edit |

---

[← Back to README](../README.md) · [Architecture & Development →](DEVELOPMENT.md)
