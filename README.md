# aicsiy — All I Can See Is You

> **English** · [简体中文](README.zh-CN.md) · [Changelog / 更新日志](CHANGELOG.md)
>
> Recommended pronunciation: `/ˈaɪ.siː/` · Go Native GPU Image Viewer & 120Hz Quick-Edit Workstation (`v0.9.0`)

Inspired by r-906's *"あなたしか見えないの" (All I Can See Is You)*, **aicsiy** is a zero-occlusion darkroom image viewer and 120Hz quick-edit/annotation workstation built on top of [`egoist/mygo`](https://github.com/egoist/mygo) (`Direct3D 11` / `Metal` / `OpenGL`) and custom Kage GPU shaders—delivering native Windows 11 Dark Acrylic and Apple Liquid Glass aesthetics using native graphics APIs.

---

## Highlights (`v0.9.0`)

- **Apple-Style Liquid Glass Customization & Persistent Dark Acrylic**
  - Modeled after iOS 26.1 / macOS 26 Tahoe **Appearance → Liquid Glass**: switch between **`Clear`** (luminous optical refraction) and **`Tinted`** (higher smoked legibility contrast), fine-tune continuous **`Tint Level` (`0%–100%`)**, and toggle native accessibility options **`Reduce Transparency`** (solid high-legibility dark surfaces, automatically dimming glass tint controls) and **`Increase Contrast`** (crisp reinforced rims & borders) live across all capsules, menus, and the straighten dial.
  - Platform-native **Dark Acrylic** stays translucent when unfocused, transitions smoothly across window resize/minimize without visual flashes, includes a continuous **`Acrylic Tint` (`0%–85%`)** slider, and switches cleanly (`B`) with **Neutral Charcoal (`#161618`)** and **Pure Black (`#0A0A0C`)**.
- **True Multi-Instance Windows & Configurable Open Target (`Ctrl+N` / `Ctrl+Shift+O`)**
  - Run multiple independent `aicsiy` windows side-by-side to compare photos concurrently. When opening, dropping, or pasting images into an active window, choose between **Open in New Window** or **Replace Current Image** (with "Remember my choice" and an `Ask / Replace / New Window` preference in **Settings → Viewing**).
- **VS Code-Style Viewer Welcome & Unified Liquid Glass Settings**
  - Open left-aligned Dark Acrylic Welcome page tailored for image viewing (**Start**: Open Image, Open Folder, Paste, New Window; **Recent**: persistent list of recently viewed images with one-click Clear) backed by a soft readability veil.
  - Liquid Glass Settings window (`Appearance / Viewing / Export / Shortcuts / About`) with floating macOS Tahoe-style inset frosted sidebar and zero AI-slop clutter.
- **Minimalist iOS Camera-Style Zoom Scrubber**
  - Streamlined into a single `%` focal pill across Inspect, Quick Edit, and Annotate (click to expand, drag to scrub, scroll for `±1%`, double-click for `Fit ↔ 1:1`); clicking unfurls a compact Liquid Glass pill with borderless stops (`Fit · 0.5× · 1× · 2× · 4×`) and directly etched vertical ticks.
- **128-Bin Column Histogram & Rich 3×2 Bento Inspector (`I`)**
  - Interactive 128-bin vertical column histogram with selectable **RGB / Luma / R / G / B** channels and shadow/highlight/mean-luma metrics.
  - Oklab K-Means++ 5-swatch palette + click-to-copy 3×2 Bento spec cards (dimensions, megapixels, exact aspect, file size, VRAM/RAM estimate, color space, alpha channel, DPI, modified time) and rich camera EXIF (body, lens, aperture, shutter, ISO, focal length, 35mm equiv, exposure bias, white balance, metering, GPS).
