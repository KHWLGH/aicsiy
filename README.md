# aicsiy — All I Can See Is You

> Recommended pronunciation: `/ˈaɪ.siː/` · Pure Go (`CGO_ENABLED=0`) Native GPU Image Viewer & 120Hz Quick Editor

Inspired by r-906's *"あなたしか見えないの" (All I Can See Is You)*, **aicsiy** is a zero-occlusion darkroom image viewer and 120Hz quick editor built in pure Go on top of [`egoist/mygo`](https://github.com/egoist/mygo) (`Direct3D 11` / `Metal` / `OpenGL`), its official `plugins/glass` Apple Liquid Glass renderer, and custom Kage GPU shaders.

## Highlights (`v0.6.0`)

- **Independent Liquid Glass Settings Center (`Ctrl+,` / `⚙`)**
  - Dedicated two-column Apple System Settings-style Liquid Glass interface (`外观与暗房`, `看图与操控`, `快编与导出`, `快捷键与格式`) persisted automatically to `os.UserConfigDir()/aicsiy/settings.json`.
  - Configurable UI language (`跟随系统` / `简体中文` / `English`), 4 darkroom canvas backdrops, 3 optical Liquid Glass refraction presets (`沉稳雾面` / `灵动折射` / `冰晶高透`), mouse wheel behavior (`光标锚点缩放` vs `切换上下张图片`), default `Fit` vs `1:1`, filmstrip & zoom minimap toggles, JPEG export quality (`60%–100%`), overwrite confirmation, and 28-format codec matrix.
- **Crystal-Clear 3-Level Workspace Hierarchy**
  - **Welcome Home**: Flagship twin-aurora Liquid Glass Hero card + clean `[打开 | ⚙ 设置]` top bar.
  - **Inspect Mode**: `[←]` + `[文件名 1/N · 已编辑]` on top-left; `[适应 | 1:1 | 旋转 | 快编 | ⚙]` on top-right; `[< | > | - 100% + | 🎞 胶片条 | ⓘ 信息]` at bottom + floating **Thumbnail Filmstrip (`T`)** + interactive corner **Zoom Navigator Minimap** when roaming past `Fit`.
  - **Pure Image Inspector (`I`)**: Live 64-bin smoothed **RGB + Rec.709 Luma Waveform Histogram**, 5-swatch perceptual **Oklab K-Means++** palette (click to copy `#RRGGBB`), and precision optical glass EXIF/file cards.
- **3-Workspace 120Hz Quick Edit Studio (`E`)**
  - Dedicated top-center segmented Liquid Glass workspace switcher: **`[ ✂ 裁剪构图 | ☀ 光色调节 | ✎ 矢量标注 ]`**.
  - **Workspace 1 — Crop & Geometry (`裁剪构图`)**: Live non-destructive GPU crop (`uCropOrigin`/`uCropSize` applied across Light & Color, Annotate, and Inspect!), 8-handle crop frame with dynamic resize cursors & live output pixel badge (`1600 × 900 px`), 1-click `预览裁剪效果`, 2×2 `左转 90° / 右转 90° / 水平翻转 / 垂直翻转`, 7 aspect presets (`自由 / 原比例 / 16:9 / 4:3 / 3:2 / 1:1 / 9:16`), and custom Kage `BackdropBlur` semicircular magnetic straighten dial (`-15° ~ +15°`).
  - **Workspace 2 — Light & Color (`光色调节`)**: Real-time graded RGB/Luma histogram, 6 darkroom film presets (`原片 / 通透 / 暖阳 / 冷冽 / 银盐黑白 / 高反差`), 6 zero-centered 120Hz GPU sliders (`曝光`, `对比度`, `高光`, `阴影`, `色温`, `饱和度`) with mouse-wheel micro-step & per-slider `↺` reset, `分屏对比` curtain, and 0-frame hold-`\` instant original bypass.
  - **Workspace 3 — Vector & Live Mosaic (`矢量标注`)**: 5 tools (`箭头`, `方框`, `椭圆`, `荧光笔`, and **real live block-sampled pixelation `马赛克`**), 6 ink swatches, `S/M/L` stroke widths, click-to-select + drag-to-move + `Delete` removal, and full snapshot `Ctrl+Z` / `Ctrl+Y` Undo/Redo.
- **Per-Image Session Memory, WYSIWYG Export & Zero-CGo 28-Format Pipeline**
  - Switching images (`←`/`→`) preserves unsaved non-destructive recipes & annotations per image across your browsing session.
  - `Ctrl+C` copies the synthesized result to the clipboard; `Ctrl+S` saves a non-destructive copy (PNG, JPEG, AVIF, JXL, HEIC); `Ctrl+Shift+S` atomically overwrites the original (verified `<= 2/255` GPU-vs-CPU parity).
  - Native pure-Go decoding for PNG, JPEG, WebP, BMP, TIFF, SVG, animated GIF/APNG, AVIF, HEIC/HEIF, JXL, EXR, DDS, TGA, ICO, QOI, KRA, JXR, and 8 camera RAW formats (`.cr2`/`.cr3`/`.nef`/`.arw`/`.dng`/`.raf`/`.orf`/`.rw2`/`.pef`).

## Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `←` / `→` or `A` / `D` | Instant previous / next image (preserving per-image session edits) |
| Wheel / Pinch / Double-click | Figma cursor-anchored zoom (or prev/next image) / toggle `Fit` ↔ `1:1` |
| Right-Click | Open Liquid Glass context menu |
| `Tab` / `F11` / `P` | Pure Canvas mode / Fullscreen mode / Pin always on top |
| `I` / `T` / `B` / `Z` | Toggle Inspector / Filmstrip / Darkroom backdrop / Pixelated crisp zoom |
| `E` / `Esc` / Hold `\` | Toggle Quick Edit / step back one level / instant hold-to-compare Original |
| `R` / `Shift+R` | Rotate 90° clockwise / counter-clockwise |
| `Ctrl+,` / `Ctrl+K` / `Ctrl+O` | Independent Settings Center / Command Palette / Open image(s) |
| `Ctrl+C` / `Ctrl+S` / `Ctrl+Shift+S` | Copy edited image / Save copy / Overwrite original |
| `Ctrl+Z` / `Ctrl+Y` / `Delete` | Undo / Redo / Delete selected vector annotation |

## Build & Test

```bash
# Run full test suite (including real pointer-interaction ui.Tester & WYSIWYG shader/export parity tests)
go test -count=1 ./...

# Windows native GUI single-file build (zero CGo, no WebView2)
go build -tags mygo_nowebview -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy

# Cross-compile from any host (CGO_ENABLED=0)
GOOS=darwin  GOARCH=arm64 go build -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux   GOARCH=amd64 go build -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy
```
