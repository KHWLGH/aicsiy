**English** | [简体中文](zh-CN.md)

# 1.1.5 - 2026-12-21

This release adds **in-app custom UI scaling (`75%–200%`)** ([#3](https://github.com/KHWLGH/aicsiy/issues/3)), a **read-only Dual-Image Compare workspace** with Hold-`\` Flicker peek and Inspector A/B diff, **rebalanced right-click context menus**, and **silent background auto-update failure handling** (see the [User Guide](../../docs/GUIDE.md)).

## Added

- **In-App Custom UI Scale (`75%–200%`) ([#3](https://github.com/KHWLGH/aicsiy/issues/3))**:
  - Added **Interface Scale** under **Settings → Appearance** with quick presets (`90%`, `100%`, `110%`, `125%`, `150%`), stepper buttons, and custom numeric input (`75%–200%`), plus Command Palette actions to zoom UI up, down, or reset to `100%`.
  - Scales chrome and dialogs independently of OS DPI while keeping the main image canvas physical pixel zoom invariant (including sub-`1.0` effective scales and fractional Windows DPI such as `110%`).
- **Read-Only Dual-Image Compare (`C`)**:
  - Accessible from the Level-1 Inspect context menu, `C` shortcut, top-bar Compare button, Command Palette, Filmstrip/Gallery right-click (**Compare with Current**), or **`Ctrl+Click`** on another filmstrip thumbnail.
  - Supports **Side-by-Side** (with a clean divider stopping above the filmstrip and a calm empty Slot B prompt for single-image folders) and **Split Curtain** layouts, normalized Fit-relative **Sync Zoom & Pan** (default ON, toggleable) with layout transfer, per-pane drag-and-drop, independent arrow-key stepping on the focused slot, `RingCache` pinned-slot eviction protection, and theme-aware high-contrast filmstrip **A / B** badges.
  - **Hold-`\` Flicker Peek**: In Side-by-Side mode, swaps the opposite image in-place inside the focused pane; in Split Curtain mode, temporarily hides the curtain to reveal the opposite image full-frame.
  - **Inspector A/B Linkage & Specs Diff**: Adds an A/B focus switcher capsule and compact comparison card highlighting differences in resolution, file size (with signed `%` delta), and format / color profile.
  - **Strict Read-Only Safety**: Disables `Delete`, `Shift+Delete`, `F2` rename, and slideshow inside Compare mode, with zero destructive menu or palette actions.

## Changed

- **Rebalanced Right-Click Context Menus**:
  - Promoted **Dual-Image Compare** to Level 1 of the Inspect context menu; moved lower-frequency items (**Open Image**, **Close Image**, **Permanently Delete**) into **More ▸** (retaining a single **Move to Trash** entry at Level 1 and the `Shift+Delete` shortcut); removed toolbar/top-bar duplicates from **View & Theme ▸**.
  - Streamlined the Dual-Image Compare context menu into 3 focused groups aware of the right-clicked/focused slot (**Replace / Copy / Show in Folder** for image A or B, single-row Side-by-Side/Split toggle, Swap, Sync, compact View submenu, and Exit).

## Fixed

- **Silent Background Auto-Update Failures**: Transient offline or timeout errors from opt-in background auto-update checks (`AutoCheckUpdates`) now fail silently without leaving red error messages in **Settings → About** or overwriting a prior successful check state, while manual **Check for Updates** continues to report concrete errors.
