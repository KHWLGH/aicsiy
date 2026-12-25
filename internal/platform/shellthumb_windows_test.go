//go:build windows

package platform

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestBGRA_DIBToNRGBAOpaqueZeroAlpha 验证全零 alpha 的不透明 DIB 被强制设为 A=255。
func TestBGRA_DIBToNRGBAOpaqueZeroAlpha(t *testing.T) {
	// 1x2 BGRA：像素0 = (B=10,G=20,R=30,A=0)，像素1 = (B=40,G=50,R=60,A=0)
	pix := []byte{
		10, 20, 30, 0,
		40, 50, 60, 0,
	}
	img := bgraDIBToNRGBA(pix, 2, 1)
	if got := img.NRGBAAt(0, 0); got != (color.NRGBA{R: 30, G: 20, B: 10, A: 255}) {
		t.Fatalf("像素0 = %+v", got)
	}
	if got := img.NRGBAAt(1, 0); got != (color.NRGBA{R: 60, G: 50, B: 40, A: 255}) {
		t.Fatalf("像素1 = %+v", got)
	}
}

// TestBGRA_DIBToNRGBA_Premultiplied 验证 PARGB32 预乘像素被正确反预乘。
func TestBGRA_DIBToNRGBA_Premultiplied(t *testing.T) {
	// 2x1：像素0 为半透明预乘 (B=100,G=50,R=25,A=128)
	//       像素1 为全透明 (0,0,0,0)
	pix := []byte{
		100, 50, 25, 128,
		0, 0, 0, 0,
	}
	img := bgraDIBToNRGBA(pix, 2, 1)
	p0 := img.NRGBAAt(0, 0)
	wantR := byte((25*255 + 128/2) / 128)
	wantG := byte((50*255 + 128/2) / 128)
	wantB := byte((100*255 + 128/2) / 128)
	if p0 != (color.NRGBA{R: wantR, G: wantG, B: wantB, A: 128}) {
		t.Fatalf("像素0 = %+v, 期望 R=%d G=%d B=%d A=128", p0, wantR, wantG, wantB)
	}
	if p1 := img.NRGBAAt(1, 0); p1 != (color.NRGBA{}) {
		t.Fatalf("全透明像素 = %+v, 期望全零", p1)
	}
}

// TestBGRA_DIBToNRGBA_StraightAlpha 验证直通 alpha 的 BGRA 像素仅交换 B/R，不改变通道值。
func TestBGRA_DIBToNRGBA_StraightAlpha(t *testing.T) {
	// 像素 (B=200,G=50,R=20,A=64)：b>a 判定为直通 alpha
	pix := []byte{200, 50, 20, 64}
	img := bgraDIBToNRGBA(pix, 1, 1)
	if got := img.NRGBAAt(0, 0); got != (color.NRGBA{R: 20, G: 50, B: 200, A: 64}) {
		t.Fatalf("直通像素 = %+v", got)
	}
	// 含透明区域保留非零 RGB + 暗色半透明像素：a==0 处 RGB>0 仍应判定为直通 alpha 而非误当 PARGB32 反预乘
	pix2 := []byte{
		10, 20, 30, 0,
		20, 30, 40, 128,
	}
	img2 := bgraDIBToNRGBA(pix2, 2, 1)
	if got := img2.NRGBAAt(1, 0); got != (color.NRGBA{R: 40, G: 30, B: 20, A: 128}) {
		t.Fatalf("混合直通像素不应反预乘提亮: got %+v", got)
	}
}

// TestBGRA_DIBToNRGBA_ForceOpaque 验证非 32bpp 源位图强制忽略保留字节并设为 A=255。
func TestBGRA_DIBToNRGBA_ForceOpaque(t *testing.T) {
	pix := []byte{10, 20, 30, 42}
	img := bgraDIBToNRGBAWithOpaque(pix, 1, 1, true)
	if got := img.NRGBAAt(0, 0); got != (color.NRGBA{R: 30, G: 20, B: 10, A: 255}) {
		t.Fatalf("forceOpaque 像素 = %+v, 期望 R=30 G=20 B=10 A=255", got)
	}
}

