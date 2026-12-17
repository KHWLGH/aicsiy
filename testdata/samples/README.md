[← aicsiy](../../README.md) · [User Guide](../../docs/GUIDE.md#formats-raw-and-hdr) · [Development](../../docs/DEVELOPMENT.md) · [Performance](../../docs/PERFORMANCE.md) | **English** · [简体中文](README.zh-CN.md)

# `aicsiy` High-Resolution Format Compatibility Sample Corpus (`testdata/samples`)

[License Summary](#license-summary) · [All 28 Format Samples](#all-28-format-samples--attribution) · [Running Compatibility Tests](#running-compatibility-tests)

This directory contains real high-resolution test assets covering all **28 primary image format families** supported by `aicsiy` (`L1` everyday raster/vector/animated, `L2` next-gen high-efficiency codecs, `L3` professional graphics & desktop assets, and `L4` native Camera RAW captures across 9 camera brands). They are used directly by automated decode regression tests ([`internal/decoder/samples_compat_test.go`](../../internal/decoder/samples_compat_test.go)) as well as UI interaction and rendering benchmarks.

> **Format Counting Note**: This corpus is organized into **28 primary format families**. Across all supported sibling extensions (such as `.jpg/.jpeg/.jpe/.jfif`, `.bmp/.dib`, `.ico/.cur`, `.jxr/.wdp/.hdp`, etc.), `aicsiy` natively supports **37 viewing extensions** and **11 export formats** — see [Formats, RAW and HDR](../../docs/GUIDE.md#formats-raw-and-hdr) / [支持格式与 HDR](../../docs/GUIDE.zh-CN.md#支持格式与-hdr).

## License Summary

Every sample in this directory is curated from authoritative public-domain or permissive open-source collections and is **100% free for commercial use, modification, redistribution, and inclusion in open-source repositories**:

| License | Covered Files | Compliance Notes |
| :--- | :--- | :--- |
| **[CC0 1.0 Universal (Public Domain Dedication)](https://creativecommons.org/publicdomain/zero/1.0/)** | `01`–`07`, `09`–`12`, `14`–`28` (26 files) | Rights holders have waived all copyrights worldwide; unrestricted for open-source and commercial software distribution |
| **Public Domain (NASA / US Gov & SwRI)** | `08_pluto_rotation_nasa.apng` (1 file) | Multi-frame APNG assembled from NASA New Horizons public-domain Pluto imagery |
| **[BSD-3-Clause License](https://github.com/AcademySoftwareFoundation/openexr-images/blob/main/LICENSE.md)** | `13_hdr_carrots_aswf.exr` (1 file) | From the official Academy Software Foundation `openexr-images` HDR reference set (Copyright © Industrial Light & Magic / ASWF) |

---

## All 28 Format Samples & Attribution

### L1 — Core Raster, Vector & Animated Formats (8)

| Filename | Format / Container | Decoded Size | File Size | License | Upstream Source |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `01_polar_lights_5k.jpg` | JPEG (`.jpg`) | `5278 × 3519` (18.6 MP) | 1,829 KB | CC0 1.0 | [Wikimedia Commons — *Green and red polar lights (Unsplash)*](https://commons.wikimedia.org/wiki/File:Green_and_red_polar_lights_(Unsplash).jpg) |
| `02_mountain_wilderness.png` | PNG (`.png`) | `2048 × 1360` | 2,829 KB | CC0 1.0 | [Wikimedia Commons — *Alone in the unspoilt wilderness (Unsplash)*](https://commons.wikimedia.org/wiki/File:Alone_in_the_unspoilt_wilderness_(Unsplash).jpg) (lossless transcode from CC0 original) |
| `03_clouds_ocean_drone.webp` | WebP (`.webp`) | `2560 × 1707` | 442 KB | CC0 1.0 | [Wikimedia Commons — *Clouds above ocean drone view (Unsplash)*](https://commons.wikimedia.org/wiki/File:Clouds_above_ocean_drone_view_(Unsplash).jpg) (transcoded from CC0 original) |
| `04_pine_forest_fog.bmp` | BMP (`.bmp`) | `1600 × 1200` | 5,625 KB | CC0 1.0 | [Wikimedia Commons — *Fog descending on a pine forest (Unsplash)*](https://commons.wikimedia.org/wiki/File:Fog_descending_on_a_pine_forest_(Unsplash).jpg) (24-bit RGB BMP) |
| `05_lions_head_dusk.tif` | TIFF (`.tif`) | `2048 × 1371` | 5,760 KB | CC0 1.0 | [Wikimedia Commons — *Lion's Head at Dusk (Unsplash)*](https://commons.wikimedia.org/wiki/File:Lion%27s_Head_at_Dusk_(Unsplash).jpg) (Deflate lossless TIFF) |
| `06_bird_wing_skeleton.svg` | SVG Vector (`.svg`) | `1585 × 1286` (vector) | 69 KB | CC0 1.0 | [Wikimedia Commons — *Bird wing skeleton. Apus apus vs. Passer domesticus.svg*](https://commons.wikimedia.org/wiki/File:Bird_wing_skeleton._Apus_apus_vs._Passer_domesticus.svg) |
| `07_optical_fiber_modes.gif` | Animated GIF (`.gif`) | `600 × 386` (animated) | 2,662 KB | CC0 1.0 | [Wikimedia Commons — *Optical fibres modes vs wavelength.gif*](https://commons.wikimedia.org/wiki/File:Optical_fibres_modes_vs_wavelength.gif) |
| `08_pluto_rotation_nasa.apng` | Animated PNG (`.apng`) | `720 × 720` (animated) | 3,885 KB | Public Domain | [Wikimedia Commons — *Animated rotation of Pluto.png* (NASA / ESA / SwRI)](https://commons.wikimedia.org/wiki/File:Animated_rotation_of_Pluto.png) |

### L2 — Next-Gen High-Efficiency Codecs (4)

| Filename | Format / Container | Decoded Size | File Size | License | Upstream Source |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `09_sea_of_clouds_peaks.avif` | AVIF (`.avif`) | `2048 × 1366` | 212 KB | CC0 1.0 | [Wikimedia Commons — *Sea of clouds behind mountains (Unsplash)*](https://commons.wikimedia.org/wiki/File:Sea_of_clouds_behind_mountains_(Unsplash).jpg) (AV1 ISOBMFF) |
| `10_ocean_shore_waves.heic` | HEIC (`.heic`) | `2048 × 1536` | 1,744 KB | CC0 1.0 | [Wikimedia Commons — *Ocean arriving beach shore (Unsplash)*](https://commons.wikimedia.org/wiki/File:Ocean_arriving_beach_shore_(Unsplash).jpg) (HEVC `heic`) |
| `11_sunset_mountains.heif` | HEIF (`.heif`) | `2048 × 1370` | 1,143 KB | CC0 1.0 | [Wikimedia Commons — *Sunset in the mountains (Unsplash)*](https://commons.wikimedia.org/wiki/File:Sunset_in_the_mountains_(Unsplash).jpg) (HEVC `.heif` container) |
| `12_forest_clearing_aerial.jxl` | JPEG XL (`.jxl`) | `2048 × 1150` | 565 KB | CC0 1.0 | [Wikimedia Commons — *Forest clearing from above 1 (Unsplash)*](https://commons.wikimedia.org/wiki/File:Forest_clearing_from_above_1_(Unsplash).jpg) (ISO/IEC 18181 VarDCT) |

### L3 — Professional Graphics, Game Textures & Desktop Assets (7)

| Filename | Format / Container | Decoded Size | File Size | License | Upstream Source |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `13_hdr_carrots_aswf.exr` | OpenEXR HDR (`.exr`) | `600 × 400` (32-bit HDR) | 893 KB | BSD-3-Clause | [AcademySoftwareFoundation/openexr-images — `ScanLines/Carrots.exr`](https://github.com/AcademySoftwareFoundation/openexr-images/blob/main/ScanLines/Carrots.exr) (ZIP scanline compression) |
| `14_beach_mountain.dds` | DirectDraw Surface (`.dds`) | `1600 × 900` | 5,625 KB | CC0 1.0 | [Wikimedia Commons — *Huge beach Mountain (Unsplash)*](https://commons.wikimedia.org/wiki/File:Huge_beach_Mountain_(Unsplash).jpg) (DX texture container) |
| `15_salt_lake_peaks_rle.tga` | Truevision TGA (`.tga`) | `1600 × 1067` | 4,956 KB | CC0 1.0 | [Wikimedia Commons — *Salt Lake City mountains (Unsplash)*](https://commons.wikimedia.org/wiki/File:Salt_Lake_City_mountains_(Unsplash).jpg) (RLE compressed) |
| `16_ocean_city_multi.ico` | Windows Icon (`.ico`) | `256 × 256` (6 sizes) | 190 KB | CC0 1.0 | [Wikimedia Commons — *Ocean City, United States (Unsplash scgdtiUGQ2E)*](https://commons.wikimedia.org/wiki/File:Ocean_City,_United_States_(Unsplash_scgdtiUGQ2E).jpg) (contains `16/32/48/64/128/256px`) |
| `17_fog_mountain_forest.qoi` | Quite OK Image (`.qoi`) | `1920 × 1440` | 4,343 KB | CC0 1.0 | [Wikimedia Commons — *Fog covered mountain forest (Unsplash)*](https://commons.wikimedia.org/wiki/File:Fog_covered_mountain_forest_(Unsplash).jpg) (lossless QOI) |
| `18_mailboxes_krita_doc.kra` | Krita Document (`.kra`) | `1600 × 1060` | 2,467 KB | CC0 1.0 | [Wikimedia Commons — *Mailboxes - A Numbers Game (Unsplash)*](https://commons.wikimedia.org/wiki/File:Mailboxes_-_A_Numbers_Game_(Unsplash).jpg) (standard Krita 2.0 ZIP archive) |
| `19_ocean_city_pier_wic.jxr` | JPEG XR / HD Photo (`.jxr`) | `2400 × 1600` | 279 KB | CC0 1.0 | [Wikimedia Commons — *Ocean City, United States (Unsplash QELYdk58wOo)*](https://commons.wikimedia.org/wiki/File:Ocean_City,_United_States_(Unsplash_QELYdk58wOo).jpg) (Windows WIC `WmpBitmapEncoder`) |

### L4 — Native Camera RAW Captures Across 9 Brands (9)

All 9 Camera RAW files come directly from the open-source photography archive **[raw.pixls.us](https://raw.pixls.us/)** under **[CC0 1.0 Universal](https://creativecommons.org/publicdomain/zero/1.0/)**, preserving full raw sensor data, embedded high-res preview streams, and original camera/lens EXIF metadata:

| Filename | Extension | Camera Model | Sensor Specs | Embedded Preview | File Size | License | Upstream Sample ID |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `20_canon_eos_1000d.cr2` | Canon `.cr2` | Canon EOS 1000D | 10.1 MP (3:2) | `1936 × 1288` | 10.48 MB | CC0 1.0 | [`raw.pixls.us #1616`](https://raw.pixls.us/getfile.php/1616/nice/Canon%20-%20EOS%201000D%20-%20RAW%20(3:2).CR2) |
| `21_canon_eos_r6.cr3` | Canon `.cr3` | Canon EOS R6 | 20.0 MP (3:2 ISOBMFF) | `1620 × 1080` | 10.69 MB | CC0 1.0 | [`raw.pixls.us #4660`](https://raw.pixls.us/getfile.php/4660/nice/Canon%20-%20EOS%20R6%20-%203:2.CR3) |
| `22_nikon_d3.nef` | Nikon `.nef` | Nikon D3 | 12.2 MP (12-bit Lossless) | `4256 × 2832` | 10.33 MB | CC0 1.0 | [`raw.pixls.us #3518`](https://raw.pixls.us/getfile.php/3518/nice/Nikon%20-%20D3%20-%2012bit%2012bit%20compressed%20(Lossless)%20(3:2).NEF) |
| `23_sony_alpha_a200.arw` | Sony `.arw` | Sony DSLR-A200 | 10.1 MP (12-bit) | `1616 × 1080` | 10.89 MB | CC0 1.0 | [`raw.pixls.us #2271`](https://raw.pixls.us/getfile.php/2271/nice/Sony%20-%20DSLR-A200%20-%2012bit%2012bit%20compressed%20(3:2).ARW) |
| `24_apple_iphone_se.dng` | Adobe `.dng` | Apple iPhone SE | 12.2 MP (16-bit DNG) | `852 × 640` | 10.60 MB | CC0 1.0 | [`raw.pixls.us #1207`](https://raw.pixls.us/getfile.php/1207/nice/Apple%20-%20iPhone%20SE%20-%2016bit%20(4:3).dng) |
| `25_fujifilm_finepix_s5200.raf` | Fujifilm `.raf` | Fujifilm FinePix S5200 | 17.3 MP (`FUJIFILMCCD-RAW`) | `1600 × 1200` | 10.71 MB | CC0 1.0 | [`raw.pixls.us #1970`](https://raw.pixls.us/getfile.php/1970/nice/Fujifilm%20-%20FinePix%20S5200%20-%204:3.RAF) |
| `26_olympus_e510.orf` | Olympus `.orf` | Olympus E-510 | 10.4 MP (`IIRO` 16-bit) | `1600 × 1200` | 10.33 MB | CC0 1.0 | [`raw.pixls.us #5449`](https://raw.pixls.us/getfile.php/5449/nice/Olympus%20-%20E-510%20-%2016bit%20(4:3).ORF) |
| `27_panasonic_lumix_lx7.rw2` | Panasonic `.rw2` | Panasonic DMC-LX7 | 10.0 MP (`IIU\0` 4:3) | `1920 × 1440` | 11.73 MB | CC0 1.0 | [`raw.pixls.us #1773`](https://raw.pixls.us/getfile.php/1773/nice/Panasonic%20-%20DMC-LX7%20-%204:3.RW2) |
| `28_pentax_k200d.pef` | Pentax `.pef` | Pentax K200D | 10.3 MP (12-bit) | `3872 × 2592` | 10.29 MB | CC0 1.0 | [`raw.pixls.us #5247`](https://raw.pixls.us/getfile.php/5247/nice/Pentax%20-%20K200D%20-%2012bit%2012bit%20compressed%20(3:2).PEF) |

---

## Running Compatibility Tests

```powershell
go test -v ./internal/decoder -run TestRepositoryHighResFormatSamplesCompatibility
```

> **BSD-3-Clause Notice (`13_hdr_carrots_aswf.exr`)**:
> Copyright (c) Contributors to the OpenEXR Project / Industrial Light & Magic, a division of Lucasfilm Entertainment Company Ltd. All rights reserved. Released under the BSD-3-Clause License (see <https://github.com/AcademySoftwareFoundation/openexr-images/blob/main/LICENSE.md>).

---

[← Formats, RAW & HDR](../../docs/GUIDE.md#formats-raw-and-hdr) · [Back to README](../../README.md)
