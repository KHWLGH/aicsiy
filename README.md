# aicsiy — All I Can See Is You

> Recommended pronunciation: `/ˈaɪ.siː/` · Pure Go (`CGO_ENABLED=0`) Native GPU Image Viewer & 120Hz Quick Editor

Inspired by r-906's *"あなたしか見えないの" (All I Can See Is You)*, **aicsiy** is a zero-occlusion darkroom image viewer and lightweight 120Hz quick editor built in pure Go on top of [`egoist/mygo`](https://github.com/egoist/mygo) (`Direct3D 11` / `Metal` / `OpenGL`) and its official `plugins/glass` Liquid Glass renderer.

## Features

- **Zero-Occlusion Safe Stage Inset & Decision-1A Roaming**
  - Default `Fit` mode reserves top/bottom `#161618` neutral darkroom margins so floating pills have **0% pixel occlusion**.
  - Zooming past `Fit` (`Zoom > Fit`) expands the image full-bleed underneath the Liquid Glass capsules to activate edge lens refraction; `Tab` hides all controls for 100% pure canvas viewing.
  - Hidden native titlebar (`TitleBarHidden` + `HideWindowButtons`) preserves Windows 11 resize edges, shadows, rounded corners, and **Snap Layouts** (`MaximizeButton`), paired with explicit top-right fade-in `[ — | □ | × ]` glass controls.
- **Zero-CGo Multi-Layer Format Pipeline**
  - **L1 Standard & Animated**: PNG, JPEG, WebP, BMP, TIFF, SVG (with dark-mode media query & unsupported feature detection), animated GIF & APNG (`ui.VideoPlayer`), plus `[i-2, i+2]` sliding-window prefetch cache with `ReleasePixels()`.
  - **L2 Pure-Go SIMD Next-Gen**: AVIF (`gav1d`), HEIC/HEIF (`h265`), JPEG XL (`jxl`, including animated frame sequences) — zero WASM, zero CGo, native AVX2/AVX-512/NEON.
  - **L3 Professional Assets**: OpenEXR (`.exr`), DDS, TGA, ICO, QOI, Krita (`.kra`), JPEG XR (`.jxr`/`.wdp`/`.hdp`).
  - **L4 Camera RAW & Metadata**: Fast EXIF/MakerNote decoding via `imagemeta` plus instant embedded full-size JPEG previews for Canon `.cr3`/`.cr2`, Nikon `.nef`, Sony `.arw`, Adobe `.dng`, Pentax `.pef`, Panasonic `.rw2`, Fujifilm `.raf`, and Olympus `.orf`.
- **Right Collapsible Dual-State Glass Drawer (`I`)**
  - **Inspect Mode**: 5-swatch perceptual **Oklab K-Means++** dominant palette (click to copy `#RRGGBB`), monospace tabular resolution/format/EXIF cards, and clickable shortcut rows.
  - **Quick Edit Mode (`E`)**: In-place morph to `Aspect` presets (`Free`, `16:9`, `1:1`, `4:3`), 120Hz Kage GPU shader adjustments (`Exposure`, `Contrast`, `Warmth` — double-click to reset), bottom semicircular magnetic straighten dial (`-15° ~ +15°`, `±0.3°` magnetic zero snap, auto-zoom anti-black-corner), white L-bracket crop overlay, `Compare` split curtain, hold-`\` instant original bypass, and CleanShot-style vector `Annotate` tools (`Arrow`, `Box`, `Marker`, `Mosaic` with `Ctrl+Z`/`Ctrl+Y`).
- **WYSIWYG Non-Destructive Output & Command Palette**
  - `Ctrl+C` synthesizes the exact edited/annotated result to the system clipboard; `Ctrl+S` atomically saves a non-destructive copy (PNG, JPEG, AVIF, JXL, HEIC) without ever overwriting the original.
  - `Ctrl+K` opens a Raycast-style Liquid Glass Command Palette with fuzzy folder image jump and full command search.

## Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `←` / `→` or `A` / `D` | Instant previous / next image (from `[i-2, i+2]` prefetch pool) |
| Wheel / Pinch / Double-click | Figma cursor-anchored zoom / toggle `Fit` ↔ `1:1` |
| `Tab` / `I` / `P` | Pure Canvas mode / toggle Inspector drawer / Pin always on top |
| `E` / Hold `\` | Toggle Quick Edit dock / instant hold-to-compare Original |
| `Z` / `R` / `B` | Pixelated crisp zoom / Rotate 90° CW / Cycle darkroom backdrop |
| `Ctrl+K` / `Ctrl+O` | Command Palette / Open image(s) |
| `Ctrl+C` / `Ctrl+S` | Copy synthesized image to clipboard / Save non-destructive copy |
| `Ctrl+Z` / `Ctrl+Y` | Undo / Redo vector annotation |

## Build & Test

```bash
# Run full test suite (including headless ui.Tester & WYSIWYG shader/export parity tests)
go test -count=1 ./...

# Windows native GUI single-file build (zero CGo, no WebView2)
go build -tags mygo_nowebview -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy

# Cross-compile from any host (CGO_ENABLED=0)
GOOS=darwin  GOARCH=arm64 go build -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux   GOARCH=amd64 go build -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy

# Regenerate 1024x1024 app icon
go run scripts/genicon.go
```
