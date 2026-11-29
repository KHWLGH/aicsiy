# aicsiy — All I Can See Is You

> Recommended pronunciation: `/ˈaɪ.siː/` · Pure Go (`CGO_ENABLED=0`) Native GPU Image Viewer & 120Hz Quick Editor

Inspired by r-906's *"あなたしか見えないの" (All I Can See Is You)*, **aicsiy** is a zero-occlusion darkroom image viewer and lightweight 120Hz quick editor built in pure Go on top of [`egoist/mygo`](https://github.com/egoist/mygo) (`Direct3D 11` / `Metal` / `OpenGL`), its official `plugins/glass` Apple Liquid Glass renderer, and custom Kage GPU shaders.

## Highlights (`v0.5.0`)

- **Complete Bilingual Localization (`zh-Hans` / `en`)**
  - Automatically follows OS display languages (`PreferredLanguages`) with bundled MyGo Chinese platform catalogs (`mygo/locales/zh-Hans`) and native localized Open/Folder/Save dialogs.
  - Switch instantaneously at runtime from the Welcome bar, Inspector drawer, Right-Click Context Menu, or `Ctrl+K` Command Palette.
- **Zero-Occlusion Safe Stage Inset & Unified Apple Liquid Glass**
  - Default `Fit` mode reserves top/bottom `#161618` darkroom margins with a subtle Oklab ambient chromatic aura and gallery print shadow — **0% pixel occlusion** over the image.
  - Zooming past `Fit` (`Zoom > Fit`) unclips full-bleed so the image slides beneath the floating `ClearStageGlass` capsules to activate optical lens rim refraction; `Tab` enters 100% Pure Canvas mode with a hover-reveal bottom exit pill.
  - Active-image top bar shows a hierarchical Back button (`← 完成标注` → `← 返回检视` → `← 关闭图片返回主页`), current image filename (middle-truncated), playlist counter `1/N`, and live `已编辑` badge.
  - Hidden native titlebar (`TitleBarHidden` + `HideWindowButtons`) preserves Windows 11 resize edges, shadows, rounded corners, and **Snap Layouts** (`MaximizeButton`), paired with explicit top-right fade-in `[ — | □ | × ]` glass controls and non-blocking top-center Liquid Glass toast pills.
- **Liquid Glass Right-Click Context Menu & File Explorer Integration**
  - Native right-click anywhere on the canvas (Welcome, Inspect, Quick Edit, or Pure Canvas) opens a translucent Liquid Glass context menu with `视图与暗房` submenu, backdrop radio switcher, `在资源管理器中显示`, `复制文件路径`, `关闭图片`, and `移至回收站`.
- **Zero-CGo Multi-Layer Format Pipeline**
  - **L1 Standard & Animated**: PNG, JPEG, WebP, BMP, TIFF, SVG (with dark-mode media query & unsupported feature detection), animated GIF & APNG (`ui.VideoPlayer`), plus `[i-2, i+2]` sliding-window prefetch cache with `ReleasePixels()`.
  - **L2 Pure-Go SIMD Next-Gen**: AVIF (`gav1d`), HEIC/HEIF (`h265`), JPEG XL (`jxl`, including animated frame sequences) — zero WASM, zero CGo, native AVX2/AVX-512/NEON.
  - **L3 Professional Assets**: OpenEXR (`.exr`), DDS, TGA, ICO, QOI, Krita (`.kra`), JPEG XR (`.jxr`/`.wdp`/`.hdp`).
  - **L4 Camera RAW & Metadata**: Fast EXIF/MakerNote decoding via `imagemeta` plus instant embedded full-size JPEG previews for Canon `.cr3`/`.cr2`, Nikon `.nef`, Sony `.arw`, Adobe `.dng`, Pentax `.pef`, Panasonic `.rw2`, Fujifilm `.raf`, and Olympus `.orf`.
- **Translucent Right Dual-State Glass Drawer (`I`) & 120Hz Quick Edit (`E`)**
  - **Inspect Mode**: 5-swatch perceptual **Oklab K-Means++** dominant palette (click to copy `#RRGGBB`), monospace tabular resolution/format/EXIF cards, and clickable shortcut rows.
  - **Quick Edit Mode (`E`)**: In-place morph to `Aspect` presets (`自由` / `16:9` / `1:1` / `4:3`), 120Hz Kage GPU shader adjustments (`曝光`, `对比度`, `色温` — double-click to reset), custom Kage `BackdropBlur` refractive semicircular magnetic straighten dial (`-15° ~ +15°`, `±0.3°` magnetic zero snap, auto-zoom anti-black-corner), 4-corner + 4-edge + interior-move white L-bracket crop overlay, `分屏对比` curtain, 0-frame hold-`\` instant original bypass, and CleanShot-style vector `标注` tools (`箭头`, `方框`, `荧光笔`, `马赛克` with `Ctrl+Z`/`Ctrl+Y`).
- **WYSIWYG Non-Destructive Output & Command Palette (`Ctrl+K`)**
  - `Ctrl+C` synthesizes the exact edited/annotated result to the system clipboard; `Ctrl+S` atomically saves a non-destructive copy (PNG, JPEG, AVIF, JXL, HEIC) without ever overwriting the original.
  - `Ctrl+K` opens a Raycast-style Liquid Glass Command Palette with Up/Down keyboard navigation, fuzzy folder image jump, and full command search.

## Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `←` / `→` or `A` / `D` | Instant previous / next image (from `[i-2, i+2]` prefetch pool) |
| Wheel / Pinch / Double-click | Figma cursor-anchored zoom / toggle `Fit` ↔ `1:1` |
| Right-Click | Open Liquid Glass context menu |
| `Tab` / `I` / `P` | Pure Canvas mode / toggle Inspector drawer / Pin always on top |
| `E` / `Esc` / Hold `\` | Toggle Quick Edit / step back one level / instant hold-to-compare Original |
| `Z` / `R` / `Shift+R` / `B` | Pixelated crisp zoom / Rotate 90° CW / CCW / Cycle darkroom backdrop |
| `Ctrl+K` / `Ctrl+O` | Command Palette / Open image(s) |
| `Ctrl+C` / `Ctrl+S` | Copy synthesized image to clipboard / Save non-destructive copy |
| `Ctrl+Z` / `Ctrl+Y` | Undo / Redo vector annotation |

## Build & Test

```bash
# Run full test suite (including real pointer-interaction ui.Tester & WYSIWYG shader/export parity tests)
go test -count=1 ./...

# Windows native GUI single-file build (zero CGo, no WebView2)
go build -tags mygo_nowebview -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy

# Cross-compile from any host (CGO_ENABLED=0)
GOOS=darwin  GOARCH=arm64 go build -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux   GOARCH=amd64 go build -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy

# Regenerate 1024x1024 app icon
go run scripts/genicon.go
```
