**English** | [简体中文](zh-CN.md)

# 1.2.1 - 2026-12-23

This patch release fixes Windows Explorer and third-party file manager thumbnail registration edge cases (orphaned third-party CLSIDs, Windows 11 24H2/25H2 empty `.jxl` WIC stubs, `PerceivedType`, `IInitializeWithFile`, and AppContainer ACLs), unlocks horizontal dragging on Tone Curve endpoints, fixes the bottom Crop edge hit zone and cursor on full-height images, and includes the `-race` test fix (see the [User Guide](../../docs/GUIDE.md)).

## Added

- **`IInitializeWithFile` & AppContainer ACL in `aicsiy-thumb.dll`**: Added read-only `IInitializeWithFile` support alongside `IInitializeWithStream` (sharing the 64 MiB limit) for older or direct third-party `IThumbnailProvider` hosts, and granted `ALL APPLICATION PACKAGES` (`S-1-15-2-1`) `(RX)` read/execute permission during registration so MSIX/AppContainer file managers (such as Files App) can load the DLL.
- **CLI shell-thumbnail hooks for installer & uninstaller**: Added silent `--register-shell-thumb` and `--unregister-shell-thumb` flags in `aicsiy.exe`, wired into `packaging/aicsiy.iss` `[Run]` / `[UninstallRun]` so installs run the live COM/WIC probe and ACL grant automatically.

## Fixed

- **Orphaned third-party CLSID blocking `.dds` / `.tga` / `.psd` / `.dib` thumbnails**: Registration now verifies that existing `ShellEx\{E357FCCD-A995-4576-B01F-234630154E96}` handlers actually resolve to an existing `InprocServer32` DLL or `PackagedCom\ClassIndex` entry in Go and Inno Setup, overriding stale leftovers from uninstalled tools (such as MysticThumbs `{68C300AC-...}`) via `HKCU` without clobbering live third-party handlers.
- **Windows 11 24H2/25H2 empty `.jxl` WIC stub**: Probed matching WIC decoders via `CoCreateInstance` on a dedicated COM apartment thread and stopped `HKLM\.jxl`'s `PhotoThumbnailProvider` from short-circuiting the check, so `aicsiy-thumb.dll` automatically provides `.jxl` thumbnails when the Microsoft Store JXL extension is absent while still deferring when installed.
- **Missing `PerceivedType="image"` fallback**: Ensured `PerceivedType="image"` is written on registered thumbnail extensions (including `.apng` and `.dib`) whenever neither `HKCU` nor `HKLM` already defines a value, preserving existing values such as `.psd`'s `document`.
- **Tone Curve endpoints now drag horizontally and vertically**: Removed the hardcoded `X=0` / `X=1` lock on black-point and white-point knots so shadows/highlights can be clipped horizontally with `>= 0.02` neighbor clamping (`RemoveKnot` still resets endpoints to `(0,0)` / `(1,1)`), widened the endpoint hit radius (`0.065 → 0.075`), and merged exact knot `X` coordinates into spline rendering for crisp clipped corners.
- **Bottom Crop edge hit zone & `CursorResizeNS` clipped**: Replaced the hardcoded `StageH - 90` overlay bound with `cropOverlayStageYBounds()` matching the actual `52px` wide and `84px` narrow crop docks, restoring bottom-edge dragging and cursor feedback on full-height/portrait images.
- **Race detector CI fix**: Used the race-free `Asset.IsClosed()` helper in `TestRingCacheNoOversizedNeighborThrashAndImmediateCancelClose` (already pushed to `main` after `v1.2.0`).