// TestDownscaleNRGBA 验证缩放尺寸策略：不放大、横图与竖图均按最长边缩放到 maxSide。
func TestDownscaleNRGBA(t *testing.T) {
	if got := downscaleNRGBA(nil, 128); got != nil {
		t.Fatalf("nil 输入应返回 nil")
	}
	small := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	if got := downscaleNRGBA(small, 128); got != small {
		t.Fatalf("小于 maxSide 时不应缩放")
	}

	landscape := image.NewNRGBA(image.Rect(0, 0, 512, 256))
	lgot := downscaleNRGBA(landscape, 128)
	if b := lgot.Bounds(); b.Dx() != 128 || b.Dy() != 64 {
		t.Fatalf("横图缩放尺寸 = %dx%d, 期望 128x64", b.Dx(), b.Dy())
	}

	portrait := image.NewNRGBA(image.Rect(0, 0, 256, 512))
	pgot := downscaleNRGBA(portrait, 128)
	if b := pgot.Bounds(); b.Dx() != 64 || b.Dy() != 128 {
		t.Fatalf("竖图缩放尺寸 = %dx%d, 期望 64x128", b.Dx(), b.Dy())
	}
}

// TestNormalizeShellPath 验证 \\?\ 与 \\?\UNC\ 前缀会被剥离并清理路径。
func TestNormalizeShellPath(t *testing.T) {
	// 普通长路径前缀
	got := normalizeShellPath(`\\?\C:\Users\demo\Pictures\a.png`)
	want := `C:\Users\demo\Pictures\a.png`
	if got != want {
		t.Fatalf("normalizeShellPath(\\\\?\\C:) = %q, 期望 %q", got, want)
	}

	// UNC 长路径前缀应还原为 \\server\share 形式（大小写不敏感）
	gotUNC := normalizeShellPath(`\\?\UNC\server\share\dir\a.png`)
	wantUNC := `\\server\share\dir\a.png`
	if gotUNC != wantUNC {
		t.Fatalf("normalizeShellPath(\\\\?\\UNC\\) = %q, 期望 %q", gotUNC, wantUNC)
	}
	gotUNCLower := normalizeShellPath(`\\?\unc\server\share\dir\a.png`)
	if gotUNCLower != wantUNC {
		t.Fatalf("normalizeShellPath(\\\\?\\unc\\) = %q, 期望 %q", gotUNCLower, wantUNC)
	}

	// 含多余分隔符的路径应被 filepath.Clean 清理
	gotClean := normalizeShellPath(`C:\Users\demo\\Pictures\.\a.png`)
	if gotClean != `C:\Users\demo\Pictures\a.png` {
		t.Fatalf("normalizeShellPath 清理结果 = %q", gotClean)
	}
}

