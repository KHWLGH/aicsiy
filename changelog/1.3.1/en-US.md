**English** | [简体中文](zh-CN.md)

# 1.3.1 - 2026-12-26

This patch release adds safe Save As workflows for EXIF editing and privacy metadata stripping, strengthens recognition of non-savable, read-only, misnamed, and non-ready files, repositions the Eyedropper & Pixel Ruler toolbar to keep the top bar operable, and smooths middle-click / Space-drag panning while inspecting pixels (see the [User Guide](../../docs/GUIDE.md) and [Development Guide](../../docs/DEVELOPMENT.md)).

## Changed

- **Safe Saving for Basic EXIF Editing & Privacy Metadata Stripping**:
  - **Save As by Default**: Both **Basic EXIF Editor** (`*_exif.<ext>`) and **Strip Privacy Metadata…** (`*_clean.<ext>`) now offer **Save As…** (default `Enter`) alongside **Save to This Image** (overwrite) so originals are never overwritten unintentionally.
  - **Draft & Dialog Safety**: Cancelling or failing the Save dialog keeps the EXIF editor draft and Strip Privacy Metadata confirmation dialog open without losing changes.
  - **Clearer Copy**: Updated menu/command/toast wording (`Strip Privacy Metadata…`, copy-saved confirmation toasts) and removed hardcoded strings in the strip confirmation modal.
- **Eyedropper & Pixel Ruler Repositioned**: Moved the floating toolbar from top-center to **bottom-center** above the bottom dock and filmstrip (lifting bottom toasts by `40px` while active), kept the top bar visible during pixel inspection, clamped overlays below the top bar, and widened the compact workspace-tab threshold from `760px` to `820px` so top-bar controls stay operable.

## Fixed

- **Non-Savable, Read-Only, Misnamed & Non-Ready File Recognition**:
  - **Format & Header Validation**: Added extension and leading magic-byte checks (`SupportsEditableEXIFExt`, `SupportsEditableEXIFFile`, `assetFormatMatchesExt`) plus disk read-only checks (`isFileReadOnlyOnDisk`) to exclude TIFF-derived RAWs (`.cr2`, `.nef`, `.arw`, `.dng`, `.pef`), BigTIFF, misnamed files, archives, temporary items, read-only files, and non-ready/errored assets before attempting writes.
  - **Format Aliases & APNG Safety**: Added lossless `.jpe`, `.jfif`, and `.apng` container support for metadata stripping and EXIF editing (keeping `.apng` excluded from static re-encoding so animation frames are not silently flattened).
  - **Copy-Only Fallback & Localized Errors**: Non-overwritable or non-encodable formats automatically switch **Strip Privacy Metadata…** to copy-only mode (defaulting copy extension to `.png` when needed), and unsupported target extensions report a localized error notice instead of raw write errors.
- **Eyedropper Panning Flicker & Stutter**: Unified panning state (`isStagePanning()`) so middle-click and Space-drag panning in **Eyedropper** mode hides the loupe cleanly without unmounting the bottom toolbar, avoids stuttering/pixel-quantization jitter, consumes middle-click in unpannable Fit mode, resamples immediately on pan end/cancel, and invalidates stale samples on wheel/zoom.

## Maintenance

- **CI & Testing**: Raised the Windows CI timeout to `25m` and skipped the speedup threshold under `-race`; expanded unit and integration tests for safe metadata saving, non-savable file guards, bottom toolbar placement, and smooth Eyedropper panning.
- **Binary Sizes & Screenshots**: Windows x64 `aicsiy.exe` is **`20.81 MiB`** (`21,818,880` bytes, below the 30 MiB cap), `aicsiy-raw.dll` is **`6.17 MiB`**, and `aicsiy-thumb.dll` is **`4.65 MiB`**; refreshed all 21 headless GPU screenshots.
