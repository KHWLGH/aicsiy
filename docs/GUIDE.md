[← aicsiy](../README.md) · **User Guide** · [Development](DEVELOPMENT.md) · [Performance](PERFORMANCE.md) · [Changelog](../CHANGELOG.md) | [简体中文](GUIDE.zh-CN.md)

# User Guide & Reference

[Getting Started](#getting-started) · [Features](#features) · [Archive Browsing](#archive-browsing) · [Formats, RAW and HDR](#formats-raw-and-hdr) · [Keyboard and Mouse Shortcuts](#keyboard-and-mouse-shortcuts)

**aicsiy** combines viewing, dual comparison, gallery and batch operations, pixel sampling and measurement, OCR/QR scanning, photo info and histogram, color grading, cropping, and 12-tool annotation in a single window, adapting rendering pace to high-refresh displays (120 Hz / 144 Hz / 240 Hz+). Actual frame rates depend on your display, GPU, and image workload.

## Getting Started

| Launch Option | How to Use |
| :--- | :--- |
| **Installer** *(Recommended)* | Run `aicsiy-v*-windows-amd64-setup.exe` (Windows 10 1809+ / 11 x64) or `aicsiy-v*-windows-arm64-setup.exe` (native Windows 11 on ARM, `10.0.22000+`; migrates smoothly from emulated x64 installs) for one or all users. Upgrades close running `aicsiy.exe` instances gracefully and preserve your install scope during in-app updates. You can add aicsiy to **Open With** / **Default Apps** and optionally enable `aicsiy-thumb.dll` Explorer thumbnails. To make it your default viewer, select it in Windows **Default Apps**. |
| **Portable Mode** | Extract `aicsiy-v*-windows-amd64-portable.zip` (or `aicsiy-v*-windows-arm64-portable.zip`) and keep `portable.txt` (and optional extension DLLs) next to `aicsiy.exe`. `settings.json`, custom presets (`presets/`), temporary update downloads (`updates/`, auto-cleaned after updates), and `logs/` stay in the app folder with zero `%APPDATA%` / `%LOCALAPPDATA%` writes. |
| **macOS / Linux** | On macOS 13+, open `aicsiy-v*-darwin-{arm64,amd64}.dmg` and drag `aicsiy.app` to Applications (or extract `aicsiy-darwin-{arm64,amd64}.tar.gz`; ad-hoc signed, unnotarized). On Linux, make `Aicsiy-v*-{x86_64,aarch64}.AppImage` executable and run it, or extract `aicsiy-linux-{amd64,arm64}.tar.gz`. |
| **Command Line** | `aicsiy.exe "D:\Photos\IMG_001.CR3"` opens the selected photo while scanning its folder in the background. You can also pass a folder, archive, or multiple photo paths. |

## Features

[Viewer](#viewer) · [Dual Compare](#dual-compare) · [Pure Canvas](#pure-canvas-mode) · [Inspector](#inspector) · [Quick Edit](#quick-edit) · [Crop and Straighten](#crop-and-straighten) · [Annotate](#annotate) · [Gallery, Batch Ops and Saving](#gallery-batch-operations-and-saving) · [Settings](#settings)

### Viewer

<p align="center">
  <img src="screenshots/en/viewer.webp" alt="Viewer in Dark Theme" width="100%" />
  <br />
  <sub><strong>Viewer (Dark Theme)</strong> — Follow-System / Dark / Light themes, top workspace tabs, collapsible filmstrip (<code>T</code>), and auto-hiding toolbars.</sub>
</p>

<p align="center">
  <img src="screenshots/en/viewer-light.webp" alt="Viewer in Light Theme" width="100%" />
  <br />
  <sub><strong>Viewer (Light Theme, cycle with <code>B</code>)</strong> — Both examples use the <a href="#photo-appearance">Floating preset</a> with 16 px corners and a standard shadow.</sub>
</p>

- **Top Bar**: File name on the left (click to open **Command Palette** `Ctrl+K`; dot indicates unsaved edits; paired with index/total count and HDR badge), centered workspace tabs (**Gallery `G`** · **View** · **Edit `E`**), and **Dual Compare (`C`)**, **Inspector (`I`)**, **Settings (`Ctrl+,`)** (with a dot when an update is available), **Pin Always On Top (`P`)**, and native window controls on the right.
- **Bottom Bar**: Dimensions, format badge, and animation / multi-page controls (`Space`, `,`, `.`, **`0.25x–2.0x` playback speed**, and **Export Animation Frames** to PNG) on the left; centered Previous / Next navigation and `90°` rotation buttons that stay in place when switching between static, animated, and multi-page images; zoom slider, zoom popover (with **Fit Width**, **Fit Height**, and **custom `%` input**), **Bottom Filmstrip (`T`)**, and **Pure Canvas (`Tab`)** on the right.
- **Filmstrip, Notifications & Start Screen**: Press `T` to show the filmstrip (collapses automatically while zooming or panning). Subtle bottom notifications never stack or block clicks (`~1.6s` auto-dismiss for status, `~5s` click-to-copy and dismissible for errors). Launching without an image shows an empty start screen supporting drag-and-drop, `Ctrl+V` paste, and **Recent Files**.
- **Auto-Hide Toolbars & Slideshow**: Enabled by default under **Settings → Viewing** (fades out after `2.2s` idle or `0.6s` pointer exit without changing image scale). Persistent toolbars and sidebars stay opaque with zero frosted-glass blur; Acrylic translucency is reserved for transient menus, popovers, the command palette, toasts, and floating HUD pills. Press `S` to start a slideshow (`2s–30s` interval, **Shuffle order**, and **Auto Pure Canvas** options in Settings).
- **Minimize & Idle Reclamation**: Minimizing or hiding the window pauses background directory polling, EXIF date-taken scans, and display-color polling, cancels in-flight metadata/decode upgrades, and trims inactive caches and GPU textures automatically; restoring resumes seamlessly.
- **Reading & Measurement Tools**:
  - **Dual-Page Reading (`3`)**: Cycles `Single Page`, `Dual Page (L → R)`, and `Dual Page (Manga R → L)`, automatically showing wide double-page spreads solo.
  - **Eyedropper & Pixel Ruler (`Shift+I`)**: Switch cleanly from a **bottom-center** floating toolbar (keeping the top bar unobstructed and visible above the bottom dock and filmstrip) between **Eyedropper** (`11×11` magnifier, 2-line color readout, clickable `HEX | RGB | HSL`, 1px/10px arrow-key nudge, `Enter`/click copy) and **Pixel Ruler** (unobstructed canvas with no loupe, `Shift` 0°/45°/90° snap, draggable endpoints, click-to-copy distance badge, `Clear`/`Backspace`/`Delete`). Both support smooth Space/middle-drag pan, scroll zoom, and right-click exit.
  - **System OCR & QR Scanner**: Run **Recognize Text (OCR)** (native Windows OCR, macOS Apple Vision with `tesseract` fallback, and Linux `tesseract` preferring Chinese/English, with Copy All) or **Scan QR Code** (built-in decoder for Versions 1–10 with rotation, perspective, and inverted-code support, Copy, and Open Link) via Context Menu or Command Palette (`Ctrl+K`).
  - **Viewing Aids**: **Lock Zoom & Pan (`L`)** across image switches, **Pixelated Crisp Zoom (`Z`)**, and **Light/Dark Transparency Grid (`Shift+G`)**.

#### Scroll Wheel

For standard mouse wheel input, choose **Zoom** (default, centered on the cursor), **Switch Image** (previous or next), or **Pan** in **Settings → Viewing → Scroll Wheel**.

![Viewing settings with Pan selected for the scroll wheel](screenshots/en/scroll-wheel.webp)

- In all three modes, use `Shift+Wheel` or a horizontal wheel to pan sideways across wide images. Use `Ctrl+Wheel` to zoom at the cursor and `Alt+Wheel` to fine-tune the zoom level.
- **Pan** scrolls vertically whenever the image is taller than the canvas. It scrolls horizontally only when the image is wider and its full height fits. If both dimensions exceed the canvas, use `Shift+Wheel` to scroll sideways. Panning stops at the edges and has no effect when the whole image fits.
- **Fit Width** (`2`) lets you scroll vertically through long screenshots. **Fit Height** (bottom zoom menu) lets you scroll horizontally across panoramas. Both override the plain wheel setting.

### Dual Compare

<p align="center">
  <img src="screenshots/en/compare.webp" alt="Dual Compare with Inspector A/B Diff" width="100%" />
  <br />
  <sub><strong>Dual Compare (<code>C</code>)</strong> — Side-by-Side, Top-Bottom, Split Curtain, and Pixel Diff Heatmap (<code>Shift+D</code>), with synced zoom and A/B specs diff.</sub>
</p>

- **Quick Entry**: Open from the context menu, press **`C`**, click the top-bar Compare icon, **`Ctrl+Click`** another filmstrip thumbnail, select `2` items in Gallery and click **Compare 2 Selected**, right-click any item (**Compare with Current**), or launch from the Command Palette (`Ctrl+K`). Pressing `F5` to refresh the folder or removing a playlist item keeps comparison images from other folders in place.
- **Four Layouts (`W` to Cycle)**:
  1. **Side-by-Side** & **Top / Bottom**: Both panes accept independent drag-and-drop replacement and arrow-key stepping, with animated playback controls (synced when sync lock is enabled).
  2. **Split Curtain**: Drag the divider directly across overlapping A/B images.
  3. **Pixel Diff Heatmap (`Shift+D`)**: Renders a real-time `|A - B| × 4` difference heatmap to highlight compression artifacts, color shifts, or subtle retouch changes.
- **Compare Shortcuts & Sync Lock**: **`Q`** switches focus (A / B), **`X`** swaps A/B, **`W`** cycles layout, **`K`** toggles sync zoom and pan relative to each image's fit scale, and **`Shift+D`** toggles the diff heatmap. **Hold `\`** to temporarily show the other image inside the focused pane (or full-frame in Split Curtain).
- **Specs Diff & Read-Only Safety**: Opening **Inspector (`I`)** shows focus selection and an A/B specs diff (dimensions, file size with signed `%` delta, format, and color space). Compare mode is strictly read-only (delete, rename, and slideshow are disabled).

### Pure Canvas Mode

<p align="center">
  <img src="screenshots/pure-canvas.webp" alt="Pure Canvas Mode" width="100%" />
  <br />
  <sub><strong>Pure Canvas Mode (<code>Tab</code>)</strong> — Hides all toolbars, filmstrip, and window controls for distraction-free viewing.</sub>
</p>

Press **`Tab`** to hide the top/bottom bars, filmstrip, slideshow controls, and window buttons on a theme-matched backdrop (Dark or Light) — *All I Can See Is You*.

![Pure Canvas side navigation](screenshots/en/pure-navigation.webp)

![Pure Canvas floating Inspector](screenshots/en/pure-inspector.webp)

Hover at the bottom for **Exit** and **Inspector**, or at the top right for window controls. In a folder with multiple images, hover midway along either side and click the arrow to move one image (one spread in dual-page mode, the focused slot in Compare). Hover alone does not navigate. The Inspector (`I` or `Alt+Enter` by default) floats over the image without resizing it. `Esc` dismisses it first; leaving Pure Canvas restores the normal sidebar.

### Inspector

<p align="center">
  <img src="screenshots/en/inspector.webp" alt="Inspector with Camera RAW Specs" width="100%" />
  <br />
  <sub><strong>Inspector (<code>I</code> / <code>Alt+Enter</code>)</strong> — Interactive Histogram &amp; RGB Parade, Oklab palette, image specs, GPS map jump, and basic EXIF editor.</sub>
</p>

- **Histogram & RGB Parade**: Switch between `ALL / L / R / G / B` and **RGB Parade**; hover over the graph to inspect exact `Level (0–255)` and `%`, alongside `Avg Luma`, `Shadows %`, `Highlights %`, and separate Shadow / Highlight clipping toggles.
- **Oklab 5-Swatch Palette**: Extracts 5 representative colors; click any swatch to copy its Hex value.
- **Specs, GPS Map Jump & Basic EXIF Editor**: Click any spec or EXIF field to copy (`Dimensions`, `Megapixels`, `Format`, `Color Space`, `File Size`, `VRAM / RAM`, `Aspect Ratio`, `Alpha Channel`, `Density`, `Modified`, `Altitude`, `Description`, `Copyright`, and `GPS Coords`).
  - Click **View on Map** next to GPS coordinates to open the location in OpenStreetMap, Google Maps, or AMap (configurable under **Settings → Viewing**).
  - Click **Edit** in Camera EXIF (or via Command Palette) to edit `Date Taken`, `Description`, `Artist`, and `Copyright` on JPEG / PNG / APNG / WebP / TIFF without re-encoding pixels. Saves default to **Save As…** (`*_exif.<ext>`) with an explicit **Save to This Image** choice when the file is safely overwritable (drafts stay open on cancel or error). If the source image changes while you edit EXIF, **Save As** stops and the dialog keeps your entries.
  - Run **Strip Privacy Metadata…** from Context Menu or Command Palette to choose **Save As…** (`*_clean.<ext>`, default) or **Save to This Image** while keeping ICC color calibration; non-overwritable or non-encodable files automatically switch to copy-only mode.

### Quick Edit

<p align="center">
  <img src="screenshots/en/quickedit.webp" alt="Quick Edit and Split Compare" width="100%" />
  <br />
  <sub><strong>Quick Edit (<code>E</code>)</strong> — 16 GPU grading sliders, custom presets &amp; <code>.cube</code> 3D LUTs, Tone Curves, 8-Band HSL, Spot Heal, and split compare.</sub>
</p>

Press **`E`** to switch in place to **Adjust**, **Crop (`C`)**, and **Annotate (`A`)**, with Undo (`Ctrl+Z`), Redo (`Ctrl+Y` / `Ctrl+Shift+Z`), and **Edit History** jumping:

- **Draft recovery** is on by default under **Settings → Export → Auto-save local edit drafts**. For local single-page still images, aicsiy stores adjustments, rotation, crop, spot healing and annotations in the `drafts` folder under app data. Autosave retries temporary write failures. Drafts follow images renamed in aicsiy, including batch renames. Choose **Keep draft** when leaving Quick Edit. Reopen the same image and press `E` to restore it. If its size or modification time has changed, you can preview the edits and save only a copy, even after renaming the image.
- **16 GPU Grading Sliders**: Grouped under **Light** (`Sliders` / `Curve`: `Exposure` `-2..+2 EV`, `Contrast`, `Highlights`, `Shadows`, `Whites`, `Blacks`), **Color** (`Global` / `HSL`: `Warmth`, `Tint`, `Vibrance`, `Saturation`), and **Detail** (`Clarity`, `Dehaze`, `Sharpness`, `Vignette`, **`Denoise`**, **`Film Grain`**). **Click any numeric readout** to type an exact value, or double-click a slider to reset.
- **Presets & `.cube` 3D LUTs**:
  - 8 built-in presets (`0%–100%` intensity): `Original`, `Vivid`, `Golden`, `Nordic`, `Mono`, `Punchy`, `Fuji`, and `Cinema`.
  - **Custom Presets**: Save grading recipes to `presets/*.json` with preview thumbnails; rename, delete, import, and export JSON presets.
  - **`.cube` 3D LUTs**: Load standard `.cube` 3D LUT files with a live `0%–100%` intensity slider.
- **Tone Curves & 8-Band HSL**: Monotone spline curves (`Master`, `R`, `G`, `B`) supporting horizontal and vertical dragging of both endpoints and interior knots (double-click to reset/remove), plus Hue/Saturation/Luminance across **8 bands** (`Red`, `Orange`, `Yellow`, `Green`, `Aqua`, `Blue`, **`Purple`**, **`Magenta`**).
- **Spot Heal, Calibration & Compare**: Non-destructive **Spot Heal** brush blends blemishes or sensor dust (adjust radius with scroll wheel, right-click or `Esc` to exit); paired with `Auto` enhance, neutral-gray white balance `Picker`, clipping warnings (`J`), split curtain compare, **Hold `\`** Original peek, and cross-window recipe copy/paste (`Ctrl+Shift+C` / `Ctrl+Shift+V`).

### Crop and Straighten

<p align="center">
  <img src="screenshots/en/crop.webp" alt="Crop, Straighten, and Perspective Correction" width="100%" />
  <br />
  <sub><strong>Crop and Straighten (<code>C</code>)</strong> — Straighten dial, level ruler, perspective correction, Smart Trim, and output resize.</sub>
</p>

- **Straighten Dial**: Docked at the bottom to scrub **Straighten (`-45° .. +45°`)** or switch to **Vertical / Horizontal Perspective (`±30`)** keystone correction; snaps near zero, double-click to reset.
- **Level Ruler (`Level`) & Smart Trim**: Drag along a horizon or vertical edge to auto-level, or click **Smart Trim** to auto-detect and remove uniform solid or transparent borders.
- **Aspect Ratio, Dimensions & Grids**:
  1. **Aspect**: Presets (`Free`, `Orig`, `1:1`, `16:9`, `4:3`, `3:2`, `4:5`, `5:4`, `21:9`, `2.35:1`, `A4`, `Custom`) + portrait/landscape **Swap (`X`)** + custom `W:H`.
  2. **Dimensions & Export Size**: Exact pixel crop inputs with optional aspect lock, plus collapsible **Export Size (`Resize`)** tracked in Undo history, including a **Nearest-Neighbor (Pixel Art)** toggle.
  3. **Grid & Framing**: `Thirds`, `Golden`, `Spiral` (`Shift+O` quadrant flip), `Diag`, `Cross`, `Off` (`O` cycle), plus `Center`, `Fill Canvas`, and non-destructive `Full Image` reveal.

### Annotate

<p align="center">
  <img src="screenshots/en/annotate.webp" alt="12-Tool Annotate Workspace" width="100%" />
  <br />
  <sub><strong>Annotate (<code>A</code>)</strong> — 12 markup tools, searchable CJK/EN fonts, mosaic, Spotlight, dual eraser, and layer controls.</sub>
</p>

- **All 12 Tools (Single-Key Switching in Annotate Mode)**: `Select / Pan (S)`, `Arrow (W)`, `Line (L)`, `Rectangle (U)`, `Ellipse (O)`, `Freehand Pen (P)`, `Highlighter (K)`, `Step Counter (N)`, `Text (T)`, `Mosaic (M)`, **`Spotlight (G)`**, and `Eraser (X)`.
- **Spotlight (`G`)**: Highlight key areas with a `Rounded Rect` or `Ellipse` cutout and adjustable `Backdrop Dim`.
- **Text & Step Counter**: 5 callout styles (`Plain`, `Card`, `Solid`, `Outline`, `Ribbon`), **Left / Center / Right alignment**, multiline (`Shift+Enter`), Bold/Italic/Underline, searchable CJK/EN **System Font Picker**, and customizable **Start #** for step counters.
- **Mosaic, Eraser & Layers**: `Rect / Ellipse / Brush` × `Pixelate / Blur / Crystal` filters (HDR-aware); Partial cutout vs Object erase; ink layer merging or **New Layer** split; reorderable layers with **`Ctrl+D` duplicate**, Arrow (`1px`) / `Shift+Arrow` (`5px`) nudging, and `[` / `]` brush/eraser sizing.

### Gallery, Batch Operations and Saving

<p align="center">
  <img src="screenshots/en/gallery.webp" alt="Gallery Grid and Batch Operations" width="100%" />
  <br />
  <sub><strong>Gallery (<code>G</code>) &amp; Safe Saving (<code>Ctrl+S</code>)</strong> — Compact <code>Filter ▾</code> &amp; <code>Sort ▾</code> dropdowns, multi-select batch ops, and fast thumbnail grid.</sub>
</p>

- **Single-Row Toolbar & Filter Syntax**: Search and match count on the left, workspace tabs in the center, and two dropdowns on the right:
  - **`Filter ▾`**: Type (`All`, `RAW`, `Animated`, `Static`), thumbnail size (`Small` / `Medium` / `Large`), and `Select All` / `Clear`.
  - **`Sort ▾`**: 6 sort modes (`Name`, `Date Modified`, **`Date Taken`**, `File Size`, `File Type`, **`Shuffle`**) with `Asc` / `Desc` toggle (or **Reshuffle**).
  - Query syntax (combinable with filename search): `ext:cr3`, `ext:jpg,png`, `-ext:gif`, `type:raw` / `type:animated` / `type:static`, `>4k` / `>2k` / `<1080p`, `w>2000`, `h>1000`.
- **Multi-Select & Batch Operations**: Use `Ctrl+Click` / `Shift+Click` / marquee drag / `Select All` to run **Batch Rename** (`{name}`, `{n}`, `{n:03}`, `{date}` tokens, start number & live preview), **Batch Convert & Export** (format, quality, destination folder & Strip EXIF/GPS), **Move to Trash**, or send `2` items to **Dual Compare**.
  - Batch operations use visible selections by default. You can include hidden selections in the dialog. Conversion skips animations and multi-page images unless you choose to export the first frame or page. The results count skipped files separately from failed conversions. To retry these files, enable first-frame or first-page export. You can also retry unfinished items after a cancellation or failure.
- **Safe Saving, Frames & Watermarks**: Press `Ctrl+S` to open Save with **live output size estimation**, per-save format/quality override, **Strip EXIF / GPS privacy metadata**, and collapsible **Frame & Watermark** (`Darkroom`, `Gallery White`, `Minimal Bar` EXIF frames + 4-corner opacity-adjustable text watermarks). Files are written via a temporary file before replacing, and accidental overwrite is blocked on read-only, animated, multi-page, HDR, and temporary clipboard images (guiding you to **Save As**). Quick Edit checks file identity before saving. If another file has replaced the original, even one with the same size and modification time, saving stops and your edits stay open.
- **Desktop Integration & Wallpaper Framing**: Windows supports native drag-out from the header filename, `F2` rename, Recycle Bin / Permanent Delete confirmation, `Ctrl+V` paste, `Ctrl+P` printing, and OneDrive cloud previews. macOS and Linux support Finder/File Manager reveal, CUPS printing, Open With, and `.icloud` placeholder hints. **Set as Desktop Wallpaper** (context menu or `Ctrl+K`) supports multi-monitor selection, taskbar/dock safe-area guides, Fill/Fit/Center/Stretch framing, zoom/pan, auto/custom Hex matte, and renders the wallpaper directly from your framed preview.

### Settings

<p align="center">
  <img src="screenshots/en/settings.webp" alt="Settings" width="100%" />
  <br />
  <sub><strong>Settings (<code>Ctrl+,</code>)</strong> — Six categories: General, Appearance, Viewing, Export, Shortcuts, and About.</sub>
</p>

| Category | Key Options |
| :--- | :--- |
| **General** | Language (`System Auto`, `简体中文`, `繁體中文`, `English`, `日本語`), Opening Images (`Ask`, `Replace`, `New Window`), `Always On Top`, **`Low Resource Mode`**, `Confirm Before Delete`, **Archive Browsing** (7-Zip/NanaZip status, custom extractor path, cache quota `128M–1G`, filename encoding), **RAW Engine**, **Explorer Thumbnail Extension** (Windows-only per-extension toggle for PSD/EXR/DDS/TGA/QOI/KRA/SVG, RAW previews, and automatic handling of WebP/HEIC/AVIF/JXL on Win10/LTSC when system codecs are absent), **Open With / `.desktop` Registration**, **Default Apps** |
| **Appearance** | Theme (`Follow System`, `Dark`, `Light` preview cards), **Interface Scale** (`90/100/110/125/150%` presets + `75%–200%` custom input, independent of canvas pixel zoom), **Accent Color** (`Follow System` / `Custom`), [Photo Appearance](#photo-appearance), `Transparency Grid` (`Dark` / `Light`), `Reduce Transparency`, `Increase Contrast` |
| **Viewing** | `Open Mode`, `Auto-Hide Toolbar When Idle`, `Bottom Filmstrip`, `Zoom Minimap`, `Initial Zoom` (`Fit Stage` / **`Fit Width`** / `Actual 1:1`), `Don't Upscale Small Images`, `Lock Zoom Across Images`, `Pixelated Crisp Zoom`, `ICC Color Management`, [Scroll Wheel](#scroll-wheel), `Loop Folder Navigation`, `Slideshow Interval` (`2s–30s`), **`Shuffle Slideshow Order`**, **`Auto Pure Canvas in Slideshow`**, **`GPS Map Provider`** |
| **Export** | `Default Format` (`Auto`, `PNG`, `JPEG`, `WebP`, `AVIF`, `JXL`, `HEIC`), `Lossy Quality` (`60%–100%`; WebP uses lossy VP8 below 100% and lossless VP8L at 100% / lossless), `Auto-save local edit drafts`, `Keep EXIF Metadata` |
| **Shortcuts** | Search filter, key recording, automatic conflict unbinding, per-row Reset/Unbind, plus collapsible **Secondary Keys** toggle and override indicators (60 core actions editable in the UI + 12 Annotate tool keys customizable via `settings.json` `ann_tool_*`, **72 total**; plus 13 built-in secondary shortcuts) |
| **About** | Version & GitHub links, **Software Updates** (manual check, opt-in 24h auto-check off by default, pre-release channel, **direct official GitHub Releases HTTPS downloads** with resume, release notes preview, strict SHA-256 verification that aborts on mismatch, confirmed portable replace with rollback, unsaved-edit check before installer launch, automatic `updates/` cleanup, and skip version), complete supported format list, and diagnostics |

#### Photo Appearance

In **Settings → Appearance → Photo Appearance**, choose a preset or adjust **Corner Radius** (`0–32 px`), **Shadow** (Off, Subtle, Standard, Strong), and **Subtle Outline** independently. The viewer limits the radius on small images.

![Floating preset, live preview and individual photo appearance controls](screenshots/en/photo-appearance.webp)

| Preset | Corner Radius | Shadow | Subtle Outline |
| :--- | ---: | :--- | :--- |
| Original (default) | 0 px | Standard (original shadow) | On |
| Soft | 8 px | Subtle | On |
| Floating | 16 px | Standard | On |

Drag the radius slider to see the change in **Live Preview**. Double-click the radius value to set it to zero. **Reset Style** restores the Original preset.

The viewer shows these effects when the whole image fits, including in fullscreen and slideshows. Rounded corners, shadows, and outlines also work with **Pixelated Crisp Zoom (`Z`)** enabled. The viewer hides them when you zoom beyond the canvas or use Fit Width, Fit Height, Pure Canvas, Dual-Page Reading, Dual Compare, editing tools, Eyedropper, or Pixel Ruler.

These effects apply only to the canvas. They never alter the original or appear in clipboard copies, saved images, or exports.

#### Low Resource Mode

Enable **Settings → General → App & Window → Low Resource Mode** (off by default; saved as `low_resource_mode` in `settings.json`) on low-RAM PCs, dual-core laptops, or when running alongside heavy apps:

- **What it saves**: Lowers the Go heap target (`384 → 224 MiB`, unless `GOMEMLIMIT` is set), halves the image decode cache (`192 → 96 MiB`), serializes primary decoding (`1` lane vs `2`) with 1-image directional prefetch, caps large-image Fit previews at `1920px` longest edge, reduces thumbnail budgets (Default `48 / 16 MiB`, Gallery `96 / 24 MiB`, Hidden `16 / 8 MiB` vs Normal `112 / 32 MiB`, `144 / 64 MiB`, `48 / 12 MiB`), limits thumbnail workers to `≤ 2`, skips Gallery overscan decode rows, and demotes active `1:1` images to Fit previews while minimized (re-promoting automatically on restore).
- **Subtle trade-offs**: Large (`>1920px`) images show a lighter preview while flipping rapidly, with a brief settle delay (`120 ms` single-step / `150 ms` burst) before full-resolution detail loads when zoomed to `1:1`, editing, or inspecting pixels.
- **What stays identical**: UI appearance, layout, ICC color management, HDR output, and all settled, zoomed, edited, and exported image quality.

## Archive Browsing

<p align="center">
  <img src="screenshots/en/archive.webp" alt="Browsing photos inside an archive" width="100%" />
  <br />
  <sub><strong>Archive Browsing</strong> — Open ZIP/CBZ, TAR series, and 2-level nested archives with CJK encoding detection, plus optional 7-Zip / NanaZip support for 7z, RAR, TAR.XZ/ZST, and encrypted archives.</sub>
</p>

Select an archive with **Open Image**, drop one archive onto the window, or run `aicsiy.exe "D:\Photos\Album.cbz"`. Look for **Archive** in the title bar and use arrow keys or the filmstrip to turn pages. Press `Esc` to cancel a password prompt. Archive entries are read-only; use **Save As** to keep edits outside the archive. Rename, delete, and overwrite apply only to ordinary files.

**Reading progress and bookmarks** are saved with recent files. Reopening an unencrypted archive takes you to the most recently read page across windows, matched by its entry name. Turning pages preserves bookmark changes made in other windows. Press `Ctrl+K` to choose **Bookmark this page**, **Remove page bookmark**, or **Read from the first page**. Search for a bookmarked filename to jump to it. Clearing recent files also clears reading progress and bookmarks.

Archive contents load in the background. Press `Esc` to cancel; if loading fails, you can keep browsing previously opened images. Press `F5` to refresh the list and stay on the current entry if it still exists. Copy Path copies the archive path. Temporary files created when printing or copying from encrypted archives are wiped before exit.

- **Built-In Readers & Nested Archives**: Unencrypted Store/Deflate ZIP/CBZ and TAR / TAR.GZ (`.tgz`) / TAR.BZ2 (`.tbz2`) work out of the box, including **nested sub-archives up to depth 2** (e.g. `Collection.zip|Vol01.cbz|01.jpg`) under strict size/count budgets (`64 MiB` per sub-archive, `256 MiB` total nested containers, `10,000` combined entries, `64` sub-archives max) in natural chapter order.
- **CJK Filename Encoding Detection**: Automatically detects non-UTF-8 Simplified Chinese, Traditional Chinese, Japanese, and Korean filenames; override manually under **Settings → General → Archive Filename Encoding** (`Auto`, `UTF-8`, `GB18030`, `Shift-JIS`, `Big5`, `EUC-KR`, `CP437`).
- **External 7-Zip / NanaZip & Custom Path**: 7z/CB7, RAR/CBR, TAR.XZ (`.txz`) / TAR.ZST (`.tzst`), encrypted archives, and other ZIP compression methods require 7-Zip or NanaZip CLI (`7zz`/`7zzs`/`7z`/`7za`, scanning `/opt/homebrew/bin`, `/usr/local/bin`, and `/opt/local/bin` on macOS and standard paths on Linux; RAR/Zstd support depends on the tool version). Check detection or set a full path under **Settings → General → Archive Browsing**.
- **Cache Quota & Encryption**: Set the solid-archive temp cache limit to `128`, `256` (default), `512`, or `1024 MiB`. Temp caches for encrypted archives stay encrypted on disk and are cleared on switch/close. *(Note: external 7-Zip / NanaZip CLI decryption passes the password via child process arguments, an inherent limitation of the 7z CLI.)*

## Formats, RAW and HDR

**aicsiy** supports **37 viewing extensions** and **11 export formats** in pure Go (`CGO_ENABLED=0`), using Windows WIC hardware-assisted decoding when available with automatic pure-Go fallback. See the [Development Guide](DEVELOPMENT.md) for shader, RAW interface, and ICC implementation details.

### All 37 Viewing Extensions

| Group | Count | Extensions | Notes |
| :--- | :---: | :--- | :--- |
| **Standard, Animated & Vector** | **13** | `.png`, `.apng`, `.jpg`, `.jpeg`, `.jpe`, `.jfif`, `.webp`, `.gif`, `.bmp`, `.dib`, `.tif`, `.tiff`, `.svg` | Common raster & headerless `.dib` images, UltraHDR JPEG fusion, streaming animated WebP, guarded GIF/APNG, multi-page TIFF & 64-bit BigTIFF, and async tiled SVG |
| **Modern & HDR** | **4** | `.avif`, `.heic`, `.heif`, `.jxl` | Pure-Go AVIF / HEIC / HEIF / JPEG XL decoders (with Windows system acceleration for 8-bit SDR HEIC), preserving ICC, PQ/HLG, Apple HDR HEIC, and Gain-Map HDR metadata |
| **Professional & Assets** | **11** | `.exr`, `.psd`, `.dds`, `.tga`, `.ico`, `.cur`, `.qoi`, `.kra`, `.jxr`, `.wdp`, `.hdp` | OpenEXR (incl. PIZ / B44 / B44A / DWAA / DWAB), layered PSD/PSB (incl. 32-bit float HDR, white-matte cleanup, and visible-layer compositing fallback), `.dds`, RLE `.tga`, multi-size `.ico`/`.cur`, `.qoi`, Krita `.kra`, and JPEG XR (`.jxr/.wdp/.hdp`) |
| **Camera RAW** | **9** | `.cr2`, `.cr3`, `.nef`, `.arw`, `.dng`, `.raf`, `.orf`, `.rw2`, `.pef` | Optional pure-Rust library (`aicsiy-raw.dll` on Windows / `libaicsiy_raw.{dylib,so}` on macOS & Linux) enables full-sensor RAW decoding (fast initial preview followed by full-resolution upgrade, 16-bit export source, Display P3 / Adobe RGB, and DNG calibration); falls back cleanly to system decoding or embedded previews. [Benchmarks & color accuracy](PERFORMANCE.md) |

### All 11 Export Extensions

Supported export formats: `.png`, `.jpg`, `.jpeg`, `.webp`, `.avif`, `.jxl`, `.heic`, `.heif`, `.tif`, `.tiff`, `.bmp`.

- **Dual-Mode WebP Encoding**: Built-in pure-Go encoder writes lossy **VP8** (with alpha) below `100%` quality and lossless **VP8L** at `100%` or lossless mode.
- **HDR Export & 16→8 Dithering**: Exports OpenEXR, PQ/HLG, UltraHDR, and Apple HDR images as **16-bit BT.2020/PQ PNG**, **BT.2020/PQ HDR AVIF**, **lossless BT.2100/PQ JXL**, or **10-bit HDR HEIC** with standard luminance metadata; 16-bit down-exports use ordered dithering to reduce banding.
- **Lossless JPEG Rotation & Flip**: MCU-aligned Baseline JPEGs rotate/flip losslessly without re-encoding and reset Orientation to `1`; non-MCU or progressive JPEGs fall back safely to EXIF Orientation tags.
- **Safe EXIF Editing & Metadata Guards**: Edit core EXIF fields on JPEG (`.jpg/.jpeg/.jpe/.jfif`) / PNG / APNG / WebP / TIFF without re-encoding pixels, choosing **Save As…** (default `*_exif.<ext>`) or **Save to This Image**. All writes replace via a temporary file, validate extensions and file headers (excluding TIFF-derived RAWs, BigTIFF, misnamed, read-only, archive, temp, and non-ready files), strip stale unedited embedded thumbnails from edited exports, and keep `.apng` out of static re-encoding.
- **Privacy Toggle**: Keeps EXIF/XMP/IPTC/ICC by default (**Settings → Export**), with per-save **Strip EXIF / GPS privacy metadata** and **Strip Privacy Metadata…** (default **Save As…** `*_clean.<ext>`, or **Save to This Image** when safely overwritable; always retaining ICC for accurate color).

### HDR & Multi-Monitor Color Management

- **Native FP16 HDR Output**: Automatically enables high-precision floating-point composition on Windows HDR monitors for OpenEXR, PQ/HLG, UltraHDR JPEG, Apple HDR HEIC, and Gain-Map AVIF, weighted by live display HDR headroom. Returns cleanly to 8-bit SDR after switching back to SDR assets and recovers automatically from GPU resets or sleep/wake.
- **Multi-OS Display ICC**: Windows, macOS, and Linux automatically read active per-display ICC profiles with GPU-accelerated color calibration, ICC v4 support, black point compensation, and automatic thumbnail refresh when the display profile changes.
- **Cloud Placeholders**: Unhydrated OneDrive / iCloud files read cloud preview thumbnails without downloading originals or blocking local folder thumbnails.

### Test Sample Corpus & Compatibility Suite

All **28 primary format families** are tested against CC0 / Public Domain / BSD-3-Clause samples in [`testdata/samples/`](../testdata/samples/README.md), alongside lightweight fixtures covering all 37 extensions:

```powershell
go test -modfile build/go.hdr.mod -v ./internal/decoder -run TestRepositoryHighResFormatSamplesCompatibility
```

## Keyboard and Mouse Shortcuts

**aicsiy** registers **72 primary shortcuts**. All **60** Viewing, Compare, Quick Edit, and File/System actions can be searched, rebound, unbound, or reset in **Settings → Shortcuts (`Ctrl+,`)** (with a collapsible toggle for the **13** built-in **Secondary Keys**). The **12** annotation tool shortcuts are active in Annotate mode and customizable via `settings.json` (`ann_tool_*`). Binding a conflicting key automatically unbinds the previous action in the overlapping scope.

> [!NOTE]
> On macOS, `Ctrl` in `Mod+...` bindings maps automatically to `⌘ Command`, and UI hints render with `⌘`. Zoom also accepts `Mod+=` / `Mod+-` alongside bare `+` / `-`.

### Viewing & Reading (28 Actions)

| Action | Default | Secondary Keys / Notes | Scope |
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
| Eyedropper & Pixel Ruler | `Shift+I` | 11×11 loupe & unobstructed ruler | Inspect |
| Bottom Filmstrip | `T` | — | Inspect |
| Pin Always On Top | `P` | — | Inspect |
| Pixelated Crisp Zoom | `Z` | — | Global |
| Appearance Theme | `B` | Cycles Follow System / Dark / Light | Global |
| Toggle Gallery Grid | `G` | — | Inspect |
| Dual-Image Compare | `C` | Enters read-only Dual Compare | Inspect |
| Start / Stop Slideshow | `S` | — | Inspect |
| Play / Pause Animation or Slideshow | `Space` | — | Inspect |
| Previous Frame / Page | `,` | — | Inspect |
| Next Frame / Page | `.` | — | Inspect |
| Rename Current Image | `F2` | — | Inspect |
| Refresh Folder & Image | `F5` | — | Inspect |
| Move to Trash | `Delete` | — | Inspect |
| Permanently Delete Image | `Shift+Delete` | Confirmation prompt | Inspect |

### Dual Compare Shortcuts (5 Actions)

| Action | Default | Notes | Scope |
| :--- | :--- | :--- | :--- |
| Switch Compare Focus | `Q` | Switches focus between A and B | Compare |
| Swap Compare Images (A ↔ B) | `X` | Swaps Slot A and Slot B | Compare |
| Toggle Compare Layout | `W` | Cycles Side-by-Side / Top-Bottom / Split / Diff | Compare |
| Toggle Compare Sync Zoom | `K` | Toggles synced zoom & pan relative to fit scale | Compare |
| Pixel Diff Heatmap | `Shift+D` | Toggles diff heatmap (`\|A - B\| × 4`) | Compare |

### Quick Edit & Crop (13 Actions)

| Action | Default | Secondary Keys / Notes | Scope |
| :--- | :--- | :--- | :--- |
| Enter / Exit Quick Edit | `E` | — | Global |
| Crop Tab | `C` | — | Editing |
| Annotate Tab | `A` | — | Editing |
| Hold Original Preview | `\` (Hold) | Temporarily view unedited original | Editing |
| Clipping Warning | `J` | — | Editing |
| Swap Landscape / Portrait Aspect | `X` | — | Crop |
| Cycle Composition Grid | `O` | `Shift+O` flips Golden Spiral | Crop |
| Rotate 90° Clockwise | `R` | — | Global |
| Rotate 90° Counter-Clockwise | `Shift+R` | — | Global |
| Flip Horizontal | `H` | — | Global |
| Flip Vertical | `V` | — | Global |
| Copy Grading Recipe | `Ctrl+Shift+C` | Supports cross-window paste | Editing |
| Paste Grading Recipe | `Ctrl+Shift+V` | — | Editing |

### Annotation Tool Shortcuts (12 Actions)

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

| Action | Default | Secondary Keys / Notes | Scope |
| :--- | :--- | :--- | :--- |
| Open Image... | `Ctrl+O` | — | Global |
| Open Image in New Window... | `Ctrl+Shift+O` | — | Global |
| New Window | `Ctrl+N` | — | Global |
| Close Window | `Ctrl+W` | — | Global |
| Save / Save As Sheet | `Ctrl+S` | — | Global |
| Overwrite Original | `Ctrl+Shift+S` | Guarded on read-only/anim/HDR | Editing |
| Copy Image | `Ctrl+C` | — | Global |
| Copy File Object | `Ctrl+Alt+C` | Explorer file object (Windows) | Global |
| Paste | `Ctrl+V` | Clipboard bitmap or file paths | Global |
| Print Image | `Ctrl+P` | Windows Shell Print / macOS & Linux CUPS `lp` | Global |
| Undo | `Ctrl+Z` | Edit undo | Editing |
| Redo | `Ctrl+Y` | `Ctrl+Shift+Z` | Editing |
| Command Palette | `Ctrl+K` | — | Global |
| Settings | `Ctrl+,` | — | Global |

### Fixed Mouse, Trackpad & Canvas Gestures

| Input | Behavior |
| :--- | :--- |
| **Hold `\`** (Dual Compare) | Temporarily show the other image in the focused pane (or full-frame in Split Curtain) |
| **`Ctrl+Click` Filmstrip Thumb** | Enter Dual Compare with current image (A) and clicked thumbnail (B) |
| **`Ctrl+Click` / `Shift+Click`** (Gallery) | Multi-select individual items or ranges for batch ops or Dual Compare |
| **Eyedropper / Ruler** (`Shift+I`) | Click/`Enter` to copy color (arrow keys nudge `1px`/`10px`); Ruler drag with `Shift` 0°/45°/90° snap, drag endpoints, click badge to copy, right-click exits |
| **Wheel** (viewer) | Zoom at the cursor (default), switch images, or pan according to the [Scroll Wheel](#scroll-wheel) setting |
| **Wheel** in **Fit Width** (`2`) / **Fit Height** | Scroll vertically in Fit Width and horizontally in Fit Height |
| **`Shift+Wheel`** or **horizontal mouse wheel** | Pan horizontally in all three wheel modes when the image is wider than the canvas |
| **`Ctrl+Wheel`** | Zoom at the cursor, including in Fit Width and Fit Height |
| **`Alt+Wheel`** | Fine-tune zoom at the cursor |
| **Two-finger scroll** (trackpad) | Pan in any direction when zoomed in. In Fit to Window (`0`), swipe horizontally over the image to switch images |
| **Pinch** (supported trackpads) | Zoom in or out |
| **Wheel** (Dual Compare) | Targets the pane under the cursor, or the focused image in Split Curtain and Pixel Diff Heatmap. Press `K` to toggle synchronized zoom and pan |
| **Wheel** (Spot Heal) | Adjust the brush radius |
| **Left / Middle / Right Drag** | Pan when zoomed (`Space + Drag` inside Annotate) |
| **Double-Click Canvas** | Toggle cursor-centered `Fit Stage ↔ Actual 1:1` |
| **Drag Header Filename** | Native drag-out with thumbnail preview into Explorer or other apps (Windows) |
| **`Home` / `End`** | Jump to first / last image in folder |
| **`[` / `]`** (Annotate) | Shrink / enlarge Brush, Highlighter, Mosaic Brush, or Eraser |
| **`Ctrl+D` / Arrow Keys** (Annotate Selected) | Duplicate selected annotation / `1px` nudge (`Shift+Arrow` for `5px`) |
| **`Shift` + Draw** (Annotate) | Snap Line to `45°` increments; constrain Square or Circle |
| **`Enter` / `Shift+Enter`** (Text) | Commit annotation / insert newline |
| **`Esc`** | Close active modal → exit Eyedropper/Ruler/Spot Heal → close floating Inspector → exit Pure Canvas → exit Fullscreen → step back from Compare/Crop/Annotate/Edit |

---

[← Back to README](../README.md) · [Architecture & Development →](DEVELOPMENT.md)
