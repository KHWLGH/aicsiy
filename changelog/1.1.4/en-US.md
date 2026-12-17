**English** | [简体中文](zh-CN.md)

# 1.1.4 - 2026-12-18

This release introduces an **interactive Desktop Wallpaper Crop & Framing modal** ([#2](https://github.com/KHWLGH/aicsiy/issues/2)) and **customizable GitHub acceleration mirror support with built-in connection testing** for the updater, while maintaining a pure-Go zero-CGO build and mandatory SHA-256 verification (see the [User Guide](../../docs/GUIDE.md)).

## Added

- **Interactive Desktop Wallpaper Crop & Framing Modal ([#2](https://github.com/KHWLGH/aicsiy/issues/2))**:
  - Choosing **Set as Desktop Wallpaper** from the context menu or Command Palette (`Ctrl+K`) now opens a Fluent 2 in-window framing dialog instead of silently overwriting the wallpaper (supporting regular files, active unsaved edits/crops/annotations, and archive entries).
  - **Per-Monitor Targeting & Taskbar Safe-Area Overlay**: On Windows, enumerates connected displays via zero-CGO `EnumDisplayMonitors` and applies wallpapers per display or across all monitors through `IDesktopWallpaper` COM (with automatic registry + `SystemParametersInfoW` fallback). The live preview matches the target monitor's aspect ratio and resolution with a toggleable Windows taskbar safe-area guide.
  - **Interactive Zoom, Pan & Matte Fill**: Supports **Fill**, **Fit**, **Center**, and **Stretch** modes, smooth scroll-wheel / slider zoom, drag-to-pan with smart edge clamping (preventing accidental background slivers when covering the screen while allowing free placement inside bounds for Fit/Center), double-click reset, and automatic dominant-color / preset / custom Hex matte backgrounds for letterboxed or transparent images.
  - **WYSIWYG High-Quality Rendering**: Renders the framed composition (including active orientation, grading, crop, annotations, and matte fill) at exact target monitor pixel dimensions using high-quality Catmull-Rom / Lanczos resampling before applying.
- **Customizable GitHub Acceleration Mirror & Connection Test**:
  - Added **GitHub Acceleration Mirror** under **Settings → About → Software Updates** (blank by default for direct GitHub; no third-party proxy URL is prefilled or shipped). Displays supported HTTPS format syntax only — prefix (`https://host/`) or template (`https://host/?url={url}`) — strictly requiring HTTPS and rejecting plain `http://` or malformed URLs.
  - Added inline **Test** and **Clear** actions to probe live connectivity and latency (ms) for either direct GitHub or the configured mirror, surfacing concrete error feedback inline without persisting invalid input.
  - **Resilient Fallback & Mandatory Integrity Verification**: Update checks gracefully fall back from direct API → mirrored API → mirrored `github.com` `releases.atom` + `SHA256SUMS.txt` (working seamlessly with `github.com`-only reverse proxies). Asset downloads automatically fall back to direct GitHub if the mirror fails, and every package still requires strict **SHA-256** verification before replacement or installer launch.
