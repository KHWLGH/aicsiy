[← aicsiy](../README.md) · [User Guide](GUIDE.md) · [Development](DEVELOPMENT.md) · **Performance** · [Changelog](../CHANGELOG.md) | [简体中文](PERFORMANCE.zh-CN.md)

# Desktop Performance & Visual Verification

[v1.1.2 vs v1.1.1 Overhaul](#v112-vs-v111-memory--smoothness-benchmarks) · [Opening, Browsing & Export](#opening-browsing--export) · [Seven Workspaces](#seven-workspaces) · [Visual Equivalence & Binary Size](#visual-equivalence-binary-size--platform-coverage) · [Reproducing](#reproducing)

## v1.1.2 vs v1.1.1 Memory & Smoothness Benchmarks

Head-to-head comparison of **v1.1.1 (`be13b24`, identical Go code to tag `v1.1.1`)** vs **v1.1.2 (`a8a25a3`)** on the same Intel Core Ultra 9 285H (16 logical CPUs, 31.4 GiB RAM, Intel Arc 140T / RTX 5060 Laptop GPU, Windows 11 `10.0.26300`, Go `1.27.4`, `CGO_ENABLED=0`). Each memory scenario ran in a fresh OS process using each release's production GC and cache defaults (`v1.1.1`: `GOGC=200`, `GOMEMLIMIT=1536 MiB`, `RingCache=960 MiB`, 7-slot prefetch; `v1.1.2`: `GOGC=100`, `GOMEMLIMIT=768 MiB`, `RingCache=384 MiB`, 4-slot prefetch). D3D11 tests ran against a real hidden Win32 Direct3D 11 composed renderer (`-modfile build/go.hdr.mod`). Micro-benchmarks report medians across 3–5 serial runs.

### Memory & GPU VRAM Efficiency

| Scenario & Metric | v1.1.1 (`be13b24`) | v1.1.2 (`a8a25a3`) | Δ |
|---|---:|---:|---:|
| **8× 24MP SDR JPEGs (CPU `RingCache`)** Live Cache (Slots) | 846.09 MiB (7) | 368.24 MiB (3) | **-56.5%** |
| **8× 24MP SDR JPEGs (CPU `RingCache`)** Peak `HeapAlloc` / `HeapSys` | 1,447.26 / 1,576.12 MiB | 697.66 / 837.12 MiB | **-51.8% / -46.9%** |
| **8× 24MP SDR JPEGs (CPU `RingCache`)** Peak `WorkingSet64` / `Private` | 1,583.38 / 1,582.91 MiB | 814.86 / 813.27 MiB | **-48.5% / -48.6%** |
| **8× 24MP SDR JPEGs (CPU `RingCache`)** Steady Post-GC `WorkingSet64` | 910.90 MiB | 431.24 MiB | **-52.7%** |
| **8× 24MP SDR JPEGs (Real D3D11)** Peak / Idle Go `HeapAlloc` | 1,448.15 / 850.18 MiB | 458.25 / 189.13 MiB | **-68.4% / -77.8%** |
| **8× 24MP SDR JPEGs (Real D3D11)** Peak / Idle `WorkingSet64` | 3,038.37 / 2,463.36 MiB | 2,190.74 / 1,799.50 MiB | **-27.9% / -26.9%** |
| **8× 24MP SDR JPEGs (Real D3D11)** Idle Live `r.images` (VRAM) | 8 tex (732.42 MiB) | 2 tex (183.11 MiB) | **-75.0%** |
| **8× 24MP SDR JPEGs (Real D3D11)** Close+Idle `r.images` / Go Heap | 8 tex (732.42 MiB) / 95.38 MiB | **0 tex (0.00 MiB)** / 3.79 MiB | **-100% / -96.0%** |
| **24MP 16-bit SDR PNG (`wideSource` drop)** Single Asset Retained Heap | 304.08 MiB | 122.87 MiB | **-59.6%** (-181.2 MiB/img) |
| **5× 24MP 16-bit SDR PNGs** Peak `HeapAlloc` / `HeapSys` / `WorkingSet64` | 1,231.60 / 2,113.47 / 1,606.66 MiB | 704.15 / 946.06 / 813.43 MiB | **-42.8% / -55.2% / -49.4%** |
| **12MP OpenEXR (`RGBA16F`)** Frame-1 Upload Go Heap (Pre → Post) | 327.39 → 327.46 MiB (0 freed) | 322.03 → 184.76 MiB (**137.3 MiB freed**) | **-43.6%** post-upload |
| **12MP 16-bit HDR PQ PNG (`RGBA16U`)** Frame-1 Upload Go Heap (Pre → Post) | 272.96 → 273.03 MiB (0 freed) | 260.45 → 168.96 MiB (**91.5 MiB freed**) | **-38.1%** post-upload |
| **3× 12MP OpenEXR Browse (Real D3D11)** Peak / Steady Go `HeapAlloc` | 1,172.65 / 658.16 MiB | 667.07 / 234.21 MiB | **-43.1% / -64.4%** |
| **3× 12MP OpenEXR Browse (Real D3D11)** Live `r.images` / Close+Idle | 3 tex (274.66 MiB) / 3 tex leaked | 1 tex (91.55 MiB) / **0 tex (0.00 MiB)** | **-66.7% / -100%** |
| **60-Frame 720p Animated GIF** `EstimatedBytes()` vs Actual Heap | 11.31 vs 60.62 MiB (18.7% acc.) | 64.05 vs 60.63 MiB (**105.6% acc.**) | Accurate budget tracking |
| **30-Frame 720p Animated WebP** `AnimDecoder.Next()` Allocs/Frame | 7.04 MiB/op (22 allocs) | 3.52 MiB/op (18 allocs) | **-50.0% B/op / -18.2% allocs** |

*Process `WorkingSet64` under D3D11 includes WDDM/GPU user-mode driver pools retained by Windows until memory pressure or device release; live D3D11 texture objects in `r.images` drop immediately to **0** via `Dispose()` + `Idle()` drain.*

### Decode Speed & UI Smoothness

| Operation | v1.1.1 (`be13b24`) | v1.1.2 (`a8a25a3`) | Δ |
|---|---:|---:|---:|
| **24MP Portrait JPEG (EXIF orient 6, WIC)** | 112.55 ms / 228.17 MiB | **97.75 ms / 139.58 MiB** | **-13.1% time / -38.8% B/op** |
| **24MP Portrait JPEG (EXIF orient 8, WIC)** | 116.73 ms / 228.17 MiB | **95.81 ms / 138.48 MiB** | **-17.9% time / -39.3% B/op** |
| **24MP Flipped JPEG (EXIF orient 3, WIC)** | 106.97 ms / 229.99 MiB | **97.16 ms / 141.77 MiB** | **-9.2% time / -38.4% B/op** |
| **12MP Grayscale JPEG (EXIF orient 6, WIC)** | 93.40 ms / 111.48 MiB | **84.93 ms / 70.62 MiB** | **-9.1% time / -36.6% B/op** |
| **12MP TIFF (EXIF orient 6, WIC)** | 97.71 ms / 155.87 MiB | **87.83 ms / 115.31 MiB** | **-10.1% time / -26.0% B/op** |
| **`radiance.ConvertChromaticities` (12MP)** | 134.50 ms | **5.01 ms** | **-96.3% (26.8× faster)** |
| **`BenchmarkFirstDrawable/.exr`** | 6.37 ms | **3.97 ms** | **-37.6%** |
| **`DisplayBitmap(8)+(16)` zoom-out `<800px` (24MP, UI thread)** | 1,632.5 µs (1.63 ms) / 3,202 KiB | **<0.5 µs (0.00 ms) / 0 KiB** | **-100% UI stall** |
| **200 Mouse-Moves Over Visible UI** (`windowHost` semantics) | 200 rebuilds / 10.57 ms / 1.51 MiB (57.2k allocs) | **0 rebuilds** *(1 idle check/2.2s)* / **0.084 ms** / **1 B (0 allocs)** | **-99.2% CPU (125× faster)** |
| **Gallery Open (120 items, `1200×780`)** Frame-1 Loads / Build | 120 thumbs / 4.146 ms | **36 thumbs / 2.648 ms** | **-70.0% loads / -36.1% build** |
| **Gallery Steady Frame (120 items)** | 291.5 µs / 61.1 KB / 1,089 allocs | **151.0 µs / 19.5 KB / 363 allocs** | **-48.2% time / -68.0% B/op** |
| **Histogram ALL-Mode (128-bin real photo)** Plot Ops / D3D11 GPU | 635 ops (629 fills) / 205.52 µs | **14 ops (3 fills + paths) / 134.11 µs** | **-97.8% ops / -34.7% GPU** |
| **Archive ZIP EXIF (`cache.ReadEXIF`, 10× 9.2 MiB JPEGs)** | 6.705 ms / 20.50 MiB / 91 allocs | **0.194 ms / 258.5 KiB / 46 allocs** | **-97.1% (34.5× faster) / -98.8% B/op** |
| **`imgmeta.Read` (`*os.File`) — JPEG 24MP / CR3 RAW / HEIC** | 7 / 44 / 22 syscalls (7.08 / 32.48 / 15.16 µs) | **2 / 4 / 2 syscalls** (**3.08 / 7.01 / 2.60 µs**) | **-71% ~ -91% I/O / 2.3× ~ 5.8× faster** |

## Historical Baseline (`91c0a04` → `v1.1.0`)

The sections below preserve the original `91c0a04` baseline verification on the same Intel Core Ultra 9 285H with Go 1.27.4, `CGO_ENABLED=0`, 16 Go logical processors, and identical test inputs and shaders. Packages ran serially (`-p 1`), alternating build order across 5 runs. The tables below report medians; allocation counts come from Go's `-benchmem`. Close timings should be interpreted alongside normal host variance.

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
| Windows (`v1.1.2`, `a8a25a3`) | 17,946,112 *(17.11 MiB)* | — |
| Windows (`v1.1.1`, `be13b24`) | 17,785,856 *(16.96 MiB)* | — |
| Windows (`v1.1.0` cross-platform reference) | 17,199,616 | 15,087,616 |
| macOS (`v1.1.0` cross-platform reference) | 22,436,928 | 20,167,826 |
| Linux (`v1.1.0` cross-platform reference) | 21,627,107 | 19,267,811 |

Windows x64 grew by only **+160,256 bytes (+0.90%)** from `v1.1.1` (`16.96 MiB`) to `v1.1.2` (`17.11 MiB`). Build scripts enforce a **31,457,280-byte (30 MiB)** cap per executable, and packaging checks archives and installers as well.

All six build targets were verified on Windows, and macOS arm64 / Linux amd64 test binaries cross-compile cleanly. Repository CI runs native macOS and Linux test suites plus a real Linux window-open smoke test; pixel diffs run on Windows. macOS and Linux support core viewing, editing, and export; D3D11 FP16 HDR output, WIC full-sensor RAW development, and Windows Shell integrations (print, wallpaper, file associations) are Windows-specific.

## Reproducing

Run in PowerShell from the repository root (`-p 1` avoids cross-package CPU contention). For rotation alone use `-bench 'BenchmarkRenderEdited5K/ungraded' -benchtime 750ms`; use `350ms` for the remaining entries.

```powershell
$env:CGO_ENABLED = '0'
go run ./scripts/patch_mygo.go
$tags = 'mygo_nowebview,mygo_noinspector,mygo_nodownload,aicsiy_precompiled_shaders'
go test -p 1 -modfile build/go.hdr.mod -tags $tags -run '^$' -bench . -benchmem -benchtime 350ms -count 5 ./internal/app ./internal/cache ./internal/decoder ./internal/editor ./internal/ui
go test -run '^$' -bench 'BenchmarkWICOrientDecode' -benchmem -benchtime 3x ./internal/decoder
go test -modfile build/go.hdr.mod -count=1 ./...
go test -modfile build/go.hdr.mod -tags "$tags,aicsiy_hdrtest" -count=1 ./...
go run -modfile build/go.hdr.mod -tags $tags ./scripts/gen_screenshots.go -out build/visual-check
```

See [Development Guide](DEVELOPMENT.md) for reproducible builds and binary size checks.

---

[← Architecture & Development](DEVELOPMENT.md) · [Back to README](../README.md) · [Changelog →](../CHANGELOG.md)
