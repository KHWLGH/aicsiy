**English** | [简体中文](zh-CN.md)

# 1.1.0 - 2026-12-14

This release brings **native Dark / Light / Follow-System themes, semantic Quick Edit cards, a zero-shift bottom bar, jitter-free sidebar transitions, and a SHA-256 verified built-in updater** to **aicsiy** — staying pure Go (`CGO_ENABLED=0`) with an ~**16.96 MiB** standalone Windows x64 executable ([User Guide](../../docs/GUIDE.md)).

## Added

- **Follow-System / Dark / Light Themes**: Adds visual window preview cards (`Follow System`, `Dark`, `Light`) in **Settings → Appearance** with live OS theme tracking and native Windows 11 DWM rounded dark/light frames. All semantic UI surfaces, Pure Canvas backdrops, histogram/curve plots, WCAG accent contrast, and Fluent 2 acrylic flyouts adapt automatically. Press `B` to cycle themes.
- **Built-In Verified Software Updater (Settings → About)**:
  - Supports manual checks, opt-in 24-hour background checks (**off by default**, with a subtle indicator dot on Settings & About when an update is found), an opt-in pre-release (Beta) channel, and **Skip Version**;
  - Displays release notes previews and streams downloads with live progress and cancellation, enforcing HTTPS, byte-count completeness checks, and **SHA-256 verification** against published `SHA256SUMS.txt` checksums;
  - Deployment-aware asset selection: portable builds (`portable.txt` or standalone folders) download `aicsiy.exe`, validate PE architecture, guard unsaved edits, and require explicit user confirmation before replacing and relaunching; Inno Setup installations and macOS/Linux builds download the matching installer or archive and open it via the OS handler or reveal it in the folder;
  - Automatically cleans up `.old` backup binaries with startup retry backoff and prunes stale temp files and expired installers from `updates/`, plus adds a **Star on GitHub** button in **Settings → About**.
- **Windows 11 Light/Dark Installer Artwork**: Adds matching light and dark Fluent 2 wizard banners and small icons to the [Inno Setup installer](../../packaging/aicsiy.iss).

## Changed

- **Unified Fluent 2 Desktop Chrome**: Replaces legacy System Mica / Ambient Glow backdrops and the Acrylic Opacity slider with clean neutral matte floors (`#18181A` Dark / `#F3F3F5` Light), floating inset right panels, solid WinUI 3 confirmation dialogs, and glare-free matte popovers; the floating filmstrip auto-collapses on zoom and the zoom minimap auto-fades when idle.
- **Zero-Shift Bottom Bar**: Anchors inline animation playback and multi-page controls to the left zone so the centered navigation and rotation cluster stays locked dead-center across static, animated, and multi-page images.
- **Semantic Quick Edit Cards & Crisp 24×24 Icons**: Reorganizes Adjust controls into grouped tonal cards (`Filter Presets`, `Light` with inline `Sliders | Curve` toggle, `Color` with inline `Global | HSL` toggle, and `Detail`), paired with sharper 24×24 vector toolbar and settings icons.
- **Upgrade Note**: The removed `v1.0.0` `bg_style` setting is replaced by `theme_mode` (defaulting to **Follow System**). Users upgrading from `1.0.0` on Windows Light Mode will automatically switch to Light theme on first launch and can switch back to Dark anytime via `B` or **Settings → Appearance**.

## Fixed

- **Zero-Jitter Sidebar Transitions**: Synchronizes integer logical-pixel stage width and safe-inset animation, freezes responsive breakpoints mid-slide, suspends per-frame pixel quantization during motion, and prevents EXIF Inspector flashing when leaving Quick Edit.
- **Light Mode Stage HUD Legibility**: Fixes dark-on-dark unreadable text/icons on the Straighten Ruler angle badge, Crop dimensions badge, and Split Compare handle/badges when running in Light theme.
- **Updater Reliability**: Implements real post-shutdown process relaunch independent of `mygo_nowebview`'s no-op stub (fixing portable replace exiting without restarting), removes unreachable MyGo native updater dead code (~0.40 MiB binary reduction), fixes the non-portable **Open File** button failing on local paths, eliminates `.part` file contention when immediately retrying a canceled download on Windows, and fixes SemVer 2.0.0 numeric pre-release ordering (e.g. `beta.10 > beta.2`).
- **Tooling & Documentation Sync**: Fixes a broken reference in `scripts/gen_screenshots.go`, refreshes all 17 headless Direct3D 11 bilingual screenshots, and updates bilingual docs and Winget manifests.
