package ui

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"math"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

// solidCloudThumb 生成 32×32 纯色云端占位缩略图，用于确定性 UI 测试。
func solidCloudThumb(c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

// waitCloudThumbReady 轮询等待 ThumbStore 中指定路径的云端缩略图就绪。
func waitCloudThumbReady(t *testing.T, uiApp *AppUI, path string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !uiApp.thumbStore.IsCloudThumb(path) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for cloud thumbnail of %q", path)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestCloudThumbFilmstripUpgradeOnHydration 验证胶片条先显示云端占位缩略图，
// 当本地资源水合完成并被 Seed 写入后，自动升级为本地高清缩略图。
func TestCloudThumbFilmstripUpgradeOnHydration(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "00_cloud.png")
	p1 := filepath.Join(dir, "01_current_blocked.png")
	writeTestPNG(t, p0, 200, 160, color.RGBA{G: 220, A: 255})
	writeTestPNG(t, p1, 200, 160, color.RGBA{B: 220, A: 255})

	localA := decoder.AssetFromImage(p0, decoder.FormatPNG, "PNG", 0, solidFilmstripImage(color.NRGBA{G: 255, A: 255}))
	localB := decoder.AssetFromImage(p1, decoder.FormatPNG, "PNG", 0, solidFilmstripImage(color.NRGBA{B: 255, A: 255}))

	releaseA := make(chan struct{})
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.ThemeMode = app.ThemeDark
	st.Settings.ShowFilmstrip = true
	st.Cache = cache.NewRingCache(1, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
		if path == p0 {
			select {
			case <-releaseA:
				return localA, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return localB, nil
	}, func(string) {})
	t.Cleanup(st.Cache.Clear)

	if !st.OpenPaths([]string{p0, p1}) || st.Playlist.Len() != 2 {
		t.Fatal("failed to open two-image playlist")
	}
	// 当前图像 p1 立即就绪，邻图 p0 停留在阻塞解码状态，使胶片条成为唯一加载 p0 缩略图的入口。
	if !st.JumpTo(1) || st.Playlist.Current() != p1 {
		t.Fatalf("failed to select ready current image %q", p1)
	}
	waitReady(t, st)

	uiApp := NewAppUI(st)
	t.Cleanup(uiApp.thumbStore.Clear)
	uiApp.thumbStore.SkipBackground = func(string) bool { return true }
	uiApp.thumbStore.CloudThumbnail = func(context.Context, string, int) (*image.NRGBA, error) {
		return solidCloudThumb(color.NRGBA{R: 255, A: 255}), nil
	}

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// 等待胶片条触发异步云端缩略图加载并进入 IsCloudThumb 状态。
	deadline := time.Now().Add(3 * time.Second)
	for !uiApp.thumbStore.IsCloudThumb(p0) {
		if time.Now().After(deadline) {
			t.Fatalf("filmstrip did not load cloud placeholder thumbnail for %q", p0)
		}
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	if _, ok := tt.Find("Thumb 1"); !ok {
		t.Fatalf("filmstrip failed to render Thumb 1, texts=%v", tt.Texts())
	}
	if !uiApp.thumbStore.IsCloudThumb(p0) {
		t.Fatal("expected p0 thumbnail to be marked as cloud placeholder")
	}

	// 模拟本地资源水合完成：p0 在 RingCache 中解码就绪。
	close(releaseA)
	deadline = time.Now().Add(3 * time.Second)
	for {
		state, asset, _ := st.Cache.Get(p0)
		if state == cache.StateReady && asset != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for local asset hydration of %q", p0)
		}
		time.Sleep(5 * time.Millisecond)
	}

	tt.Frame()
	if uiApp.thumbStore.IsCloudThumb(p0) {
		t.Fatal("expected filmstrip Seed to replace cloud thumbnail with local HD thumbnail")
	}
	if got := uiApp.thumbStore.Image(p0); got != localA.Thumb {
		t.Fatal("expected ThumbStore to contain the hydrated local thumbnail")
	}
}

// TestStageDelayedCloudLoadingPill 验证单图主舞台在云端缩略图加载超过 200ms 后才显示
// 本地化加载状态胶囊，支持深/浅色主题与中/英文，并在本地资源就绪后彻底消失。
func TestStageDelayedCloudLoadingPill(t *testing.T) {
	cases := []struct {
		name  string
		theme app.ThemeMode
		lang  i18n.Lang
		want  string
	}{
		{"dark-zh", app.ThemeDark, i18n.LangZH, "正在从云端加载..."},
		{"light-zh", app.ThemeLight, i18n.LangZH, "正在从云端加载..."},
		{"dark-en", app.ThemeDark, i18n.LangEN, "Loading from cloud..."},
		{"light-en", app.ThemeLight, i18n.LangEN, "Loading from cloud..."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "cloud_only.png")
			writeTestPNG(t, p, 200, 160, color.RGBA{R: 120, G: 180, B: 220, A: 255})
			localAsset := decoder.AssetFromImage(p, decoder.FormatPNG, "PNG", 0, solidFilmstripImage(color.NRGBA{G: 220, A: 255}))

			release := make(chan struct{})
			st := app.NewState(&fakeHost{})
			st.Lang = tc.lang
			st.ThemeMode = tc.theme
			st.Settings.ShowFilmstrip = false
			st.Cache = cache.NewRingCache(0, 1, func(ctx context.Context, _ string) (*decoder.Asset, error) {
				select {
				case <-release:
					return localAsset, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}, func(string) {})
			t.Cleanup(st.Cache.Clear)

			if !st.OpenPaths([]string{p}) {
				t.Fatalf("OpenPaths(%q) failed", p)
			}
			if state, asset, _ := st.CurrentAsset(); state != cache.StateLoading || asset != nil {
				t.Fatalf("expected blocked decode to stay loading, got state=%v asset=%v", state, asset)
			}

			uiApp := NewAppUI(st)
			t.Cleanup(uiApp.thumbStore.Clear)
			uiApp.thumbStore.SkipBackground = func(string) bool { return true }
			uiApp.thumbStore.CloudThumbnail = func(context.Context, string, int) (*image.NRGBA, error) {
				return solidCloudThumb(color.NRGBA{R: 255, A: 255}), nil
			}

			// 预加载云端占位缩略图，使首帧即进入“预览缩略图 + 延迟状态胶囊”分支。
			uiApp.thumbStore.Bitmap(p)
			waitCloudThumbReady(t, uiApp, p)
			if got := uiApp.tr().DownloadingCloudImage; got != tc.want {
				t.Fatalf("DownloadingCloudImage label = %q, want %q", got, tc.want)
			}

			dark := tc.theme == app.ThemeDark
			tt := myui.NewTester(uiApp.View, 1280, 800)
			tt.SetDark(dark)
			tt.Frame()

			if tt.HasText(tc.want) {
				t.Fatalf("loading pill must not appear at t=0, texts=%v", tt.Texts())
			}
			tt.Advance(150 * time.Millisecond)
			tt.Frame()
			if tt.HasText(tc.want) {
				t.Fatalf("loading pill must not appear before 200ms delay, texts=%v", tt.Texts())
			}

			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			if !tt.HasText(tc.want) {
				t.Fatalf("expected cloud loading pill %q after 200ms, texts=%v", tc.want, tt.Texts())
			}
			if r, ok := tt.Find(tc.want); ok {
				cx := r.X + r.W*0.5
				if math.Abs(float64(cx-640)) > 200 || r.Y < 400 {
					t.Fatalf("expected centered bottom pill, got rect=%+v", r)
				}
			}

			// 解除阻塞：本地资源就绪后状态胶囊消失，且稳定态保持 0 个亚克力表面。
			close(release)
			waitReady(t, st)
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			tt.Frame()
			if tt.HasText(tc.want) {
				t.Fatalf("loading pill should disappear after asset ready, texts=%v", tt.Texts())
			}
			if got := uiApp.LastFrameAcrylicCount(); got != 0 {
				t.Fatalf("settled Inspect expected 0 acrylic surfaces, got %d", got)
			}
		})
	}
}

// TestCompareDelayedLoadingPill 验证双图对比（并排与分屏）中，槽位 B 在云端缩略图上
// 加载超过 200ms 后才显示延迟状态胶囊；本地资源就绪后胶囊消失且亚克力计数归零。
func TestCompareDelayedLoadingPill(t *testing.T) {
	layouts := []struct {
		name   string
		layout app.CompareLayout
	}{
		{"side-by-side", app.CompareSideBySide},
		{"split", app.CompareSplit},
	}
	for _, tc := range layouts {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			pA := filepath.Join(dir, "00_a.png")
			pB := filepath.Join(dir, "01_b_cloud.png")
			writeTestPNG(t, pA, 200, 160, color.RGBA{G: 180, A: 255})
			writeTestPNG(t, pB, 200, 160, color.RGBA{B: 180, A: 255})
			localA := decoder.AssetFromImage(pA, decoder.FormatPNG, "PNG", 0, solidFilmstripImage(color.NRGBA{G: 255, A: 255}))
			localB := decoder.AssetFromImage(pB, decoder.FormatPNG, "PNG", 0, solidFilmstripImage(color.NRGBA{B: 255, A: 255}))

			releaseB := make(chan struct{})
			st := app.NewState(&fakeHost{})
			st.Lang = i18n.LangZH
			st.ThemeMode = app.ThemeDark
			st.Settings.ShowFilmstrip = false
			st.Cache = cache.NewRingCache(1, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
				if path == pB {
					select {
					case <-releaseB:
						return localB, nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return localA, nil
			}, func(string) {})
			t.Cleanup(st.Cache.Clear)

			if !st.OpenPaths([]string{pA, pB}) {
				t.Fatal("failed to open compare fixtures")
			}
			waitReady(t, st)
			if !st.EnterCompare() {
				t.Fatal("EnterCompare failed")
			}
			st.Compare.Layout = tc.layout
			if st.Compare.SlotA.Path != pA || st.Compare.SlotB.Path != pB {
				t.Fatalf("unexpected compare slots: A=%q B=%q", st.Compare.SlotA.Path, st.Compare.SlotB.Path)
			}
			if stateB, assetB, _ := st.CompareAsset(app.CompareSlotB); stateB != cache.StateLoading || assetB != nil {
				t.Fatalf("expected slot B blocked in loading, got state=%v asset=%v", stateB, assetB)
			}

			uiApp := NewAppUI(st)
			t.Cleanup(uiApp.thumbStore.Clear)
			uiApp.thumbStore.SkipBackground = func(string) bool { return true }
			uiApp.thumbStore.CloudThumbnail = func(context.Context, string, int) (*image.NRGBA, error) {
				return solidCloudThumb(color.NRGBA{R: 255, A: 255}), nil
			}
			uiApp.thumbStore.Bitmap(pB)
			waitCloudThumbReady(t, uiApp, pB)

			want := uiApp.tr().DownloadingCloudImage
			tt := myui.NewTester(uiApp.View, 1280, 800)
			tt.SetDark(true)
			tt.Frame()

			if tt.HasText(want) {
				t.Fatalf("compare loading pill must not appear at t=0, texts=%v", tt.Texts())
			}
			tt.Advance(150 * time.Millisecond)
			tt.Frame()
			if tt.HasText(want) {
				t.Fatalf("compare loading pill must not appear before 200ms, texts=%v", tt.Texts())
			}

			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			if !tt.HasText(want) {
				t.Fatalf("expected compare loading pill %q after 200ms, texts=%v", want, tt.Texts())
			}
			if r, ok := tt.Find(want); ok {
				cx := r.X + r.W*0.5
				if cx <= 640 {
					t.Fatalf("expected slot B loading pill in right half, got rect=%+v", r)
				}
			}

			close(releaseB)
			waitCompareReady(t, st, app.CompareSlotB)
			tt.Frame()
			if uiApp.thumbStore.IsCloudThumb(pB) {
				t.Fatal("expected compare stage Seed to replace cloud thumbnail even with filmstrip hidden")
			}
			if got := uiApp.thumbStore.Image(pB); got != localB.Thumb {
				t.Fatal("expected ThumbStore to contain the hydrated local thumbnail for slot B")
			}
			tt.Advance(250 * time.Millisecond)
			tt.Frame()
			if tt.HasText(want) {
				t.Fatalf("compare loading pill should disappear after slot B ready, texts=%v", tt.Texts())
			}
			if got := uiApp.LastFrameAcrylicCount(); got != 0 {
				t.Fatalf("settled Compare expected 0 acrylic surfaces, got %d", got)
			}
		})
	}
}

