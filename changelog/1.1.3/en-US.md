**English** | [简体中文](zh-CN.md)

# 1.1.3 - 2026-12-17

This release delivers a major **zero-speed-loss, zero-quality-loss memory & GPU footprint reduction** (`0/255` pixel parity on all rendered photo canvases) alongside fixes for **automatic update installer cleanup** and **graceful app shutdown during Windows updates** ([Performance & Visual Verification](../../docs/PERFORMANCE.md#v113-vs-v112-zero-loss-memory-optimization-benchmarks)).

## Zero-Loss Memory & GPU Efficiency

- **Embedded Precompiled DXBC Shaders — Zero Runtime `d3dcompiler_47.dll`**: `scripts/gen_shaders.go` now compiles and DEFLATE-compresses D3D11 DXBC bytecode for all 5 app shaders (`42.9 KiB` total) plus the HDR scRGB resolve shader. `aicsiy.exe` never loads `d3dcompiler_47.dll` at runtime (`0` loads), cold first-run shader readiness drops from `1,664.5 ms` to **`1.0 ms`**, HDR/grading shaders initialize lazily on demand (`<0.1 ms`), and DXBC checksums are cached once at construction for zero-allocation per-frame checks.
- **Direct3D 11 Idle `IDXGIDevice3::Trim()` & Transient Target Reclamation**: After `2s` of UI stillness (or immediately on minimize/hide/image close), `d3d11.Renderer` releases transient offscreen targets (`grab`, `backdrop`, `blurTmp`, `blurred`), runs `ClearState` + `Flush`, and invokes `IDXGIDevice3::Trim()` to return GPU driver scratch heaps while keeping active browsing texture drains lightweight.
- **Two-Stage `FitProxy` Neighbor Prefetch & Single-Active Full-Res `L0`**:
  - Background large SDR neighbors (`>4.5MP`) decode directly to viewport-fit resolution via Windows WIC `IWICBitmapScaler` (Fant area antialiasing, preserving EXIF orientation, ICC color management, and true source dimensions) — **35.7% faster** (`47.3 → 30.4 ms`) with **-88.8% lower allocation** (`140.2 → 15.7 MiB`) and **-89.3% lower retained RAM** (`122.8 → 13.2 MiB`). Stepping onto a neighbor renders in **0 ms** and seamlessly promotes to full-resolution 6-tap Lanczos-3 `L0` after a `90ms` settle debounce (bypassed immediately with `0ms` delay on zoom `> Fit`, `1:1`, Quick Edit, Crop, or Annotate).
  - Stepping away from the active photo invokes `DemoteToFitProxy`, immediately disposing unused `L0` (~`90–115 MiB` freed per 24MP image) while retaining its already-computed VRAM-resident Lanczos-3 Fit mip for **0 ms** back-stepping. Background RAW neighbors remain on their instant embedded JPEG preview without burning 100+ MiB on premature full-sensor demosaicing.
  - Full-resolution neighbor prefetch automatically stays active when `DefaultActual` (`100%`) or `LockZoom > Fit` is enabled.
- **Dynamic `ThumbStore` Cap, Minimize Deep Trim & Idle OS Memory Return**: `ThumbStore` dynamically scales from `112` slots during viewing to `320` when Gallery opens and `48` when minimized/hidden; minimizing in Fit mode also demotes active `L0`, calls `TrimGPU()`, and returns idle Go spans off the UI thread; defaults tightened to `RingCache=192 MiB` (holding all 4 slots cleanly), `GOGC=75`, and `GOMEMLIMIT=384 MiB`.

## Updater & Installer Reliability Fixes

- **Graceful Shutdown for Windows Updater & Restart Manager**: Added `WM_QUERYENDSESSION` and `WM_ENDSESSION` handling in the `mygo` Windows backend (closing running `aicsiy.exe` gracefully in `~138 ms` with exit code `0` under Windows Restart Manager `RmShutdown`), enabled `CloseApplications=force` and `CloseApplicationsFilter=*.exe` in `packaging/aicsiy.iss`, and wired Settings → About installer launch to guard unsaved edits before invoking `QuitApp()`.
- **Automatic Update Package Cleanup**: Tracks downloaded/launched installers in `updates/.aicsiy-update-state.json`, cleans consumed packages after portable self-replacement, and removes `<= currentVersion` or stale update packages on startup and up-to-date checks (with retry backoff for delayed installer lock release and automatic removal of empty `updates/` directories).

## Verified Benchmarks (v1.1.3 vs v1.1.2)

Measured head-to-head on Windows 11 (`Core Ultra 9 285H`, `Intel Arc 140T`, `Go 1.27.4`, `CGO_ENABLED=0` — full tables in [Performance & Visual Verification](../../docs/PERFORMANCE.md#v113-vs-v112-zero-loss-memory-optimization-benchmarks)):

- **Live Process Footprint (`aicsiy.exe`)**: **`0` `d3dcompiler_47.dll` loads**; Single 5K JPEG WorkingSet **-17.9%** (`268.5 → 220.5 MiB`); 28-image sample folder **-34.2%** (`481.8 → 316.8 MiB`), minimized **-66.8%** (`463.6 → 153.8 MiB`); 8× 24MP folder open **-49.2%** (`583.7 → 296.8 MiB`), minimized **-72.8%** (`560.3 → 152.5 MiB`); live 8× 24MP keyboard stepping Peak / Idle / Minimized **-38.2% / -43.9% / -68.0%**.
- **8× 24MP Stepping Benchmarks**: CPU `RingCache` live cache dropped from `368.2 MiB (3 slots)` to **`183.7 MiB (4 slots, -50.1%)`** with Peak Go `HeapAlloc` **-66.4%** (`673.8 → 226.2 MiB`); real D3D11 Fit rendering Peak / Idle `WorkingSet64` dropped **-43.8% / -39.0%** (`937.3 / 551.1 → 526.5 / 336.3 MiB`).
- **Zero Speed & Zero Quality Loss**: 24MP neighbor prefetch is **35.7% faster** (`47.3 → 30.4 ms`, **-88.8% B/op**); cold first-run DXBC shader readiness is **1,664× faster** (`1,664.5 → 1.0 ms`); `BenchmarkFirstDrawable`, `BenchmarkRenderEdited5K`, and all 7 `BenchmarkWorkspaceFrame` workspaces match `v1.1.2` with **0/255** pixel parity on all rendered photo canvases. Windows x64 binary is `17.21 MiB` (`+102 KiB`, well under the `30 MiB` cap).
