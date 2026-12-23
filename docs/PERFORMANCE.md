[← aicsiy](../README.md) · [User Guide](GUIDE.md) · [Development](DEVELOPMENT.md) · **Performance** · [Changelog](../CHANGELOG.md) | [简体中文](PERFORMANCE.zh-CN.md)

# Desktop Performance & Visual Verification

[v1.2.0 vs v1.1.6 RAW, Thumbnails & Accuracy](#v120-vs-v116-raw-thumbnail-grading-color-accuracy--size-benchmarks) · [v1.1.3 vs v1.1.2 Memory Overhaul](#v113-vs-v112-zero-loss-memory-optimization-benchmarks) · [v1.1.2 vs v1.1.1 Overhaul](#v112-vs-v111-memory--smoothness-benchmarks) · [Opening, Browsing & Export](#opening-browsing--export) · [Seven Workspaces](#seven-workspaces) · [Visual Equivalence & Binary Size](#visual-equivalence-binary-size--platform-coverage) · [Reproducing](#reproducing)

## v1.2.0 vs v1.1.6 RAW, Thumbnail, Grading, Color Accuracy & Size Benchmarks

Head-to-head comparison measured on the same Intel Core Ultra 9 285H (16 logical CPUs, 31.4 GiB RAM, Intel Arc 140T Laptop GPU, Windows 11 `10.0.26300`, Go `1.27.4`, `CGO_ENABLED=0`). `v1.2.0` adds the optional pure-Rust companion DLLs (`aicsiy-raw.dll` ABI v3 with OS mmap, runtime `AVX2+FMA`, parallel SuperCCD 45°, DNG dual-illuminant calibration, Display P3 direct output & 16-bit source decoding; `aicsiy-thumb.dll` out-of-process Explorer thumbnails), embedded/mip thumbnail fast paths, ICC ISO 18619 BPC + 33³ tetrahedral 3D LUTs, linear-light 14-bit Lanczos-3 mipmaps & GPU Lanczos-16 downsampling, and broad grading/PNG/UI hot-path optimizations.

### 1. 9-Camera Full-Sensor RAW Development (`v1.1.6` WIC → Rust v1 → `v1.2.0` ABI v3)

| Camera RAW Sample | `v1.1.6` WIC *(ms)* | Rust v1 `05570a8` *(ms / B/op)* | `v1.2.0` ABI v3 `BenchmarkRAWDevelop` *(ms / B/op)* | Half-Size First Paint *(ms)* | Speedup vs WIC |
|---|---:|---:|---:|---:|---:|
| `20_canon_eos_1000d.cr2` | ~460 | 121.4 *(70.7 MB)* | **95.9 *(55.5 MB)*** | 129.0 *(full 111.3)* | **4.8×** |
| `21_canon_eos_r6.cr3` | ~660 | 183.3 *(126.4 MB)* | **150.5 *(108.1 MB)*** | 105.9 | **4.4×** |
| `22_nikon_d3.nef` | ~490 | 106.6 *(81.7 MB)* | **96.3 *(66.2 MB)*** | 66.3 | **5.1×** |
| `23_sony_alpha_a200.arw` | ~410 | 141.6 *(70.9 MB)* | **132.9 *(55.6 MB)*** | 112.5 | **3.1×** |
| `24_apple_iphone_se.dng` | ~480 | 62.6 *(82.4 MB)* | **47.3 *(66.8 MB)*** | 24.2 | **10.1×** |
| `25_fujifilm_finepix_s5200.raf` | ~260 | 194.8 *(42.4 MB)* | **50.9 *(28.5 MB)*** | 39.4 | **5.1×** *(3.8× vs v1)* |
| `26_olympus_e510.orf` | ~520 | 181.8 *(69.9 MB)* | **171.8 *(55.4 MB)*** | 151.5 | **3.0×** |
| `27_panasonic_lumix_lx7.rw2` | ~340 | 48.7 *(71.3 MB)* | **37.7 *(54.8 MB)*** | 18.2 | **9.0×** |
| `28_pentax_k200d.pef` | ~370 | 95.4 *(70.3 MB)* | **82.6 *(55.1 MB)*** | 60.5 | **4.5×** |

*`v1.1.6` WIC timings come from `TestRepositoryHighResFormatSamplesCompatibility` on the same host. `v1.2.0` `BenchmarkRAWDevelop` includes Go `Asset` construction, full 14-bit linear-light `PrepareDisplayLevels()` mipmaps, and DNG dual-illuminant calibration; pure Rust half-size timings come from `test_all_9_raw_samples_parity_and_speed`.*

### 2. In-App Thumbnail Decode (`BenchmarkDecodeThumbnail`: `05570a8` → `v1.2.0`)

| Sample | Baseline `05570a8` | `v1.2.0` Optimized | Δ |
|---|---:|---:|---:|
| `01_polar_lights_5k.jpg` | 2.50 ms | **0.83 ms** | **3.0× faster** |
| `02_mountain_wilderness.png` | 30.39 ms | **19.2–19.6 ms** | **1.55× faster** |
| `03_clouds_ocean_drone.webp` | 86.07 ms | **55.2–58.9 ms** | **1.5× faster** *(-66% ~ -91% B/op)* |
| `09_sea_of_clouds_peaks.avif` | 61.69 ms | **25.4–27.3 ms** | **2.3× faster** *(-93% B/op)* |
| `10_ocean_shore_waves.heic` | 107.53 ms | **94.6–95.4 ms** | **1.13× faster** *(-58% ~ -65% B/op)* |
| `12_forest_clearing_aerial.jxl` | 24.52 ms *(102.6 MB)* | **24.3 ms *(74.5 MB)*** | **-27% B/op** |
| `13_hdr_carrots_aswf.exr` | 27.09 ms *(175k allocs)* | **2.76 ms *(1.1k allocs)*** | **9.8× faster / -99% allocs** |
| `14_beach_mountain.dds` | 18.63 ms *(147k allocs)* | **2.82 ms *(16 allocs)*** | **6.6× faster / -99.99% allocs** |
| `18_mailboxes_krita_doc.kra` | 1.82 ms | **0.86 ms** | **2.1× faster** |
| `01_layered_rgba.psd` | 0.37 ms | **0.26 ms** | **1.4× faster** |
| `24_apple_iphone_se.dng` / `21_canon_eos_r6.cr3` | 1.59 / 3.35 ms | **1.26 / 3.29 ms** | Faster embedded extraction |

### 3. Grading, Export, Palette & 120Hz Workspace Frames (Pre-Opt Baseline → `v1.2.0`)

| Benchmark | Pre-Opt Baseline | `v1.2.0` | Δ |
|---|---:|---:|---:|
| `BenchmarkRenderEdited5K/graded` | 59.2 ms | **14.48–14.85 ms** | **4.0× faster (-75%)** |
| `BenchmarkEncodeClipboardPNG` | 55.4 ms *(1.18 MB)* | **7.47–8.08 ms *(0.28–0.38 MB / 52–54 allocs)*** | **7.1× faster / -70% B/op** |
| `BenchmarkOpaqueExportMatte` | 1.89 ms | **0.22–0.23 ms** | **8.4× faster** |
| `BenchmarkLosslessWebPExport` | 2.43 ms | **1.89–2.04 ms** | **-19% time** |
| `BenchmarkInspectorPalette` | 571 µs *(295.8 KB)* | **364–371 µs *(368–408 B / 9 allocs)*** | **-35% / -99.9% B/op** |
| `BenchmarkHalveSharpRGBA` *(14-bit linear Lanczos-3)* | — | **8.93 ms *(opaque)* / 39.51 ms *(alpha)*** *(18.7 MB/op)* | Energy-conserving linear light |
| `BenchmarkWorkspaceFrame/settings` | 2,070 µs *(58.6 KB / 1,740 allocs)* | **102.5–105 µs *(2.6 KB / 78 allocs)*** | **20× faster / -95.5% allocs** |
| `BenchmarkWorkspaceFrame/viewer` | 43.0 µs *(252 allocs)* | **35.4–35.9 µs *(51 allocs)*** | **-80% allocs** |
| `BenchmarkWorkspaceFrame/inspector` | 142.7 µs *(379 allocs)* | **129.3–130.5 µs *(85 allocs)*** | **-78% allocs** |
| `BenchmarkWorkspaceFrame/adjust` | 161.1 µs *(586 allocs)* | **142.4–142.8 µs *(216 allocs)*** | **-63% allocs** |
| `BenchmarkWorkspaceFrame/crop` | 159.5 µs *(466 allocs)* | **145.9–148.4 µs *(196 allocs)*** | **-58% allocs** |
| `BenchmarkWorkspaceFrame/annotate` | 94.4 µs *(321 allocs)* | **84.2–84.8 µs *(116 allocs)*** | **-64% allocs** |
| `BenchmarkWorkspaceFrame/gallery` | 35.9 µs *(59 allocs)* | **34.0–35.3 µs *(40 allocs)*** | **-32% allocs** |

### 4. RAW Colorimetric Accuracy Audit (`v1.2.0`, 16×16 CIE Lab / CIEDE2000, 9 RAWs)

| Comparison | Pre-Upgrade Baseline | `v1.2.0` ABI v3 | Highlights |
|---|---:|---:|---|
| **vs Windows WIC (avg `ΔE00` / `ΔE00(ab)`)** | 2.79 / 1.27 | **2.75 / 1.24** | Chromaticity well below JND ≈ 2.0; `\|ΔH\| = 2.2°`; highlight clipping **`0.0%`** vs WIC `1.3%` |
| **Per-camera chromaticity improvements** | 1000D `1.97 / 1.74` · R6 `2.50 / 1.08` · E-510 `2.63 / 0.93` · LX7 `2.87 / 0.75` | **1000D `1.80 / 1.42` · R6 `2.40 / 0.98` · E-510 `2.59 / 0.85` · LX7 `2.68 / 0.74`** | Exact McCamy CCT dual-illuminant solver + Bradford `D50→D65` + pre-demosaic WB |
| **vs Embedded Camera JPEG (`ΔE00` / `ΔE00(ab)`)** | 5.25 / 2.08 *(8 RAWs)* | **5.34 / 2.17** *(9 RAWs)* | Difference dominated by camera vendor Picture Styles (`R6` improved `6.10 → 5.86`) |
| **Half-Size vs Full-Size (`ΔE00`)** | 0.28 | **0.324** *(0.122–0.944)* | Seamless first-paint to full-res transition (1000D `0.370 → 0.212`) |

## v1.1.3 vs v1.1.2 Zero-Loss Memory Optimization Benchmarks

Head-to-head comparison of **v1.1.2 (`310955a`)** vs **v1.1.3** on the same Intel Core Ultra 9 285H (16 logical CPUs, 31.4 GiB RAM, Intel Arc 140T Laptop GPU, Windows 11 `10.0.26300`, Go `1.27.4`, `CGO_ENABLED=0`). `v1.1.3` embeds precompiled DEFLATE-compressed DXBC for all 5 app shaders + HDR resolve (`0` `d3dcompiler_47.dll` loads), adds Direct3D 11 `IDXGIDevice3::Trim()` + transient target release on idle/minimize, introduces two-stage `FitProxy` neighbor prefetch + single-active full-res `L0` (`DemoteToFitProxy`), keeps background RAW neighbors on their embedded JPEG preview, dynamically scales `ThumbStore` (`112 / 320 / 48`), and tightens defaults to `GOGC=75` / `GOMEMLIMIT=384 MiB` / `RingCache=192 MiB`.

### Live Windows Process Memory (`aicsiy.exe`, Isolated Portable Runs)

| Scenario (Fresh OS Process) | v1.1.2 (`310955a`) | v1.1.3 | Δ |
|---|---:|---:|---:|
| **Empty Window (5s idle)** `WorkingSet64` / `Private` | 148.0 / 128.9 MiB (`d3dcompiler=1`) | **144.9 / 127.0 MiB (`d3dcompiler=0`)** | **-2.1% / -1.5% · 0 `d3dcompiler_47.dll`** |
| **Single 5K JPEG (6s idle)** `WorkingSet64` / `Private` | 268.5 / 294.3 MiB | **220.5 / 246.2 MiB** | **-17.9% / -16.3%** (-48 MiB) |
| **28-Image Sample Folder (6s idle)** `WorkingSet64` / `Private` | 481.8 / 512.2 MiB | **316.8 / 348.7 MiB** | **-34.2% / -31.9%** (-165 MiB) |
| **28-Image Folder Minimized (3s)** `WorkingSet64` / `Private` | 463.6 / 493.9 MiB | **153.8 / 185.3 MiB** | **-66.8% / -62.5%** (-310 MiB) |
| **8× 24MP JPEG Folder Open (6s)** `WorkingSet64` / `Private` | 583.7 / 614.6 MiB | **296.8 / 329.6 MiB** | **-49.2% / -46.4%** (-287 MiB) |
| **8× 24MP JPEG Folder Minimized (3s)** `WorkingSet64` / `Private` | 560.3 / 591.1 MiB | **152.5 / 184.6 MiB** | **-72.8% / -68.8%** (-408 MiB) |
| **8× 24MP Live Keyboard Stepping (`0→7`)** Peak `WorkingSet64` / `Private` | 625.2 / 616.3 MiB | **386.3 / 378.6 MiB** | **-38.2% / -38.6%** |
| **8× 24MP Live Keyboard Stepping (`0→7`)** Idle `WorkingSet64` / `Private` | 601.9 / 592.9 MiB | **337.5 / 328.9 MiB** | **-43.9% / -44.5%** |
| **8× 24MP Live Keyboard Stepping (`0→7`)** Minimized `WorkingSet64` / `Private` | 602.1 / 593.1 MiB | **192.9 / 183.9 MiB** | **-68.0% / -69.0%** |

### 8× 24MP SDR JPEG Stepping (CPU `RingCache` & Real D3D11 Fit Rendering)

| Scenario & Metric | v1.1.2 (`310955a`) | v1.1.3 | Δ |
|---|---:|---:|---:|
| **CPU `RingCache`** Live Cache (Slots) | 368.24 MiB (3 slots) | **183.70 MiB (4 slots)** | **-50.1% (+1 cached slot)** |
| **CPU `RingCache`** Peak `HeapAlloc` / `HeapSys` | 673.77 / 785.50 MiB | **226.23 / 393.81 MiB** | **-66.4% / -49.9%** |
| **CPU `RingCache`** Peak `WorkingSet64` / `Private` | 821.29 / 813.20 MiB | **436.80 / 428.46 MiB** | **-46.8% / -47.3%** |
| **CPU `RingCache`** Steady Post-GC `WorkingSet64` / `HeapAlloc` | 437.89 / 371.49 MiB | **251.96 / 186.99 MiB** | **-42.5% / -49.7%** |
| **Real D3D11 (`1920×1080` Fit)** Peak `HeapAlloc` / `WorkingSet64` / `Private` | 698.30 / 937.27 / 925.37 MiB | **265.18 / 526.46 / 525.38 MiB** | **-62.0% / -43.8% / -43.2%** |
| **Real D3D11 (`1920×1080` Fit)** Idle `HeapAlloc` / `WorkingSet64` / `Private` | 369.56 / 551.07 / 538.54 MiB | **181.54 / 336.25 / 335.04 MiB** | **-50.9% / -39.0% / -37.8%** |
| **Real D3D11 (`1920×1080` Fit)** Close+Trim `WorkingSet64` / `Private` | 193.84 / 180.48 MiB | **166.89 / 165.19 MiB** | **-13.9% / -8.5%** |

### Zero Speed Loss & Zero Quality Loss Verification

| Metric | v1.1.2 (`310955a`) | v1.1.3 | Δ |
|---|---:|---:|---:|
| **Cold First-Run DXBC Shader Readiness (Empty Cache Dir)** | 1,664.52 ms (4 disk files) | **1.00 ms (0 disk writes, embedded DXBC)** | **1,664× faster** |
| **24MP Neighbor Prefetch (`Decode` vs `DecodeFitProxy` Fant)** | 47.26 ms / 140.20 MiB alloc / 122.75 MiB live | **30.41 ms / 15.72 MiB alloc / 13.16 MiB live** | **-35.7% time / -88.8% B/op / -89.3% RAM** |
| **`BenchmarkFirstDrawable`** (`.dng` / `.cr3` / `.exr` / `.jpg`) | 3.38 / 8.06 / 5.19 / 54.88 ms | **3.42 / 8.11 / 5.28 / 55.91 ms** | Parity (0 regression) |
| **`BenchmarkRenderEdited5K`** (`ungraded` / `graded`) | 2.09 / 58.58 ms | **2.11 / 57.11 ms** | Parity (0 regression) |
| **`BenchmarkWorkspaceFrame`** (`viewer` / `inspector` / `crop` / `gallery`) | 39.5 / 140.9 / 158.8 / 35.6 µs (239 / 366 / 466 / 59 allocs) | **40.1 / 138.8 / 153.8 / 34.8 µs (239 / 366 / 466 / 59 allocs)** | Parity (0 extra allocs) |
| **D3D11 Photo Canvas & Workspace Visual Parity** (19 × `2560×1600`) | Baseline | **0/255 photo canvas RGB error** (0 diff pixels across all 14 main/edit/settings/gallery shots) | **Zero quality loss** |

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
| Windows (`v1.2.0`) | 18,944,512 *(18.07 MiB)* | — |
| Windows (`v1.1.6`) | 18,524,672 *(17.67 MiB)* | — |
| Windows (`v1.1.5`) | 18,514,432 *(17.66 MiB)* | — |
| Windows (`v1.1.4`) | 18,333,184 *(17.48 MiB)* | — |
| Windows (`v1.1.3`) | 18,048,512 *(17.21 MiB)* | — |
| Windows (`v1.1.2`, `a8a25a3`) | 17,946,112 *(17.11 MiB)* | — |
| Windows (`v1.1.1`, `be13b24`) | 17,785,856 *(16.96 MiB)* | — |
| Windows (`v1.1.0` cross-platform reference) | 17,199,616 | 15,087,616 |
| macOS (`v1.1.0` cross-platform reference) | 22,436,928 | 20,167,826 |
| Linux (`v1.1.0` cross-platform reference) | 21,627,107 | 19,267,811 |

Windows x64 grew by **+419,840 bytes (+2.27%)** from `v1.1.6` (`17.67 MiB`) to `v1.2.0` (`18.07 MiB`, adding ABI v3 wide-gamut/16-bit RAW wiring, cloud-placeholder thumbnails, Explorer thumbnail management, ISO 18619 BPC / 33³ tetrahedral ICC, and linear-light mipmaps/GPU downscaling). Optional pure-Rust companion DLLs remain well under the 8 MiB DLL budget: **`aicsiy-raw.dll` = 6,004,736 bytes (5.73 MiB, ABI v3, down from peak 6.24 MiB)** and **`aicsiy-thumb.dll` = 3,869,184 bytes (3.69 MiB, down -17.4% from 4.47 MiB)**, both verified with OS/UCRT-only PE imports. Build scripts enforce a **31,457,280-byte (30 MiB)** cap per executable, and packaging checks archives and installers as well.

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
