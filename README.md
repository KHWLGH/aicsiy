# aicsiy — All I Can See Is You

> Recommended pronunciation: `/ˈaɪ.siː/` · Pure Go (`CGO_ENABLED=0`) Native GPU Image Viewer & 120Hz Quick Editor

Inspired by r-906's *"あなたしか見えないの" (All I Can See Is You)*, **aicsiy** is a zero-occlusion darkroom image viewer with Apple Liquid Glass floating controls, Safe Stage Inset framing, pure-Go SIMD next-gen format decoding, and 120Hz GPU shader quick editing.

## Highlights

- **Zero-Occlusion Safe Stage Inset**: Default `Fit` mode frames images cleanly inside `#161618` darkroom margins with 0% UI overlap; zooming past `Fit` expands full-bleed beneath refractive Liquid Glass pills; `Tab` enters 100% pure canvas mode.
- **Pure Go, Zero CGo**: Built with `egoist/mygo` (`Metal` / `Direct3D 11` / `OpenGL`), official `plugins/glass`, and pure-Go SIMD codecs (`gav1d`, `h265`, `jxl`, `picsetgo`, `imagemeta`).
- **120Hz Quick Edit Dock (`E`)**: In-place morph to semicircular magnetic straighten dial (`-15° ~ +15°`, `±0.3°` snap-to-zero, auto-zoom anti-black-corner), GPU Kage color grading (`Exposure`, `Contrast`, `Warmth`), vector annotations, hold-`\` instant original compare, and WYSIWYG non-destructive copy/save.

## Build & Test

```bash
# Run tests
go test ./...

# Build pure native Windows executable (no WebView2)
go build -tags mygo_nowebview -ldflags="-s -w" -o build/aicsiy.exe ./cmd/aicsiy
```
