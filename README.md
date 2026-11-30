# aicsiy — All I Can See Is You

> Recommended pronunciation: `/ˈaɪ.siː/` · Pure Go (`CGO_ENABLED=0`) Native GPU Image Viewer & 120Hz Quick Editor

Inspired by r-906's *"あなたしか見えないの" (All I Can See Is You)*, **aicsiy** is a zero-occlusion darkroom image viewer and 120Hz quick editor built in pure Go on top of [`egoist/mygo`](https://github.com/egoist/mygo) (`Direct3D 11` / `Metal` / `OpenGL`), its official `plugins/glass` Apple Liquid Glass renderer, and custom Kage GPU shaders.

## Highlights (`v0.7.0`)

- **Strict Apple Liquid Glass HIG Layering & Always-Visible Window Controls**
  - **Floating Navigation Layer (`NSGlassEffectView`)**: Top capsules, bottom dock, closed-chord semicircular straighten dial, floating 10-icon annotation bar, and modal outer shells use genuine optical refraction (`Regular` at rest, transitioning to high-clarity `Clear` lens glass when zoomed photos roam underneath) with zero muddy black drop shadows.
  - **Calm Matte Content Layer**: Sidebars and the Settings Center strictly use calm Apple HIG matte grouped cards and recessed segmented tracks—eliminating *Glass-on-Glass* visual clutter.
  - **Always-Visible Liquid Glass Window Controls (`[ — | □ | × ]`)**: Full-time `Height(36)` / `Radius(18)` Liquid Glass window capsule in normal modes (auto-hiding strictly in `Tab` Pure Canvas mode), seamlessly switching to borderless matte buttons over open sidebars, with native Windows 11 `MaximizeButton` Snap Layouts.
- **Default Platform-Adaptive Dark Acrylic Backdrop (`暗色亚克力`)**
  - Defaults to native OS Dark Acrylic / Vibrancy (`VibrancyAcrylic` with deep `#121316` darkroom veil), switchable live (`B` or Settings) with reference `无色偏炭灰 (#161618)` and `极夜纯黑 (#0A0A0C)`.
- **Main Inspect Workspace & Dual-Direction Icon Rotation**
  - Top capsules: `[←]` + `[文件名 1/N · 已编辑]` on left; `[适应 | 1:1 | ↺ | ↻ | 快编 | ⚙]` + `[ — | □ | × ]` on right (`↺` counter-clockwise `Shift+R` & `↻` clockwise `R`).
  - Bottom dock `[< | > | - 100% + | 🎞 胶片条 | ⓘ 信息]`, floating **Thumbnail Filmstrip (`T`)**, corner **Zoom Navigator Minimap**, and pure **Image Inspector (`I`)** with 64-bin RGB/Luma histogram, Oklab K-Means++ palette, and matte EXIF cards.
- **1:1 Blueprint `图 2` 120Hz Quick Edit Studio (`E`)**
  - **Floating Bottom Dial Dock (`Bottom(14)`)**: **`[ ✂ 裁剪 ]` `[ ↻ 旋转 90° ]` `( -15° · 0.0° · +15° 悬空闭合圆角底弦半圆拨盘 )` `[ ✎ 标注 ]` `[ ◫ 对比 ]`** with responsive dial sizing (`308–388 DIP`) and custom Kage `sdDome` shader.
  - **9-Zone Declarative Crop Cursors**: Dedicated hit zones (`NWSE`, `NESW`, `EW`, `NS`, `Move`) for instant OS cursor feedback while resizing or panning the non-destructive crop frame.
  - **Zero-Duplication Right Sidebar**: Live graded RGB/Luma histogram, `裁剪比例` segmented control (`自由 / 原图 / 16:9 / 4:3 / 1:1`) with inline `[⇆][⇅]` mirror buttons, `光色调节` (5 film presets + 6 zero-centered 120Hz GPU sliders), and `[重置] [❐] [保存副本 Ctrl+S]`.
- **10-Tool Floating Quick Annotation Bar**
  - Single-row Liquid Glass bar (`选择/移动`, `箭头`, `直线` Shift 45°, `矩形` Shift square, `椭圆` Shift circle, `画笔`, `荧光笔`, `序号 ①②③`, `文字` inline CJK input, and live pixel-sampled `马赛克`), 6 ink dots, 3 visual stroke dots, endpoint/corner drag-resize, and `Ctrl+Z` / `Ctrl+Y` Undo/Redo.
- **First-Class Windows 11 Integration & Multi-DPI `.exe` Icon**
  - Embedded 7-size (`16–256px`) twin-prism icon, `PerMonitorV2` + `UTF-8` Win11 manifest, and `VS_VERSIONINFO` via pure-Go `.syso` generation (`scripts/genicon.go`).
  - `Ctrl+V` clipboard screenshot/file paste, `Delete` to Recycle Bin, Taskbar `JumpList` + Recent Documents, and 1-click user-scope (`HKCU`, zero UAC) Windows `"Open With"` registration in Settings.
  - Pure-Go 28-format decoder (PNG, JPEG, WebP, BMP, TIFF, SVG, GIF/APNG, AVIF, HEIC, JXL, EXR, DDS, TGA, ICO, QOI, KRA, JXR, and 8 camera RAW formats) + WYSIWYG CPU export (`Ctrl+C`, `Ctrl+S`, `Ctrl+Shift+S`).

## Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `←` / `→`, `Home` / `End`, `PgUp` / `PgDn` | Previous / next / first / last image (preserving per-image session edits) |
| Wheel / Pinch / Double-click | Figma cursor-anchored zoom (or prev/next image) / toggle `Fit` ↔ `1:1` |
| `Ctrl+O` / `Ctrl+V` / Right-Click | Open image(s) / Paste screenshot or image from clipboard / Context menu |
| `Tab` / `F11` / `P` | Pure Canvas mode / Fullscreen mode / Pin always on top |
| `I` / `T` / `B` / `Z` / `Alt+Enter` | Toggle Inspector / Filmstrip / Darkroom backdrop / Crisp pixel zoom / Inspector |
| `E` / `Esc` / Hold `\` | Toggle Quick Edit / step back one level / instant hold-to-compare Original |
| `R` / `Shift+R` | Rotate 90° clockwise (`↻`) / counter-clockwise (`↺`) |
| `Ctrl+,` / `Ctrl+K` | Independent Settings Center / Command Palette |
| `Ctrl+C` / `Ctrl+S` / `Ctrl+Shift+S` | Copy edited image / Save copy / Overwrite original |
| `Ctrl+Z` / `Ctrl+Y` / `Delete` | Undo / Redo / Delete selected annotation (or move image to Recycle Bin in Inspect) |

## Build & Test

```bash
# Regenerate multi-DPI icon.ico + Windows PE .syso resources (optional, already committed)
go run scripts/genicon.go

# Run full test suite (all 7 packages, including ui.Tester & WYSIWYG export parity tests)
go test -count=1 ./...

# Windows native GUI single-file build with embedded icon & manifest (zero CGo, no WebView2)
go build -tags mygo_nowebview -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy

# Cross-compile from any host (CGO_ENABLED=0)
GOOS=darwin  GOARCH=arm64 go build -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux   GOARCH=amd64 go build -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy
```