- **120Hz Quick Edit Studio (`E`) & Dedicated 10-Tool Annotation Workspace**
  - Translucent Liquid Glass arc straighten dial aligned on the exact image centerline (`-15° ~ +15°`, zero-snap, double-click reset), mutually exclusive Crop handles and Split-Curtain comparison, 6 film presets, 9 real-time GPU sliders, top-bar zoom + Undo/Redo, and an unsaved-edits confirmation guard (**Save to This Image / Save As / Don't Save**) whenever finishing edits or switching/opening/pasting/dropping images.
  - Dedicated zoomable 11-tool **Annotate** workspace featuring Select/Pan, Arrow, Line, Rectangle, Ellipse, Freehand Pen, Highlighter, Step Counter, multi-style inline CJK Text (borderless Plain style, zero alignment drift, and a **searchable system Font Picker** with CJK/English alias matching), multi-shape/multi-mode **Mosaic** (`Rect / Ellipse / Brush` × `Pixelate / Blur / Crystal`), a **120Hz isotropic auto-hiding Eraser** (two-stage cached mosaic cutouts + Partial/Object modes), independent continuous **Brush (`2–64 px`) & Eraser (`6–80 px`) size sliders** (`[` / `]` hotkeys), custom HSV/Hex color picker, and drag-reorderable layers with right-click menu.
- **Interactive HUD Toasts, Dedicated Settings About Tab & 28 Native Formats**
  - Click-to-copy and dismissible top-right HUD notifications (ideal for copying error details).
  - Grounded unified Settings Center with **Appearance / Viewing & System / Edit & Export / Shortcuts & Codecs / About** (`v0.9.0` version badge, runtime/engine specs, one-click Copy Version Info, and Reveal Config).
  - Image decoding covers PNG, JPEG, WebP, BMP, TIFF, SVG, GIF, APNG, AVIF, HEIC, HEIF, JXL, EXR, DDS, TGA, ICO, QOI, KRA, JXR and nine camera RAW formats (`CGO_ENABLED=0`, zero C/C++ dependencies). Opening a RAW file displays the embedded camera preview immediately (`<10ms`) and upgrades the same canvas in-place to the full-resolution sensor image via Windows' native `Microsoft Raw Image Decoder` / WIC codecs (falling back to the embedded JPEG only when no OS codec is available). Windows file associations use `HKCU`.
  - Windows displays static HDR photos (linear EXR, CICP PQ/HLG PNG/HEIC/AVIF/JXL, and ISO 21496-1 Gain-Map AVIF) directly on the main canvas via GPU shader decoding and FP16 scRGB composition. Exposure, color, crop, zoom and split comparison update live at 120Hz. HDR PNG export writes 16-bit BT.2020/PQ samples with a `cICP` tag; JPEG and other SDR exports apply tone mapping.

---

## Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `←` / `→`, `A` / `D`, `PgUp` / `PgDn`, `Home` / `End` | Previous / next / first / last image (preserving per-image session edits) |
| Wheel / Pinch / Double-Click | Cursor-anchored stepless zoom (or navigate images) / toggle `Fit` ↔ `1:1` |
| `Ctrl+N` / `Ctrl+O` / `Ctrl+V` / Right-Click | New window / Open image(s) / Paste clipboard image or file / Context menu |
| `Tab` / `F11` / `P` | Pure Canvas mode / Fullscreen mode / Pin always on top |
| `I` / `T` / `B` / `Z` / `Alt+Enter` | Toggle Inspector / Filmstrip / Darkroom backdrop / Crisp pixel zoom / Inspector |
| `E` / `Esc` / Hold `\` | Toggle Quick Edit / unwind one level / instant hold-to-compare Original |
| `R` / `Shift+R` | Rotate 90° clockwise (`↻`) / counter-clockwise (`↺`) |
| `Ctrl+,` / `Ctrl+K` | Settings Center / Command Palette (fuzzy commands & same-folder jump) |
| `Ctrl+C` / `Ctrl+S` / `Ctrl+Shift+S` | Copy edited image / Save prompt / Atomic overwrite original |
| `Ctrl+Z` / `Ctrl+Y` / `Delete` | Undo / Redo / Delete selected annotation (or move to Recycle Bin in Inspect) |

---

## Build & Test

```bash
# Regenerate multi-DPI icon.ico + Windows PE .syso resources (optional, already committed)
go run scripts/genicon.go

# Run full test suite (all 7 packages, including headless ui.Tester & WYSIWYG export parity tests)
go test -count=1 ./...

# Windows single-executable pure-Go release (CGO_ENABLED=0; applies patches/mygo-hdr.patch into OS cache)
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# Plain standard Go build (also works out of the box without any local patch step)
CGO_ENABLED=0 go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy

# Cross-compile from any host (CGO_ENABLED=0)
GOOS=darwin GOARCH=arm64 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux  GOARCH=amd64 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy
```
