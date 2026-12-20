**English** | [简体中文](zh-CN.md)

# 1.1.6 - 2026-12-21

This release fixes animated image playback, corner badge alignment, and background/HDR/archive slot preservation in **Dual-Image Compare** (see the [User Guide](../../docs/GUIDE.md)).

## Fixed

- **Animated images in Dual-Image Compare**: Fixed animated GIF, APNG, WebP, AVIF, HEIF, and JXL assets rendering blank in Side-by-Side, Split Curtain, and Hold-`\` Flicker peek views, and enabled `Space` play/pause and `,`/`.` frame stepping (synchronized across both slots when Sync Lock is enabled).
- **Dual-Image Compare corner badge alignment**: Rebuilt the A/B corner badges as Flexbox rows so the cyan focus dot aligns optically with the label text and text sits vertically centered inside the badge pill, always layered above static and animated media with pointer pass-through.
- **Dual-Image Compare blank panes after backgrounding or HDR/SDR switch**: Fixed `trimCacheToActive` calling `TrimTo(Playlist.Current())` when minimizing/hiding the window (which evicted focused compare slots distinct from the playlist image), ensured `ReloadSDRCache()` restores compare SDR partners after FP16 swap-chain activation, updated `SyncFitProxyHint`/`ReloadCurrentFile`/`filmstrip` for compare slots, ensured opening an archive while in Compare mode exits Compare cleanly, and added foreground prefetch restoration plus loading-state thumbnail fallback.