// TestShellThumbFlagsForAttr 验证按需召回与纯离线属性对应的 SIIGBF 标志选择。
func TestShellThumbFlagsForAttr(t *testing.T) {
	wantBase := uint32(siigbfThumbnailOnly | siigbfBiggerSizeOK)
	if got := shellThumbFlagsForAttr(fileAttrRecallOnDataAccess); got != wantBase {
		t.Fatalf("RECALL_ON_DATA_ACCESS flags = 0x%x, 期望 0x%x", got, wantBase)
	}
	if got := shellThumbFlagsForAttr(fileAttrRecallOnOpen); got != wantBase {
		t.Fatalf("RECALL_ON_OPEN flags = 0x%x, 期望 0x%x", got, wantBase)
	}
	// 纯离线属性必须附加 INCACHEONLY
	wantOffline := uint32(siigbfThumbnailOnly | siigbfBiggerSizeOK | siigbfInCacheOnly)
	if got := shellThumbFlagsForAttr(fileAttrOffline); got != wantOffline {
		t.Fatalf("OFFLINE flags = 0x%x, 期望 0x%x", got, wantOffline)
	}
	// 离线 + 召回标志并存时不属于“纯离线”，不应附加 INCACHEONLY
	recallOffline := uint32(fileAttrOffline | fileAttrRecallOnDataAccess)
	if got := shellThumbFlagsForAttr(recallOffline); got != wantBase {
		t.Fatalf("OFFLINE|RECALL flags = 0x%x, 期望 0x%x", got, wantBase)
	}
	// 无效属性退化为基础标志
	if got := shellThumbFlagsForAttr(invalidFileAttributes); got != wantBase {
		t.Fatalf("INVALID flags = 0x%x, 期望 0x%x", got, wantBase)
	}
	// 云占位状态下的非云原生专业格式（.psd/.exr/.dds/.kra/.jxl/.tga/.qoi/.svg）必须强制 INCACHEONLY，
	// 防止 Shell 回落调用本地 IThumbnailProvider::IInitializeWithStream 反向触发 OneDrive 全量下载！
	for _, p := range []string{`C:\OneDrive\a.psd`, `C:\OneDrive\b.exr`, `C:\OneDrive\c.dds`, `C:\OneDrive\d.kra`, `C:\OneDrive\e.jxl`, `C:\OneDrive\f.svg`} {
		if got := shellThumbFlagsForPathAttr(p, fileAttrRecallOnDataAccess); got&siigbfInCacheOnly == 0 {
			t.Fatalf("%s on cloud placeholder must set SIIGBF_INCACHEONLY, got 0x%x", p, got)
		}
	}
	// 普通云原生格式（.jpg/.png）在 RECALL_ON_DATA_ACCESS 下仍允许拉取 OneDrive 服务端缩略图
	if got := shellThumbFlagsForPathAttr(`C:\OneDrive\photo.jpg`, fileAttrRecallOnDataAccess); got&siigbfInCacheOnly != 0 {
		t.Fatalf("photo.jpg on cloud placeholder should allow cloud thumbnail fetch, got 0x%x", got)
	}

	// 目录级熔断器：连续 3 次超时后打开熔断，成功后清除
	var br dirCircuitBreaker
	now := time.Now()
	d := `C:\OneDrive\StalledFolder`
	br.recordTimeout(d, now)
	br.recordTimeout(d, now)
	if br.isOpen(d, now) {
		t.Fatal("breaker should not open before threshold")
	}
	br.recordTimeout(d, now)
	if !br.isOpen(d, now.Add(5*time.Second)) {
		t.Fatal("breaker should be open after 3 consecutive timeouts")
	}
	if br.isOpen(d, now.Add(cloudBreakerCooldown+time.Second)) {
		t.Fatal("breaker should close after cooldown")
	}
	br.recordTimeout(d, now)
	br.recordSuccess(d)
	if br.isOpen(d, now) {
		t.Fatal("breaker should reset on success")
	}
}

// TestCloudPlaceholderThumbnailCancelled 验证已取消 context 立即返回 context.Canceled。
func TestCloudPlaceholderThumbnailCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	img, err := CloudPlaceholderThumbnail(ctx, `C:\nonexistent\a.png`, 128)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, 期望 context.Canceled", err)
	}
	if img != nil {
		t.Fatalf("img = %v, 期望 nil", img)
	}
}

// TestCloudPlaceholderThumbnailEmptyPath 验证空路径返回 (nil, nil)。
func TestCloudPlaceholderThumbnailEmptyPath(t *testing.T) {
	img, err := CloudPlaceholderThumbnail(context.Background(), "", 128)
	if err != nil {
		t.Fatalf("err = %v, 期望 nil", err)
	}
	if img != nil {
		t.Fatalf("img = %v, 期望 nil", img)
	}
}

// TestCloudPlaceholderThumbnailTempPNG 端到端验证真实临时 PNG 文件能通过 Shell 提取缩略图。
func TestCloudPlaceholderThumbnailTempPNG(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.png")

	src := image.NewNRGBA(image.Rect(0, 0, 256, 192))
	for y := 0; y < 192; y++ {
		for x := 0; x < 256; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatalf("生成 PNG 失败: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("写入临时 PNG 失败: %v", err)
	}

	img, err := CloudPlaceholderThumbnail(context.Background(), path, 128)
	if err != nil {
		t.Fatalf("CloudPlaceholderThumbnail 失败: %v", err)
	}
	if img == nil {
		t.Fatal("返回缩略图为 nil")
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 || b.Dx() > 128 || b.Dy() > 128 {
		t.Fatalf("缩略图尺寸异常: %dx%d", b.Dx(), b.Dy())
	}
	nonEmpty := false
	for _, v := range img.Pix {
		if v != 0 {
			nonEmpty = true
			break
		}
	}
	if !nonEmpty {
		t.Fatal("缩略图像素全为空")
	}
}
