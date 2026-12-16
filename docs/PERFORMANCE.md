[← aicsiy](../README.md) · [User Guide](GUIDE.md) · [Development](DEVELOPMENT.md) · **Performance** · [简体中文](PERFORMANCE.zh-CN.md)

# Desktop Performance & Visual Verification

Baseline is commit `91c0a04` with the Windows release configuration. Both builds were benchmarked on the same Intel Core Ultra 9 285H with Go 1.27.4, `CGO_ENABLED=0`, 16 Go logical processors, and identical test inputs and shaders. Packages ran serially (`-p 1`), alternating build order across 5 runs. The tables below report medians; allocation counts come from Go's `-benchmem`. Close timings should be interpreted alongside normal host variance.

## Opening, Browsing & Export

| Operation | Baseline ms | Current ms | Baseline B/op | Current B/op |
|---|---:|---:|---:|---:|
| 24 MP YCbCr image to 512 px preview | 15.483 | 2.884 | 720,976 | 721,680 |
| 5278×3519 NRGBA image to preview | 0.815 | 0.804 | 721,714 | 721,679 |
| 5278×3519 RGBA halve | 4.795 | 4.019 | 18,583,678 | 18,583,363 |
| iPhone SE DNG first drawable image | 3.946 | 3.755 | 4,833,141 | 4,818,686 |
| EOS R6 CR3 first drawable image | 8.457 | 7.986 | 12,492,729 | 12,483,381 |
| OpenEXR first drawable image | 7.701 | 6.884 | 11,240,182 | 11,126,469 |
| 5K JPEG first drawable image | 61.418 | 59.374 | 111,145,298 | 111,035,288 |
| 1920×1080 NRGBA animation snapshot | 2.797 | 0.749 | 8,299,803 | 1,061 |
| Gallery open with 10,000 results | 0.567 | 0.142 | 1,834,788 | 401,416 |
| Gallery filter `im78旅` across 10,000 filenames | 1.580 | 0.447 | 280,704 | 40,704 |
| Inspector 5-swatch palette from 128×96 thumb | 0.917 | 0.561 | 549,962 | 295,826 |
| 2560×1700 90° rotation export | 3.644 | 2.679 | 17,415,413 | 17,415,150 |
| Same-size rotate, exposure, warmth, clarity, sharpen & vignette | 70.574 | 62.149 | 17,415,400 | 17,415,246 |
| Same-size clipboard PNG encode | 80.690 | 49.953 | 1,186,587 | 1,185,534 |
| Same-size opaque JPEG/BMP matte flattening | 2.540 | 1.513 | 17,409,337 | 64 |
| 640×480 lossless WebP export | 2.115 | 2.086 | 1,567,371 | 1,510,054 |

First-image benchmarks include file read, decode, and `DisplayBitmap(3)`; RAW uses the embedded preview. Matte flattening measures only pre-encode pixel preparation. RGBA preview reuses column indices, avoiding `outWidth × samplesPerAxis × sizeof(int)` allocations. YCbCr preview partitions identical sampling across row stripes (~704 bytes extra per call). Animation reuses the destination frame, rotation reads source rows in 32-row bands, opaque images share read-only pixels with encoders, and lossless WebP forwards encoded output directly. Palette extraction preallocates by sample count, and gallery search folds the query pattern once per lookup.

On platforms without a full-sensor RAW decoder, opening RAW files extracts embedded JPEGs via a seekable stream when file indexing is available, avoiding whole-file allocations (e.g. 11,205,206 bytes for the repository EOS R6 CR3) while falling back to scanning when needed.

## Seven Workspaces

`BenchmarkWorkspaceFrame` drives a 1280×800 headless MyGo UI with the same 640×480 PNG and warmed layout. It measures application UI update cost; display refresh, GPU presentation, and input-to-photon latency should be measured on target hardware.

| Workspace | Baseline µs | Current µs | Baseline allocs/op | Current allocs/op |
|---|---:|---:|---:|---:|
| Viewer | 41.2 | 28.8 | 357 | 213 |
| Inspector | 169.7 | 129.7 | 932 | 313 |
| Adjust | 194.7 | 142.7 | 1,255 | 493 |
| Crop | 232.6 | 172.1 | 1,332 | 525 |
| Annotate | 116.6 | 80.6 | 811 | 299 |
| Gallery | 69.7 | 49.9 | 383 | 112 |
| Settings | 116.3 | 85.2 | 647 | 139 |

## Visual Equivalence, Binary Size & Platform Coverage

On an Intel Arc 140T using Direct3D 11 and each revision's release flags, Pure Canvas and all seven workspaces in English and Simplified Chinese were rendered (15 screenshots of 2560×1600 per set; 61,440,000 pixels compared). Differing RGB pixels: **0**, max per-channel absolute error: **0/255**. Windows runtime-shader, precompiled-shader, HDR pipeline, and all 28 format-family decode/thumbnail tests pass.

| Executable | amd64 bytes | arm64 bytes |
|---|---:|---:|
| Windows | 17,199,616 | 15,087,616 |
| macOS | 22,436,928 | 20,167,826 |
| Linux | 21,627,107 | 19,267,811 |

Windows x64 baseline was 15,836,160 bytes; restoring standard Go inlining added 1.30 MiB. Build scripts enforce a **31,457,280-byte (30 MiB)** cap per executable, and packaging checks archives and installers as well.

All six build targets were verified on Windows, and macOS arm64 / Linux amd64 test binaries cross-compile cleanly. Repository CI runs native macOS and Linux test suites plus a real Linux window-open smoke test; pixel diffs run on Windows. macOS and Linux support core viewing, editing, and export; D3D11 FP16 HDR output, WIC full-sensor RAW development, and Windows Shell integrations (print, wallpaper, file associations) are Windows-specific.

## Reproducing

Run in PowerShell from the repository root (`-p 1` avoids cross-package CPU contention). For rotation alone use `-bench 'BenchmarkRenderEdited5K/ungraded' -benchtime 750ms`; use `350ms` for the remaining entries.

```powershell
$env:CGO_ENABLED = '0'
go run ./scripts/patch_mygo.go
$tags = 'mygo_nowebview,mygo_noinspector,mygo_nodownload,aicsiy_precompiled_shaders'
go test -p 1 -modfile build/go.hdr.mod -tags $tags -run '^$' -bench . -benchmem -benchtime 350ms -count 5 ./internal/app ./internal/cache ./internal/decoder ./internal/editor ./internal/ui
go test -modfile build/go.hdr.mod -count=1 ./...
go test -modfile build/go.hdr.mod -tags "$tags,aicsiy_hdrtest" -count=1 ./...
go run -modfile build/go.hdr.mod -tags $tags ./scripts/gen_screenshots.go -out build/visual-check
```

See [Development Guide](DEVELOPMENT.md) for reproducible builds and binary size checks.
