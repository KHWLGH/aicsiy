**English** | [简体中文](zh-CN.md)

# 1.5.1 - 2026-12-30

## Fixed

- If the original image changed, a restored draft stays limited to **Save As** even after you rename the image.
- Quick Edit detects a replacement file even when its size and modification time match the image you opened. Saving stops before it can overwrite the replacement.
- Saved drafts follow images renamed in aicsiy, including batch renames. Reopen the renamed image and press `E` to restore the draft.
- Draft autosave retries temporary write failures even if you make no further edits.
- Reopening an archive loads the latest reading position. Turning pages preserves bookmarks added or removed in other windows.
- Refreshing a folder or removing a playlist item keeps comparison images chosen from other folders.
- If the source image changes while you edit EXIF, **Save As** stops and keeps your entries in the dialog.
- Batch conversion counts skipped animations and multipage images separately from failed conversions. You can retry them with first-frame or first-page export enabled.