// TestCompareDelayedLoadingPillClearsFilmstripAndResetsOnExit 验证双图对比开启胶片条时
// 加载状态胶囊位于胶片条上方无遮挡，且退出并重新进入对比后会重置加载计时。
func TestCompareDelayedLoadingPillClearsFilmstripAndResetsOnExit(t *testing.T) {
	layouts := []struct {
		name   string
		layout app.CompareLayout
	}{
		{"side-by-side", app.CompareSideBySide},
		{"split", app.CompareSplit},
	}
	for _, tc := range layouts {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			pA := filepath.Join(dir, "00_a.png")
			pB := filepath.Join(dir, "01_b_cloud.png")
			writeTestPNG(t, pA, 200, 160, color.RGBA{G: 180, A: 255})
			writeTestPNG(t, pB, 200, 160, color.RGBA{B: 180, A: 255})
			localA := decoder.AssetFromImage(pA, decoder.FormatPNG, "PNG", 0, solidFilmstripImage(color.NRGBA{G: 255, A: 255}))
			localB := decoder.AssetFromImage(pB, decoder.FormatPNG, "PNG", 0, solidFilmstripImage(color.NRGBA{B: 255, A: 255}))

			releaseB := make(chan struct{})
			st := app.NewState(&fakeHost{})
			st.Lang = i18n.LangZH
			st.ThemeMode = app.ThemeDark
			st.Settings.ShowFilmstrip = true
			st.Cache = cache.NewRingCache(1, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
				if path == pB {
					select {
					case <-releaseB:
						return localB, nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return localA, nil
			}, func(string) {})
			t.Cleanup(func() {
				close(releaseB)
				st.Cache.Clear()
			})

			if !st.OpenPaths([]string{pA, pB}) {
				t.Fatal("failed to open compare fixtures")
			}
			waitReady(t, st)
			if !st.EnterCompare() {
				t.Fatal("EnterCompare failed")
			}
			st.Compare.Layout = tc.layout

			uiApp := NewAppUI(st)
			t.Cleanup(uiApp.thumbStore.Clear)
			uiApp.thumbStore.SkipBackground = func(string) bool { return true }
			uiApp.thumbStore.CloudThumbnail = func(context.Context, string, int) (*image.NRGBA, error) {
				return solidCloudThumb(color.NRGBA{R: 255, A: 255}), nil
			}
			uiApp.thumbStore.Bitmap(pB)
			waitCloudThumbReady(t, uiApp, pB)

			want := uiApp.tr().DownloadingCloudImage
			tt := myui.NewTester(uiApp.View, 1280, 800)
			tt.SetDark(true)
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			tt.Frame()

			pillRect, okPill := tt.Find(want)
			if !okPill {
				t.Fatalf("expected compare loading pill %q with filmstrip enabled, texts=%v", want, tt.Texts())
			}
			thumbRect, okThumb := tt.Find("Thumb 1")
			if !okThumb {
				t.Fatalf("expected filmstrip Thumb 1 to be visible, texts=%v", tt.Texts())
			}
			if pillRect.Y+pillRect.H >= thumbRect.Y {
				t.Fatalf("loading pill overlaps filmstrip: pill=%+v thumb=%+v", pillRect, thumbRect)
			}

			// 退出对比回到单图舞台再重新进入：加载计时应已清零，t=0 不得立即闪出胶囊。
			st.ExitCompare(false)
			tt.Frame()
			if !st.EnterCompare() {
				t.Fatal("re-EnterCompare failed")
			}
			st.Compare.Layout = tc.layout
			tt.Frame()
			if tt.HasText(want) {
				t.Fatalf("compare loading pill flashed immediately after re-entering compare, texts=%v", tt.Texts())
			}
		})
	}
}
