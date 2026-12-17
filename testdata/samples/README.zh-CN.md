[← aicsiy](../../README.zh-CN.md) · [使用手册](../../docs/GUIDE.zh-CN.md#支持格式与-hdr) · [开发指南](../../docs/DEVELOPMENT.zh-CN.md) · [性能复测](../../docs/PERFORMANCE.zh-CN.md) | [English](README.md) · **简体中文**

# `aicsiy` 全格式高分辨率兼容性测试样张库 (`testdata/samples`)

[授权声明](#开源与免费商用授权声明-license-summary) · [28 种格式明细](#全-28-种格式样张明细与来源溯源) · [兼容测试](#运行自动化格式兼容测试)

本目录收录了覆盖 `aicsiy` 全部 **28 种主力图像格式家族**（`L1` 基础光栅/矢量/动图、`L2` 新世代高压缩编码、`L3` 专业图形与生产力工程格式、`L4` 九大相机厂商原生 RAW 原片）的真实高分辨率测试素材，供自动化解码回归测试（[`internal/decoder/samples_compat_test.go`](../../internal/decoder/samples_compat_test.go)）与 UI 交互/渲染基准验证直接复用。

> **格式统计口径说明**：本测试集按 **28 种主要格式家族**组织；而在完整支持列表（包含同族多扩展名如 `.jpg/.jpeg/.jpe/.jfif`、`.bmp/.dib`、`.ico/.cur`、`.jxr/.wdp/.hdp` 等）下，`aicsiy` 共原生支持 **37 种查看扩展名**与 **11 种导出格式**，详见 [支持格式与 HDR](../../docs/GUIDE.zh-CN.md#支持格式与-hdr) / [Formats, RAW and HDR](../../docs/GUIDE.md#formats-raw-and-hdr)。

## 开源与免费商用授权声明 (License Summary)

本目录内所有素材均严格筛选自明确豁免版权或采用宽松开源许可的上游权威图库，**100% 允许免费商业使用、修改、重分发及纳入开源代码仓库**：

| 许可证类型 | 适用文件范围 | 商业与开源合规性说明 |
| :--- | :--- | :--- |
| **[CC0 1.0 Universal (Public Domain Dedication)](https://creativecommons.org/publicdomain/zero/1.0/)** | `01`–`07`、`09`–`12`、`14`–`28`（共 26 个文件） | 权利人已放弃全球范围内一切版权及邻接权，可无条件用于开源项目与商业软件分发 |
| **Public Domain (NASA / US Gov & SwRI)** | `08_pluto_rotation_nasa.apng`（1 个文件） | 源自美国宇航局 (NASA) 新视野号冥王星公有领域影像序列合成的多帧 APNG |
| **[BSD-3-Clause License](https://github.com/AcademySoftwareFoundation/openexr-images/blob/main/LICENSE.md)** | `13_hdr_carrots_aswf.exr`（1 个文件） | 源自 Academy Software Foundation 官方 `openexr-images` 标准 HDR 测试集（Copyright © Industrial Light & Magic / ASWF） |

---

## 全 28 种格式样张明细与来源溯源

### L1 — 核心日常光栅、矢量与多帧动图 (8 种)

| 文件名 | 格式 / 容器 | 解码分辨率 | 体积 | 许可协议 | 上游来源与原始文件链接 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `01_polar_lights_5k.jpg` | JPEG (`.jpg`) | `5278 × 3519` (18.6 MP) | 1,829 KB | CC0 1.0 | [Wikimedia Commons — *Green and red polar lights (Unsplash)*](https://commons.wikimedia.org/wiki/File:Green_and_red_polar_lights_(Unsplash).jpg) |
| `02_mountain_wilderness.png` | PNG (`.png`) | `2048 × 1360` | 2,829 KB | CC0 1.0 | [Wikimedia Commons — *Alone in the unspoilt wilderness (Unsplash)*](https://commons.wikimedia.org/wiki/File:Alone_in_the_unspoilt_wilderness_(Unsplash).jpg)（由 CC0 原片无损转码） |
| `03_clouds_ocean_drone.webp` | WebP (`.webp`) | `2560 × 1707` | 442 KB | CC0 1.0 | [Wikimedia Commons — *Clouds above ocean drone view (Unsplash)*](https://commons.wikimedia.org/wiki/File:Clouds_above_ocean_drone_view_(Unsplash).jpg)（由 CC0 原片转码） |
| `04_pine_forest_fog.bmp` | BMP (`.bmp`) | `1600 × 1200` | 5,625 KB | CC0 1.0 | [Wikimedia Commons — *Fog descending on a pine forest (Unsplash)*](https://commons.wikimedia.org/wiki/File:Fog_descending_on_a_pine_forest_(Unsplash).jpg)（24-bit RGB BMP） |
| `05_lions_head_dusk.tif` | TIFF (`.tif`) | `2048 × 1371` | 5,760 KB | CC0 1.0 | [Wikimedia Commons — *Lion's Head at Dusk (Unsplash)*](https://commons.wikimedia.org/wiki/File:Lion%27s_Head_at_Dusk_(Unsplash).jpg)（Deflate 无损压缩 TIFF） |
| `06_bird_wing_skeleton.svg` | SVG 矢量 (`.svg`) | `1585 × 1286` (矢量) | 69 KB | CC0 1.0 | [Wikimedia Commons — *Bird wing skeleton. Apus apus vs. Passer domesticus.svg*](https://commons.wikimedia.org/wiki/File:Bird_wing_skeleton._Apus_apus_vs._Passer_domesticus.svg) |
| `07_optical_fiber_modes.gif` | 动画 GIF (`.gif`) | `600 × 386` (多帧动图) | 2,662 KB | CC0 1.0 | [Wikimedia Commons — *Optical fibres modes vs wavelength.gif*](https://commons.wikimedia.org/wiki/File:Optical_fibres_modes_vs_wavelength.gif) |
| `08_pluto_rotation_nasa.apng` | 动画 PNG (`.apng`) | `720 × 720` (多帧动图) | 3,885 KB | Public Domain | [Wikimedia Commons — *Animated rotation of Pluto.png* (NASA / ESA / SwRI)](https://commons.wikimedia.org/wiki/File:Animated_rotation_of_Pluto.png) |

### L2 — 新世代高压缩率图像编码 (4 种)

| 文件名 | 格式 / 容器 | 解码分辨率 | 体积 | 许可协议 | 上游来源与原始文件链接 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `09_sea_of_clouds_peaks.avif` | AVIF (`.avif`) | `2048 × 1366` | 212 KB | CC0 1.0 | [Wikimedia Commons — *Sea of clouds behind mountains (Unsplash)*](https://commons.wikimedia.org/wiki/File:Sea_of_clouds_behind_mountains_(Unsplash).jpg)（AV1 ISOBMFF 编码） |
| `10_ocean_shore_waves.heic` | HEIC (`.heic`) | `2048 × 1536` | 1,744 KB | CC0 1.0 | [Wikimedia Commons — *Ocean arriving beach shore (Unsplash)*](https://commons.wikimedia.org/wiki/File:Ocean_arriving_beach_shore_(Unsplash).jpg)（HEVC `heic` 编码） |
| `11_sunset_mountains.heif` | HEIF (`.heif`) | `2048 × 1370` | 1,143 KB | CC0 1.0 | [Wikimedia Commons — *Sunset in the mountains (Unsplash)*](https://commons.wikimedia.org/wiki/File:Sunset_in_the_mountains_(Unsplash).jpg)（HEVC `.heif` 扩展容器） |
| `12_forest_clearing_aerial.jxl` | JPEG XL (`.jxl`) | `2048 × 1150` | 565 KB | CC0 1.0 | [Wikimedia Commons — *Forest clearing from above 1 (Unsplash)*](https://commons.wikimedia.org/wiki/File:Forest_clearing_from_above_1_(Unsplash).jpg)（ISO/IEC 18181 VarDCT） |

### L3 — 专业图形、游戏纹理与桌面工程格式 (7 种)

| 文件名 | 格式 / 容器 | 解码分辨率 | 体积 | 许可协议 | 上游来源与原始文件链接 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `13_hdr_carrots_aswf.exr` | OpenEXR HDR (`.exr`) | `600 × 400` (32-bit HDR) | 893 KB | BSD-3-Clause | [AcademySoftwareFoundation/openexr-images — `ScanLines/Carrots.exr`](https://github.com/AcademySoftwareFoundation/openexr-images/blob/main/ScanLines/Carrots.exr)（ZIP 扫描线压缩） |
| `14_beach_mountain.dds` | DirectDraw Surface (`.dds`) | `1600 × 900` | 5,625 KB | CC0 1.0 | [Wikimedia Commons — *Huge beach Mountain (Unsplash)*](https://commons.wikimedia.org/wiki/File:Huge_beach_Mountain_(Unsplash).jpg)（DX纹理容器） |
| `15_salt_lake_peaks_rle.tga` | Truevision TGA (`.tga`) | `1600 × 1067` | 4,956 KB | CC0 1.0 | [Wikimedia Commons — *Salt Lake City mountains (Unsplash)*](https://commons.wikimedia.org/wiki/File:Salt_Lake_City_mountains_(Unsplash).jpg)（RLE 行程编码压缩） |
| `16_ocean_city_multi.ico` | Windows Icon (`.ico`) | `256 × 256` (含 6 级尺寸) | 190 KB | CC0 1.0 | [Wikimedia Commons — *Ocean City, United States (Unsplash scgdtiUGQ2E)*](https://commons.wikimedia.org/wiki/File:Ocean_City,_United_States_(Unsplash_scgdtiUGQ2E).jpg)（内含 `16/32/48/64/128/256px`） |
| `17_fog_mountain_forest.qoi` | Quite OK Image (`.qoi`) | `1920 × 1440` | 4,343 KB | CC0 1.0 | [Wikimedia Commons — *Fog covered mountain forest (Unsplash)*](https://commons.wikimedia.org/wiki/File:Fog_covered_mountain_forest_(Unsplash).jpg)（无损 QOI 编码） |
| `18_mailboxes_krita_doc.kra` | Krita 工程文档 (`.kra`) | `1600 × 1060` | 2,467 KB | CC0 1.0 | [Wikimedia Commons — *Mailboxes - A Numbers Game (Unsplash)*](https://commons.wikimedia.org/wiki/File:Mailboxes_-_A_Numbers_Game_(Unsplash).jpg)（标准 Krita 2.0 ZIP 工程归档） |
| `19_ocean_city_pier_wic.jxr` | JPEG XR / HD Photo (`.jxr`) | `2400 × 1600` | 279 KB | CC0 1.0 | [Wikimedia Commons — *Ocean City, United States (Unsplash QELYdk58wOo)*](https://commons.wikimedia.org/wiki/File:Ocean_City,_United_States_(Unsplash_QELYdk58wOo).jpg)（Windows WIC `WmpBitmapEncoder` 原生编码） |

### L4 — 九大相机品牌原生实拍 Camera RAW 原片 (9 种)

全部 9 个相机 RAW 原片均直接采自开源摄影社区 **[raw.pixls.us](https://raw.pixls.us/)** 公共样张档案库，采用 **[CC0 1.0 Universal](https://creativecommons.org/publicdomain/zero/1.0/)** 公共领域献词发布，保留完整的传感器原始数据、内嵌高清预览流及原始机身/镜头 EXIF 元数据：

| 文件名 | 格式扩展名 | 实拍相机型号 | 传感器规格 | 内嵌预览分辨率 | 体积 | 许可协议 | 上游原始样张 ID |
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

## 运行自动化格式兼容测试

```powershell
go test -v ./internal/decoder -run TestRepositoryHighResFormatSamplesCompatibility
```

> **关于 BSD-3-Clause (`13_hdr_carrots_aswf.exr`) 的版权保留声明**：
> Copyright (c) Contributors to the OpenEXR Project / Industrial Light & Magic, a division of Lucasfilm Entertainment Company Ltd. All rights reserved. Released under the BSD-3-Clause License (see <https://github.com/AcademySoftwareFoundation/openexr-images/blob/main/LICENSE.md>).

---

[← 支持格式与 HDR](../../docs/GUIDE.zh-CN.md#支持格式与-hdr) · [返回主页](../../README.zh-CN.md)
