**English** | [简体中文](zh-CN.md)

# 1.1.2 - 2026-12-17

This release delivers a comprehensive **memory footprint & rendering smoothness** overhaul across the GPU renderer, image decoder, prefetch cache, archive reader, and Fluent 2 UI ([User Guide](../../docs/GUIDE.md)).

## Memory & GPU Resource Efficiency

- **Immediate GPU VRAM Reclamation & Drop-on-Upload**: Evicted bitmaps, thumbnails, mip levels, and tiles now immediately release Direct3D 11 textures on idle (via explicit `Dispose()` and `runtime.AddCleanup`) instead of waiting 240+ frames, while full-resolution CPU pixel buffers (`Pix`, `RGBA16F`, `RGBA16U`) are released right after GPU upload — with automatic reload recovery on D3D11 device reset / TDR / sleep-wake / RDP fallback.
- **Eliminated Redundant 16-bit SDR & HDR Copies**: 16-bit SDR PNG/TIFF/PSD assets no longer retain unused 16-bit CPU copies (`wideSource`, saving ~183 MiB per 24MP image); native 16-bit HDR GPU uploads use a zero-allocation fallback stub; `Asset.Close()` fixes the `ReleasePixels()` closure-pin leak; and returning from HDR to SDR automatically reverts the FP16 scRGB swap chain after a 20-second cooldown to reclaim FP16 VRAM and restore display ICC.
- **Right-Sized Cache, GC & Idle Trimming**: Tuned `RingCache` default budget (`960 MiB → 384 MiB`), directional prefetch window (`2 ahead + 1 behind`), in-flight byte reservation, `GOGC=100` / `GOMEMLIMIT=768 MiB`, automatic neighbor trimming on minimize / window hide / Gallery open, folder-switch cleanup of thumbnail/metadata caches, and accurate animated GIF/WebP memory accounting (plus zero-alloc 2-slot ring-buffer WebP playback).
- **Halved Thumbnail RAM**: `ThumbStore` converts thumbnails to premultiplied RGBA and detects alpha off the UI thread, dropping the duplicate `NRGBA` copy immediately.

## Rendering & Interaction Smoothness

- **Zero Mouse-Move Rebuild Overhead**: Eliminated full `View()` tree rebuilds on ordinary cursor movement over visible chrome (preserving idle auto-hide wake and Pure Canvas edge hover), and memoized theme/accent sync and `AICSIY_LOOK` lookups.
- **Native Refresh-Rate Pacing & Non-Blocking Live Resize**: Replaced hardcoded 60 Hz pacing bounds in the Direct3D 11 renderer with native display refresh-rate pacing (`120Hz / 144Hz / 240Hz+`), removed synchronous `DwmFlush()` stalls during live window resize, and added dirty-rect scissoring to HDR FP16 resolve passes.
- **Interactive Motion & UI Responsiveness**: Added dynamic fast bilinear resampling during active pan/zoom/resize/slider gestures with a 70ms high-quality settle frame (preserving 1-tap crispness in Pixelated and snapped 1:1 views), virtualized the Light Table Gallery grid to mount only visible rows + 1-row overscan, prebuilt sharp display mip levels down to `≤256px` off-thread, offloaded Quick Edit histograms / HDR proofing / zoomed SVG rasterization off the UI thread, and collapsed multi-channel histograms from up to 640 fills into batched `FillPath` calls.
- **Faster Decode & Archive I/O**: Fused EXIF orientation (`2..8`) directly into single-pass Windows WIC strip streaming (24bpp/32bpp/converter with 32×32 L1-tiled transpose and zero second full-res buffer), added 32×32 cache-tiled EXIF transposes and parallel chromaticity conversion, switched `MetaStore` archive EXIF reads to cancellable 256 KiB header reads with pooled buffered readers in `imgmeta`, and added forward stream cursors + lock-free spill encryption in archive backends.
