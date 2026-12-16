**English** | [简体中文](zh-CN.md)

# 1.1.1 - 2026-12-16

This maintenance release fixes **OpenEXR files with unpopulated all-zero alpha channels rendering fully transparent**, improves **localized release-notes previews in the built-in updater**, and rounds out bilingual documentation, Light Theme screenshots, and GitHub community templates ([User Guide](../../docs/GUIDE.md)).

## Fixed

- **OpenEXR Unpopulated Zero-Alpha Compatibility**: Automatically normalizes OpenEXR files whose `A` channel is zero across the entire image while `R/G/B` carry valid scene radiance (such as ASWF `ScanLines/Carrots.exr` and camera/ACES EXR exports) as opaque, fixing blank checkerboard previews in the viewer, filmstrip, and Gallery while preserving genuine alpha transparency on transparent EXRs.
- **Localized Built-In Updater Release Notes**: In **Settings → About**, Simplified Chinese users now see the localized Chinese section from GitHub Release notes with cleaned Markdown formatting, while English users see the English section without the collapsed `<details>` block or raw Markdown links.
- **UI Copy Polish**: Fixes `Github` casing to `GitHub` in the Simplified Chinese **Settings → About** Star button and documentation.

## Documentation & Community

- **Light Theme & Refreshed Gallery Screenshots**: Adds bilingual Light Theme viewer screenshots (`viewer-light.webp`) to the headless Direct3D 11 capture pipeline, enables GitHub light/dark `<picture>` auto-switching in both READMEs, and refreshes all 19 screenshots (with the OpenEXR sample properly rendered in Gallery).
- **English Performance Report & Docs Polish**: Adds the English [Performance & Visual Verification](../../docs/PERFORMANCE.md) report, updates English doc links, notes `git clone --depth=1` in the development guides, and adds the [LINUX DO](https://linux.do/) community link in both READMEs.
- **GitHub Collaboration Templates**: Adds bilingual Bug Report and Feature Request issue forms plus a Pull Request template under `.github/`.
