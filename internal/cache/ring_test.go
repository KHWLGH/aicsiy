package cache

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aicsiy/internal/archive"
	"aicsiy/internal/decoder"
)

func TestRingCachePrefetchAndEviction(t *testing.T) {
	var readyCount atomic.Int32
	doneCh := make(chan string, 16)

	mockDecode := func(ctx context.Context, path string) (*decoder.Asset, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Millisecond):
			return &decoder.Asset{Path: path, Width: 100, Height: 100}, nil
		}
	}

	rc := NewRingCache(2, 2, mockDecode, func(path string) {
		readyCount.Add(1)
		doneCh <- path
	})

	window1 := []string{"img2.png", "img3.png", "img1.png", "img4.png", "img0.png"}
	rc.SyncWindow(window1)

	for i := 0; i < 5; i++ {
		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("Timed out waiting for prefetch %d/5", i+1)
		}
	}

	if rc.Len() != 5 {
		t.Fatalf("Len() = %d, want 5", rc.Len())
	}
	if st, asset, err := rc.Get("img2.png"); st != StateReady || asset == nil || err != nil {
		t.Fatalf("Get(img2.png) = (%v, %v, %v), want ready", st, asset, err)
	}

	// Slide window forward to [img5..img9]: old entries must be evicted cleanly.
	window2 := []string{"img7.png", "img8.png", "img6.png", "img9.png", "img5.png"}
	rc.SyncWindow(window2)

	if st, _, _ := rc.Get("img0.png"); st != StateEmpty {
		t.Fatalf("Expected img0.png evicted, got state=%v", st)
	}
	rc.DrainEvicted()

	for i := 0; i < 5; i++ {
		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("Timed out waiting for second window prefetch %d/5", i+1)
		}
	}
	if rc.Len() != 5 {
		t.Fatalf("Len() after slide = %d, want 5", rc.Len())
	}
}

func TestProgressiveRAWOpen(t *testing.T) {
	preview, full := &decoder.Asset{PreviewOnly: true, Width: 852}, &decoder.Asset{Width: 4032}
	release := make(chan struct{})
	events := make(chan string, 4)
	rc := NewRingCache(0, 1, func(ctx context.Context, _ string) (*decoder.Asset, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return full, nil
		}
	}, func(p string) { events <- p }, func(context.Context, string) (*decoder.Asset, error) { return preview, nil })

	rc.SyncWindow([]string{"photo.dng"})
	wait := func() {
		t.Helper()
		select {
		case <-events:
		case <-time.After(time.Second):
			t.Fatal("timeout waiting for image")
		}
	}
	wait()
	if st, img, _ := rc.Get("photo.dng"); st != StateLoading || img != preview {
		t.Fatal("first frame not available while developing")
	}
	close(release)
	wait()
	if st, img, _ := rc.Get("photo.dng"); st != StateReady || img != full {
		t.Fatal("final full-sensor image not published")
	}
}

func TestRingCacheSkipBackgroundCloudPlaceholders(t *testing.T) {
	decoded := make(chan string, 8)
	rc := NewRingCache(2, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
		decoded <- path
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, nil)
	rc.SkipBackground = func(path string) bool {
		return path == "cloud_next.png"
	}

	// SyncWindow with cloud_next.png as a background neighbor: must NOT trigger download/decode.
	rc.SyncWindow([]string{"local.png", "cloud_next.png", "local_next.png"})
	got := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case p := <-decoded:
			got[p] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for local decodes, got=%v", got)
		}
	}
	select {
	case unexpected := <-decoded:
		t.Fatalf("background cloud placeholder should have been skipped, but decoded %q", unexpected)
	case <-time.After(80 * time.Millisecond):
	}
	if !got["local.png"] || !got["local_next.png"] {
		t.Fatalf("expected local.png and local_next.png decoded, got=%v", got)
	}

	// Explicitly navigating to cloud_next.png (index 0 primary slot) MUST still decode it.
	rc.SyncWindow([]string{"cloud_next.png", "local.png"})
	select {
	case p := <-decoded:
		if p != "cloud_next.png" {
			t.Fatalf("expected primary cloud_next.png to decode, got %q", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for primary cloud placeholder decode")
	}
}

func TestRingCacheByteBudgetAndPrimaryThrottle(t *testing.T) {
	// 1. Byte budget evicts lowest-priority neighbors while always retaining primary slot [0].
	done := make(chan string, 8)
	rc := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		// 1000x1000 * 4 = 4MB per asset
		return &decoder.Asset{Path: path, Width: 1000, Height: 1000}, nil
	}, func(p string) { done <- p })
	rc.SetMaxBytes(9 << 20) // Budget fits at most 2 assets (~8MB)

	rc.SyncWindow([]string{"a0.png", "a1.png", "a2.png", "a3.png"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st0, _, _ := rc.Get("a0.png"); st0 == StateReady {
			if st1, _, _ := rc.Get("a1.png"); st1 == StateReady {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(60 * time.Millisecond)
	if rc.TotalBytes() > 9<<20 {
		t.Fatalf("RingCache exceeded 9MB byte budget: %d bytes", rc.TotalBytes())
	}
	if st0, _, _ := rc.Get("a0.png"); st0 != StateReady {
		t.Fatalf("primary a0.png must stay cached under byte budget, got state=%v", st0)
	}

	// 2. Rapid primary scrubbing must be bounded to cap(rc2.primarySem) concurrent primary decodes.
	var active, peak atomic.Int32
	rc2 := NewRingCache(0, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		cur := active.Add(1)
		for {
			old := peak.Load()
			if cur <= old || peak.CompareAndSwap(old, cur) {
				break
			}
		}
		defer active.Add(-1)
		time.Sleep(30 * time.Millisecond)
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, nil)
	for i := 0; i < 16; i++ {
		rc2.SyncWindow([]string{fmt.Sprintf("scrub_%d.png", i)})
	}
	time.Sleep(150 * time.Millisecond)
	if p := int(peak.Load()); p > cap(rc2.primarySem) {
		t.Fatalf("expected bounded primary scrubbing concurrency <= %d, got peak=%d", cap(rc2.primarySem), p)
	}
}

func TestThumbStoreLRUAndCloudPlaceholderRecovery(t *testing.T) {
	ts := NewThumbStore(12, nil)
	mk := func() *image.NRGBA { return image.NewNRGBA(image.Rect(0, 0, 8, 8)) }
	for i := 0; i < 12; i++ {
		ts.Seed(fmt.Sprintf("t%02d.png", i), mk())
	}
	// Touch t00 so it moves to MRU tail; inserting t12 must evict t01 (LRU), NOT t00!
	if ts.Image("t00.png") == nil {
		t.Fatal("expected t00.png in ThumbStore")
	}
	ts.Seed("t12.png", mk())
	if ts.Image("t00.png") == nil {
		t.Fatal("LRU touch should have preserved hot entry t00.png")
	}
	if ts.Image("t01.png") != nil {
		t.Fatal("expected cold LRU entry t01.png to be evicted")
	}

	// Cloud placeholder TTL recovery: once SkipBackground flips false after cooldown, Bitmap re-attempts!
	var isCloud atomic.Bool
	isCloud.Store(true)
	ts2 := NewThumbStore(12, nil)
	ts2.SkipBackground = func(string) bool { return isCloud.Load() }
	if bmp := ts2.Bitmap("cloud.png"); bmp != nil {
		t.Fatal("expected nil for cloud placeholder")
	}
	waitUntil := time.Now().Add(time.Second)
	for time.Now().Before(waitUntil) {
		ts2.mu.Lock()
		ent := ts2.entries["cloud.png"]
		ready := ent != nil && !ent.cloudSkippedAt.IsZero() && !ent.loading
		ts2.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	ts2.mu.Lock()
	if ent := ts2.entries["cloud.png"]; ent == nil || ent.cloudSkippedAt.IsZero() {
		ts2.mu.Unlock()
		t.Fatalf("expected async cloud placeholder mark, got %+v", ent)
	} else {
		ent.cloudSkippedAt = time.Now().Add(-cloudSkipRecheckInterval - time.Second)
	}
	ts2.mu.Unlock()
	isCloud.Store(false)
	_ = ts2.Bitmap("cloud.png")
	ts2.mu.RLock()
	ent := ts2.entries["cloud.png"]
	ts2.mu.RUnlock()
	if ent == nil || (!ent.loading && !ent.failed && ent.bmp == nil) {
		t.Fatalf("expected hydrated cloud file to leave placeholder state and start decoding, got %+v", ent)
	}
}

func TestThumbStoreCloudThumbnailFallbackAndUpgrade(t *testing.T) {
	mkSolid := func(r, g, b uint8) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, 8, 8))
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				im.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
			}
		}
		return im
	}
	var updates atomic.Int32
	var gotMaxSide atomic.Int32
	ts := NewThumbStore(12, func() { updates.Add(1) })
	defer ts.Clear()

	// 完全占满本地解码工作槽：云端回退不得等待本地解码队列，否则此处会超时卡死。
	ts.mu.Lock()
	ts.activeWorkers = ts.maxWorkers
	ts.mu.Unlock()
	defer func() {
		ts.mu.Lock()
		ts.activeWorkers = 0
		ts.mu.Unlock()
	}()

	path := "cloud_placeholder.jpg"
	ts.SkipBackground = func(p string) bool { return p == path }
	ts.CloudThumbnail = func(ctx context.Context, p string, maxSide int) (*image.NRGBA, error) {
		gotMaxSide.Store(int32(maxSide))
		return mkSolid(255, 0, 0), nil
	}

	if bmp := ts.Bitmap(path); bmp != nil {
		t.Fatal("云端回退尚在进行时应返回 nil 位图")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ts.IsCloudThumb(path) && ts.PeekBitmap(path) != nil && updates.Load() > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !ts.IsCloudThumb(path) || ts.PeekBitmap(path) == nil {
		t.Fatalf("云端缩略图回退未生效: isCloud=%v bmpNil=%v", ts.IsCloudThumb(path), ts.PeekBitmap(path) == nil)
	}
	if updates.Load() == 0 {
		t.Fatal("云端缩略图回退完成后应触发 onUpdate")
	}
	if side := gotMaxSide.Load(); side != 128 {
		t.Fatalf("CloudThumbnail maxSide = %d, want 128", side)
	}
	img := ts.Image(path)
	if img == nil || img.NRGBAAt(0, 0).R != 255 || img.NRGBAAt(0, 0).G != 0 || img.NRGBAAt(0, 0).B != 0 {
		t.Fatalf("云端缩略图颜色不符 (期望红): %+v", img)
	}

	// Seed 本地高清图应无缝升级云端缩略图并翻转 IsCloudThumb。
	local := mkSolid(0, 255, 0)
	ts.Seed(path, local)
	if ts.IsCloudThumb(path) {
		t.Fatal("Seed 后 IsCloudThumb 应翻转为 false")
	}
	img = ts.Image(path)
	if img == nil || img.NRGBAAt(0, 0).G != 255 || img.NRGBAAt(0, 0).R != 0 || img.NRGBAAt(0, 0).B != 0 {
		t.Fatalf("Seed 后应反映本地高清颜色 (期望绿), got %+v", img)
	}

	// 已存在本地高清图时再次 Seed 必须保持 no-op（不采用新位图）。
	ts.Seed(path, mkSolid(0, 0, 255))
	img = ts.Image(path)
	if img == nil || img.NRGBAAt(0, 0).G != 255 || img.NRGBAAt(0, 0).B != 0 {
		t.Fatalf("重复 Seed 不应覆盖本地高清图 (期望仍为绿), got %+v", img)
	}
}

func TestThumbStoreCloudThumbnailFailureFallsBackToTTL(t *testing.T) {
	mkSolid := func(r uint8) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, 8, 8))
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				im.SetNRGBA(x, y, color.NRGBA{R: r, G: r, B: r, A: 255})
			}
		}
		return im
	}
	errPath := "cloud_err.jpg"
	nilPath := "cloud_nil.jpg"
	ts := NewThumbStore(12, nil)
	defer ts.Clear()
	ts.SkipBackground = func(p string) bool { return p == errPath || p == nilPath }

	var failErr atomic.Bool
	failErr.Store(true)
	var errCalls atomic.Int32
	ts.CloudThumbnail = func(ctx context.Context, p string, maxSide int) (*image.NRGBA, error) {
		if p == nilPath {
			return nil, nil
		}
		errCalls.Add(1)
		if failErr.Load() {
			return nil, errors.New("cloud offline")
		}
		return mkSolid(200), nil
	}

	waitCloudSkipped := func(p string) bool {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			ts.mu.RLock()
			ent := ts.entries[cachePathKey(p)]
			ready := ent != nil && !ent.cloudSkippedAt.IsZero() && !ent.loading
			ts.mu.RUnlock()
			if ready {
				return true
			}
			time.Sleep(5 * time.Millisecond)
		}
		return false
	}

	// 1. CloudThumbnail 返回错误：记录 cloudSkippedAt / failed=false / 非云端缩略图。
	_ = ts.Bitmap(errPath)
	if !waitCloudSkipped(errPath) {
		t.Fatal("CloudThumbnail 返回错误后应记录 cloudSkippedAt 并结束 loading")
	}
	if ts.Failed(errPath) {
		t.Fatal("云端回退失败不应置 failed=true（需保留 TTL 重试能力）")
	}
	if ts.IsCloudThumb(errPath) {
		t.Fatal("云端回退失败时 IsCloudThumb 应为 false")
	}
	if errCalls.Load() != 1 {
		t.Fatalf("首次应调用 CloudThumbnail 1 次, got %d", errCalls.Load())
	}

	// 冷却期内 TTL 未过：Bitmap 返回 nil 且不重新发起云端请求。
	_ = ts.Bitmap(errPath)
	time.Sleep(30 * time.Millisecond)
	if errCalls.Load() != 1 {
		t.Fatalf("TTL 冷却期内不应重试 CloudThumbnail, calls=%d", errCalls.Load())
	}

	// 冷却期过期且云端恢复：重新尝试并成功落为云端缩略图。
	ts.mu.Lock()
	ts.entries[cachePathKey(errPath)].cloudSkippedAt = time.Now().Add(-cloudSkipRecheckInterval - time.Second)
	ts.mu.Unlock()
	failErr.Store(false)
	_ = ts.Bitmap(errPath)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ts.IsCloudThumb(errPath) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !ts.IsCloudThumb(errPath) {
		t.Fatal("TTL 冷却过期后应重新尝试并成功获取云端缩略图")
	}
	if errCalls.Load() < 2 {
		t.Fatalf("TTL 过期后应再次调用 CloudThumbnail, calls=%d", errCalls.Load())
	}

	// 2. CloudThumbnail 返回 (nil, nil)：同样走 TTL 冷却分支且不标记 failed。
	_ = ts.Bitmap(nilPath)
	if !waitCloudSkipped(nilPath) {
		t.Fatal("CloudThumbnail 返回 (nil,nil) 后应记录 cloudSkippedAt 并结束 loading")
	}
	if ts.Failed(nilPath) || ts.IsCloudThumb(nilPath) {
		t.Fatalf("(nil,nil) 时 Failed=%v IsCloudThumb=%v, 均应为 false", ts.Failed(nilPath), ts.IsCloudThumb(nilPath))
	}
}

func TestThumbStoreSeedCancelsInFlightCloudThumbnail(t *testing.T) {
	mkSolid := func(r, g, b uint8) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, 8, 8))
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				im.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
			}
		}
		return im
	}
	path := "cloud_inflight.jpg"
	started := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	returned := make(chan struct{})
	ts := NewThumbStore(12, nil)
	defer ts.Clear()
	ts.SkipBackground = func(p string) bool { return p == path }
	ts.CloudThumbnail = func(ctx context.Context, p string, maxSide int) (*image.NRGBA, error) {
		close(started)
		go func() {
			<-ctx.Done()
			close(canceled)
		}()
		<-release
		defer close(returned)
		return mkSolid(255, 0, 0), nil
	}

	_ = ts.Bitmap(path)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("超时等待 CloudThumbnail 启动")
	}

	// 云端请求进行中注入本地 Seed：应取消云端请求的 ctx。
	local := mkSolid(0, 255, 0)
	ts.Seed(path, local)
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("Seed 未取消进行中的云端缩略图请求")
	}

	// 放行云端回调返回不同的红色图像：绝不可覆盖本地 Seed 的绿色图像。
	close(release)
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("超时等待 CloudThumbnail 返回")
	}
	time.Sleep(80 * time.Millisecond)

	if ts.IsCloudThumb(path) {
		t.Fatal("本地 Seed 后 IsCloudThumb 应保持 false")
	}
	img := ts.Image(path)
	if img == nil || img.NRGBAAt(0, 0).G != 255 || img.NRGBAAt(0, 0).R != 0 || img.NRGBAAt(0, 0).B != 0 {
		t.Fatalf("本地 Seed 图像被云端返回覆盖 (期望绿), got %+v", img)
	}
}

func TestRingCacheInvalidateSDRPreservesHDR(t *testing.T) {
	rc := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		a := &decoder.Asset{Path: path, Width: 32, Height: 32}
		if path == "hdr.avif" {
			a.CICPTransfer = 16
		}
		return a, nil
	}, nil)
	rc.SyncWindow([]string{"hdr.avif", "sdr.jpg"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s0, _, _ := rc.Get("hdr.avif")
		s1, _, _ := rc.Get("sdr.jpg")
		if s0 == StateReady && s1 == StateReady {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	rc.InvalidateSDR()
	if s0, _, _ := rc.Get("hdr.avif"); s0 != StateReady {
		t.Fatalf("InvalidateSDR must preserve cached HDR asset, got state=%v", s0)
	}
	if s1, _, _ := rc.Get("sdr.jpg"); s1 != StateEmpty {
		t.Fatalf("InvalidateSDR must evict cached SDR asset, got state=%v", s1)
	}
}

func TestRingCacheReplaceAssetMissingCancelAndBudget(t *testing.T) {
	// 1. ReplaceAsset on missing key must close asset cleanly and NOT fire onReady.
	var notifyCount atomic.Int32
	rc := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, func(_ string) {
		notifyCount.Add(1)
	})
	orphan := &decoder.Asset{Path: "missing.tif", Width: 64, Height: 64, PageDatas: [][]byte{{1, 2, 3}}}
	rc.ReplaceAsset("missing.tif", orphan)
	if notifyCount.Load() != 0 {
		t.Fatalf("ReplaceAsset on missing key spuriously fired onReady %d times", notifyCount.Load())
	}
	if !orphan.IsClosed() {
		t.Fatal("ReplaceAsset on missing key leaked asset instead of closing it")
	}

	// 2. ReplaceAsset while StateLoading must cancel in-flight decode and prevent stale overwrite.
	decodeStarted := make(chan struct{}, 1)
	decodeCanceled := make(chan struct{}, 1)
	releaseDecode := make(chan struct{})
	rc2 := NewRingCache(0, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		decodeStarted <- struct{}{}
		select {
		case <-ctx.Done():
			decodeCanceled <- struct{}{}
			return nil, ctx.Err()
		case <-releaseDecode:
			return &decoder.Asset{Path: path, Width: 100, Height: 100, PageIndex: 0}, nil
		}
	}, nil)
	rc2.SyncWindow([]string{"multi.tif"})
	<-decodeStarted
	page1 := &decoder.Asset{Path: "multi.tif", Width: 100, Height: 100, PageIndex: 1}
	rc2.ReplaceAsset("multi.tif", page1)
	select {
	case <-decodeCanceled:
	case <-time.After(time.Second):
		t.Fatal("ReplaceAsset on StateLoading did not cancel in-flight decode")
	}
	close(releaseDecode)
	if st, ast, _ := rc2.Get("multi.tif"); st != StateReady || ast != page1 {
		t.Fatalf("expected replaced page1 to remain active, got state=%v asset=%v", st, ast)
	}

	// 3. ReplaceAsset enforces maxBytes budget.
	rc3 := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		return &decoder.Asset{Path: path, Width: 500, Height: 500}, nil // 1MB each
	}, nil)
	rc3.SetMaxBytes(5 << 20)
	rc3.SyncWindow([]string{"p0.tif", "p1.tif"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s0, _, _ := rc3.Get("p0.tif")
		s1, _, _ := rc3.Get("p1.tif")
		if s0 == StateReady && s1 == StateReady {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	hugePage := &decoder.Asset{Path: "p0.tif", Width: 1200, Height: 1200} // ~5.76MB > 5MB budget
	rc3.ReplaceAsset("p0.tif", hugePage)
	if s1, _, _ := rc3.Get("p1.tif"); s1 != StateEmpty {
		t.Fatalf("ReplaceAsset should have enforced byte budget and evicted neighbor p1.tif, got state=%v", s1)
	}
}

func TestRingCacheWindowsCaseInsensitiveKeys(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("case-insensitive path keys apply on Windows")
	}
	var decodeCount atomic.Int32
	done := make(chan string, 4)
	rc := NewRingCache(2, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
		decodeCount.Add(1)
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, func(p string) {
		done <- p
	})

	// OpenPathsFast starts with lowercase path; NTFS directory hydration returns uppercase basename.
	rc.SyncWindow([]string{`C:\Photos\img_01.jpg`})
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial decode")
	}
	rc.SyncWindow([]string{`C:\Photos\IMG_01.JPG`, `C:\Photos\IMG_02.JPG`})
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for neighbor decode")
	}
	time.Sleep(30 * time.Millisecond)
	if got := decodeCount.Load(); got != 2 {
		t.Fatalf("expected exactly 2 decodes (primary NOT evicted on casing change), got %d", got)
	}
	if st, ast, _ := rc.Get(`c:\photos\img_01.jpg`); st != StateReady || ast == nil {
		t.Fatalf("expected case-insensitive Get hit, got state=%v ast=%v", st, ast)
	}
	rc.Invalidate(`C:\PHOTOS\IMG_01.JPG`)
	if st, _, _ := rc.Get(`C:\Photos\img_01.jpg`); st != StateEmpty {
		t.Fatalf("expected case-insensitive Invalidate to evict entry, got state=%v", st)
	}
}

func TestRingCacheNoOversizedNeighborThrashAndImmediateCancelClose(t *testing.T) {
	// 1. Oversized neighbor exceeding budget must NOT fire onReady and must NOT re-decode on repeated SyncWindow.
	var mu sync.Mutex
	counts := map[string]int{}
	readyPaths := map[string]int{}
	rc := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		mu.Lock()
		counts[path]++
		mu.Unlock()
		// 1500x1000 * 4 = 6MB each; with 9MB budget, primary (6MB) + neighbor (6MB) = 12MB > 9MB!
		return &decoder.Asset{Path: path, Width: 1500, Height: 1000}, nil
	}, func(p string) {
		mu.Lock()
		readyPaths[p]++
		mu.Unlock()
	})
	rc.SetMaxBytes(9 << 20)
	rc.SyncWindow([]string{"big0.png", "big1.png"})
	time.Sleep(80 * time.Millisecond)

	mu.Lock()
	if readyPaths["big1.png"] != 0 {
		mu.Unlock()
		t.Fatalf("onReady should not fire for immediately budget-evicted neighbor big1.png (got %d)", readyPaths["big1.png"])
	}
	firstCount := counts["big1.png"]
	mu.Unlock()

	// Calling SyncWindow again with the same primary MUST NOT thrash re-decoding big1.png!
	rc.SyncWindow([]string{"big0.png", "big1.png"})
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	secondCount := counts["big1.png"]
	mu.Unlock()
	if secondCount != firstCount {
		t.Fatalf("oversized neighbor big1.png thrashed: decode count rose %d -> %d", firstCount, secondCount)
	}

	// Navigating directly to big1.png as primary MUST decode it cleanly.
	rc.SyncWindow([]string{"big1.png", "big0.png"})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if st, _, _ := rc.Get("big1.png"); st == StateReady {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st, _, _ := rc.Get("big1.png"); st != StateReady {
		t.Fatalf("navigating to previously budget-skipped big1.png failed to decode as primary, got state=%v", st)
	}

	// 2. Cancelled non-Player decode finishing after eviction closes asset immediately instead of pinning rc.evicted.
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	returnedAsset := &decoder.Asset{Path: "canceled.png", Width: 64, Height: 64, PageDatas: [][]byte{{9, 8, 7}}}
	rc2 := NewRingCache(0, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		started <- struct{}{}
		<-release
		return returnedAsset, nil
	}, nil)
	rc2.SyncWindow([]string{"canceled.png"})
	<-started
	rc2.Clear() // cancels in-flight decode
	close(release)
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if returnedAsset.IsClosed() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !returnedAsset.IsClosed() {
		t.Fatal("cancelled non-Player asset was not closed immediately off UI thread")
	}
	rc2.mu.Lock()
	evictedLen := len(rc2.evicted)
	rc2.mu.Unlock()
	if evictedLen != 0 {
		t.Fatalf("cancelled non-Player asset pinned in rc.evicted (len=%d)", evictedLen)
	}
}

func TestMetaStorePrioritizesLatestActivePath(t *testing.T) {
	updates := make(chan struct{}, 64)
	ms := NewMetaStore(func() {
		select {
		case updates <- struct{}{}:
		default:
		}
	})
	mkThumb := func(r uint8) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, 32, 32))
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				im.SetNRGBA(x, y, color.NRGBA{R: r, G: 40, B: 60, A: 255})
			}
		}
		return im
	}

	// Simulate rapid scrubbing across 60 photos: latest path #59 must finish promptly without 60-job FIFO backlog.
	lastPath := fmt.Sprintf("nonexistent-scrub-%03d.png", 59)
	for i := 0; i < 60; i++ {
		p := fmt.Sprintf("nonexistent-scrub-%03d.png", i)
		ms.Get(p, mkThumb(uint8(50+i*3)))
	}

	deadline := time.Now().Add(2 * time.Second)
	var got MetaRecord
	for time.Now().Before(deadline) {
		got = ms.Get(lastPath, nil)
		if got.Hist.Valid && len(got.Swatches) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !got.Hist.Valid || len(got.Swatches) == 0 {
		t.Fatalf("latest active path %q did not complete promptly: %+v", lastPath, got)
	}

	// Revisiting an earlier superseded path must cleanly recompute its palette/histogram on demand.
	revisitPath := "nonexistent-scrub-010.png"
	ms.Get(revisitPath, mkThumb(220))
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got = ms.Get(revisitPath, nil)
		if got.Hist.Valid && len(got.Swatches) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !got.Hist.Valid || len(got.Swatches) == 0 {
		t.Fatalf("revisited superseded path %q failed to compute: %+v", revisitPath, got)
	}
}

func TestRenameReadyReplacesStaleEntry(t *testing.T) {
	rc := NewRingCache(2, 1, func(_ context.Context, path string) (*decoder.Asset, error) {
		if path == "old.png" {
			return &decoder.Asset{Path: path, Width: 100, Height: 60}, nil
		}
		return nil, context.DeadlineExceeded
	}, nil)
	rc.SyncWindow([]string{"old.png", "target.png"})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		st1, _, _ := rc.Get("old.png")
		st2, _, _ := rc.Get("target.png")
		if st1 == StateReady && st2 == StateError {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	rc.RenameReady("old.png", "target.png")
	st, ast, err := rc.Get("target.png")
	if st != StateReady || ast == nil || ast.Width != 100 || err != nil {
		t.Fatalf("RenameReady failed to replace stale/error target entry: st=%v ast=%v err=%v", st, ast, err)
	}
	if stOld, _, _ := rc.Get("old.png"); stOld != StateEmpty {
		t.Fatalf("expected old.png removed after RenameReady, got %v", stOld)
	}
}

func TestRingCacheDefaultsInFlightCapGateAndSkipNoHOLBlock(t *testing.T) {
	if DefaultMaxCacheBytes != 192<<20 {
		t.Fatalf("DefaultMaxCacheBytes = %d, want %d (192 MiB)", DefaultMaxCacheBytes, 192<<20)
	}

	// 1. In-flight byte reservation prevents 2 concurrent neighbor workers from stampeding past maxBytes.
	var decodedCount atomic.Int32
	var activeNeighbors atomic.Int32
	var peakNeighbors atomic.Int32
	rc := NewRingCache(2, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
		decodedCount.Add(1)
		if path != "p0.png" {
			cur := activeNeighbors.Add(1)
			for {
				old := peakNeighbors.Load()
				if cur <= old || peakNeighbors.CompareAndSwap(old, cur) {
					break
				}
			}
			defer activeNeighbors.Add(-1)
			time.Sleep(25 * time.Millisecond)
		}
		// 1000x1000 * 4 = 4 MiB each
		return &decoder.Asset{Path: path, Width: 1000, Height: 1000}, nil
	}, nil)
	if cap(rc.primarySem) != 2 {
		t.Fatalf("primarySem cap = %d, want 2", cap(rc.primarySem))
	}
	rc.SetMaxBytes(9 << 20) // Fits primary (4 MiB) + at most 1 neighbor (4 MiB) = 8 MiB
	rc.SyncWindow([]string{"p0.png", "p1.png", "p2.png", "p3.png"})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s0, _, _ := rc.Get("p0.png")
		s1, _, _ := rc.Get("p1.png")
		if s0 == StateReady && s1 == StateReady {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(60 * time.Millisecond)
	if peak := peakNeighbors.Load(); peak > 1 {
		t.Fatalf("in-flight byte reservation allowed %d concurrent neighbors (stampede past 9 MiB cap)", peak)
	}
	if got := decodedCount.Load(); got != 2 {
		t.Fatalf("expected only p0 + p1 decoded under 9 MiB budget, got %d decodes", got)
	}
	if rc.InFlightBytes() != 0 {
		t.Fatalf("InFlightBytes leaked after completion: %d", rc.InFlightBytes())
	}

	// 2. SkipBackground slow stat on neighbor +1 must NOT head-of-line block local neighbor +2.
	local2Done := make(chan struct{}, 1)
	slowCloudRelease := make(chan struct{})
	defer close(slowCloudRelease)
	rc2 := NewRingCache(2, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, func(path string) {
		if path == "local2.png" {
			select {
			case local2Done <- struct{}{}:
			default:
			}
		}
	})
	rc2.SkipBackground = func(path string) bool {
		if path == "slow_cloud.png" {
			<-slowCloudRelease
			return true
		}
		return false
	}
	rc2.SyncWindow([]string{"primary.png", "slow_cloud.png", "local2.png"})
	select {
	case <-local2Done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("slow SkipBackground on neighbor +1 head-of-line blocked local neighbor +2")
	}

	// 3. Live primaryLoading gate: existing neighbor yields when a new uncached primary becomes active.
	releaseNewPrimary := make(chan struct{})
	newPrimaryEntered := make(chan struct{}, 1)
	neighborDecoded := atomic.Bool{}
	rc3 := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		switch path {
		case "new_primary.png":
			select {
			case newPrimaryEntered <- struct{}{}:
			default:
			}
			<-releaseNewPrimary
		case "keep_neighbor.png":
			neighborDecoded.Store(true)
		}
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, nil)
	// First hold old_primary so keep_neighbor queues behind it.
	holdOld := make(chan struct{})
	rc3.decode = func(ctx context.Context, path string) (*decoder.Asset, error) {
		switch path {
		case "old_primary.png":
			select {
			case <-holdOld:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		case "new_primary.png":
			select {
			case newPrimaryEntered <- struct{}{}:
			default:
			}
			<-releaseNewPrimary
		case "keep_neighbor.png":
			neighborDecoded.Store(true)
		}
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}
	rc3.SyncWindow([]string{"old_primary.png", "keep_neighbor.png"})
	time.Sleep(15 * time.Millisecond)
	// Switch to new_primary while retaining keep_neighbor (existing entry!).
	rc3.SyncWindow([]string{"new_primary.png", "keep_neighbor.png"})
	close(holdOld)
	select {
	case <-newPrimaryEntered:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for new_primary to start")
	}
	time.Sleep(30 * time.Millisecond)
	if neighborDecoded.Load() {
		t.Fatal("existing neighbor decoded while new_primary was still loading")
	}
	close(releaseNewPrimary)
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if st, _, _ := rc3.Get("keep_neighbor.png"); st == StateReady {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !neighborDecoded.Load() {
		t.Fatal("neighbor failed to resume after new_primary completed")
	}
}

func TestRingCacheTrimTo(t *testing.T) {
	var decodes atomic.Int32
	rc := NewRingCache(2, 2, func(_ context.Context, path string) (*decoder.Asset, error) {
		decodes.Add(1)
		return &decoder.Asset{Path: path, Width: 64, Height: 64}, nil
	}, nil)
	rc.SyncWindow([]string{"a.png", "b.png", "c.png", "d.png"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if rc.Len() == 4 {
			allReady := true
			for _, p := range []string{"a.png", "b.png", "c.png", "d.png"} {
				if st, _, _ := rc.Get(p); st != StateReady {
					allReady = false
					break
				}
			}
			if allReady {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	rc.TrimTo("a.png")
	rc.DrainEvicted()
	if rc.Len() != 1 {
		t.Fatalf("Len() after TrimTo(a.png) = %d, want 1", rc.Len())
	}
	if st, _, _ := rc.Get("a.png"); st != StateReady {
		t.Fatalf("expected a.png kept, got state=%v", st)
	}
	for _, evicted := range []string{"b.png", "c.png", "d.png"} {
		if st, _, _ := rc.Get(evicted); st != StateEmpty {
			t.Fatalf("expected %s evicted by TrimTo, got state=%v", evicted, st)
		}
	}
	beforeDecodes := decodes.Load()
	rc.TrimTo("uncached.png")
	time.Sleep(30 * time.Millisecond)
	if rc.Len() != 0 || decodes.Load() != beforeDecodes {
		t.Fatalf("TrimTo(uncached) should clear without decoding: len=%d decodes=%d->%d", rc.Len(), beforeDecodes, decodes.Load())
	}
}

func TestThumbStoreWorkerConversionHasAlphaAndCoalescing(t *testing.T) {
	dir := t.TempDir()
	writePNG := func(name string, col color.NRGBA) string {
		p := filepath.Join(dir, name)
		im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				im.SetNRGBA(x, y, col)
			}
		}
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, im); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
		return p
	}

	opaquePath := writePNG("opaque.png", color.NRGBA{R: 120, G: 200, B: 80, A: 255})
	alphaPath := writePNG("alpha.png", color.NRGBA{R: 120, G: 200, B: 80, A: 128})

	var updateCalls atomic.Int32
	ts := NewThumbStore(32, func() {
		updateCalls.Add(1)
	})
	defer ts.Clear()

	if _, ok := ts.HasAlpha(opaquePath); ok {
		t.Fatal("expected HasAlpha ok=false before load")
	}
	_ = ts.Bitmap(opaquePath)
	_ = ts.Bitmap(alphaPath)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ts.PeekBitmap(opaquePath) != nil && ts.PeekBitmap(alphaPath) != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if has, ok := ts.HasAlpha(opaquePath); !ok || has {
		t.Fatalf("HasAlpha(opaque) = (%v, %v), want (false, true)", has, ok)
	}
	if has, ok := ts.HasAlpha(alphaPath); !ok || !has {
		t.Fatalf("HasAlpha(alpha) = (%v, %v), want (true, true)", has, ok)
	}

	// Seed also populates HasAlpha and Bitmap immediately.
	seedAlpha := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	seedAlpha.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 64})
	ts.Seed("seeded.png", seedAlpha)
	if has, ok := ts.HasAlpha("seeded.png"); !ok || !has {
		t.Fatalf("HasAlpha(seeded) = (%v, %v), want (true, true)", has, ok)
	}
	if ts.PeekBitmap("seeded.png") == nil {
		t.Fatal("expected Seed to populate Bitmap immediately")
	}

	// Verify onUpdate coalescing throttles bursts into far fewer callbacks.
	var burstCalls atomic.Int32
	tsBurst := NewThumbStore(64, func() {
		burstCalls.Add(1)
	})
	defer tsBurst.Clear()
	tsBurst.notifyInterval = 40 * time.Millisecond
	for i := 0; i < 20; i++ {
		tsBurst.scheduleUpdate()
	}
	if got := burstCalls.Load(); got != 1 {
		t.Fatalf("expected immediate first notification + coalesced rest (1), got %d", got)
	}
	time.Sleep(80 * time.Millisecond)
	if got := burstCalls.Load(); got != 2 {
		t.Fatalf("expected exactly 2 total callbacks after 20 burst updates, got %d", got)
	}
}

func TestMetaStoreArchiveHeaderEXIFAndCancel(t *testing.T) {
	// Build a minimal JPEG with EXIF Make="Sony" in header followed by >512 KiB of padding.
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	rawJPG := jpgBuf.Bytes()

	// Minimal little-endian TIFF with IFD0 Make="Sony" (tag 0x010F, ASCII, 5 bytes at offset 26).
	var tiff bytes.Buffer
	tiff.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8)) // IFD0 offset
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1)) // 1 entry
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x010F))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))  // ASCII
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(5))  // "Sony\0"
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(26)) // value offset
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))  // next IFD
	tiff.WriteString("Sony\x00")

	app1 := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	segLen := len(app1) + 2
	var bigJPG bytes.Buffer
	bigJPG.Write(rawJPG[:2])
	bigJPG.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
	bigJPG.Write(app1)
	bigJPG.Write(rawJPG[2:])
	bigJPG.Write(bytes.Repeat([]byte{0x00}, 512<<10)) // > 256 KiB total payload

	zipPath := filepath.Join(t.TempDir(), "exif_test.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(bigJPG.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	sess, err := archive.DefaultManager.Open(context.Background(), zipPath, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.CloseSession(sess.ArchivePath)

	vp := archive.JoinVirtualPath(sess.ArchivePath, "photo.jpg")
	meta := ReadEXIFContext(context.Background(), vp)
	if !meta.HasEXIF || meta.Camera != "Sony" {
		t.Fatalf("ReadEXIFContext(archive header) failed: got %+v", meta)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	metaCanceled := ReadEXIFContext(canceledCtx, vp)
	if metaCanceled.HasEXIF {
		t.Fatalf("expected empty metadata on canceled context, got %+v", metaCanceled)
	}
}

func TestRingCacheFitProxyPrefetchDemoteAndUpgrade(t *testing.T) {
	dir := t.TempDir()
	writeJPG := func(name string, w, h int, r uint8) string {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := img.Pix[y*img.Stride : y*img.Stride+w*4]
			for x := 0; x < w; x++ {
				o := x * 4
				row[o+0], row[o+1], row[o+2], row[o+3] = r, uint8(x&255), uint8(y&255), 255
			}
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88}); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	p0 := writeJPG("p0.jpg", 3200, 2400, 200)
	p1 := writeJPG("p1.jpg", 3200, 2400, 120)

	var fullCount, fitCount atomic.Int32
	rc := NewRingCache(2, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
		fullCount.Add(1)
		return decoder.Decode(ctx, path)
	}, nil)
	rc.NeighborFitDecode = func(ctx context.Context, path string, maxSide int) (*decoder.Asset, error) {
		fitCount.Add(1)
		return decoder.DecodeFitProxy(ctx, path, maxSide)
	}
	rc.FitProxyMaxSide = func() int { return 1600 }
	defer rc.Clear()

	// 1. Open p0 (primary) with p1 (neighbor): p0 must be full-res, p1 must be FitProxy!
	rc.SyncWindow([]string{p0, p1})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s0, a0, _ := rc.Get(p0)
		s1, a1, _ := rc.Get(p1)
		if s0 == StateReady && a0 != nil && s1 == StateReady && a1 != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	s0, a0, _ := rc.Get(p0)
	s1, a1, _ := rc.Get(p1)
	if s0 != StateReady || a0 == nil || a0.IsFitProxy() {
		t.Fatalf("primary p0 should be full-res, got state=%v proxy=%v", s0, a0 != nil && a0.IsFitProxy())
	}
	if s1 != StateReady || a1 == nil || !a1.IsFitProxy() {
		t.Fatalf("neighbor p1 should be FitProxy, got state=%v proxy=%v", s1, a1 != nil && a1.IsFitProxy())
	}
	if fitCount.Load() < 1 {
		t.Fatalf("expected NeighborFitDecode called for neighbor, got %d", fitCount.Load())
	}

	// 2. Step forward to p1 (primary) with p0 behind (-1):
	//    - p0 must be immediately demoted to FitProxy (single-active L0!)
	//    - p1 must stay StateReady IMMEDIATELY (0ms Fit stepping!)
	//    - EnsureFullRes(p1) must promote p1 to full-res cleanly.
	rc.SyncWindow([]string{p1, p0})
	if st, ast, _ := rc.Get(p1); st != StateReady || ast == nil {
		t.Fatalf("stepping to prefetched FitProxy p1 must be StateReady immediately, got %v", st)
	}
	if _, ast0, _ := rc.Get(p0); ast0 == nil || !ast0.IsFitProxy() {
		t.Fatalf("former primary p0 moving to neighbor slot must be demoted to FitProxy")
	}
	rc.EnsureFullRes(p1)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ast1, _ := rc.Get(p1); ast1 != nil && !ast1.IsFitProxy() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ast1, _ := rc.Get(p1); ast1 == nil || ast1.IsFitProxy() {
		t.Fatal("EnsureFullRes failed to upgrade active FitProxy p1 to full resolution")
	}
	rc.DrainEvicted()
}

func TestThumbStoreSetMaxItems(t *testing.T) {
	ts := NewThumbStore(64, nil)
	defer ts.Clear()
	mk := func() *image.NRGBA { return image.NewNRGBA(image.Rect(0, 0, 8, 8)) }
	for i := 0; i < 40; i++ {
		ts.Seed(fmt.Sprintf("item_%02d.png", i), mk())
	}
	if ts.Len() != 40 {
		t.Fatalf("Len() = %d, want 40", ts.Len())
	}
	ts.SetMaxItems(16)
	if ts.Len() != 16 {
		t.Fatalf("Len() after shrink = %d, want 16", ts.Len())
	}
	if ts.Image("item_00.png") != nil {
		t.Fatal("expected oldest entry item_00.png evicted on SetMaxItems shrink")
	}
	if ts.Image("item_39.png") == nil {
		t.Fatal("expected newest entry item_39.png preserved on SetMaxItems shrink")
	}
}

func TestRingCachePinnedCompareSlotSurvivesBudgetAndUpgrades(t *testing.T) {
	dir := t.TempDir()
	mkJPG := func(name string, r uint8) string {
		img := image.NewRGBA(image.Rect(0, 0, 3200, 2400))
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pA := mkJPG("a.jpg", 180)
	pB := mkJPG("b.jpg", 120)
	pC := mkJPG("c.jpg", 60)

	var fitCount atomic.Int32
	rc := NewRingCache(2, 2, decoder.Decode, nil)
	rc.NeighborFitDecode = func(ctx context.Context, path string, maxSide int) (*decoder.Asset, error) {
		fitCount.Add(1)
		return decoder.DecodeFitProxy(ctx, path, maxSide)
	}
	rc.FitProxyMaxSide = func() int { return 1600 }
	// Extremely tight budget (1 byte): only primary + pinned compare slot should stay resident.
	rc.SetMaxBytes(1)
	rc.SetPinnedPath(pB)
	rc.SyncWindow([]string{pA, pB, pC})

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		stA, astA, _ := rc.Get(pA)
		stB, astB, _ := rc.Get(pB)
		if stA == StateReady && astA != nil && stB == StateReady && astB != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	stA, astA, errA := rc.Get(pA)
	stB, astB, errB := rc.Get(pB)
	if stA != StateReady || astA == nil || errA != nil {
		t.Fatalf("primary A missing under tight budget: (%v, %v, %v)", stA, astA, errA)
	}
	if stB != StateReady || astB == nil || errB != nil {
		t.Fatalf("pinned B missing under tight budget: (%v, %v, %v)", stB, astB, errB)
	}
	if astB.IsFitProxy() {
		t.Fatal("expected pinned compare slot B decoded at full-res via fast lane")
	}

	// Ensure TrimTo preserves both A and pinned B.
	rc.TrimTo(pA)
	if stB2, _, _ := rc.Get(pB); stB2 != StateReady {
		t.Fatalf("TrimTo(pA) should keep pinned compare slot pB resident, got %v", stB2)
	}

	// Demote B to FitProxy then verify EnsureFullRes upgrades B while pinned.
	astB.DemoteToFitProxy(1600)
	if !astB.IsFitProxy() {
		t.Fatal("expected astB demoted to FitProxy")
	}
	rc.EnsureFullRes(pB)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, curB, _ := rc.Get(pB); curB != nil && !curB.IsFitProxy() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, curB, _ := rc.Get(pB); curB == nil || curB.IsFitProxy() {
		t.Fatal("EnsureFullRes failed to upgrade pinned compare slot B")
	}

	// Unpinning B allows normal budget eviction on next SyncWindow.
	rc.SetPinnedPath("")
	rc.SyncWindow([]string{pA, pC})
	if stB3, _, _ := rc.Get(pB); stB3 != StateEmpty {
		t.Fatalf("expected unpinned pB evicted on SyncWindow([pA,pC]), got %v", stB3)
	}
	rc.DrainEvicted()
}

func TestRingCachePrimaryFitOnDemandAndRequestFullRes(t *testing.T) {
	dir := t.TempDir()
	writeJPG := func(name string, w, h int, r uint8) string {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := img.Pix[y*img.Stride : y*img.Stride+w*4]
			for x := 0; x < w; x++ {
				o := x * 4
				row[o+0], row[o+1], row[o+2], row[o+3] = r, uint8(x&255), uint8(y&255), 255
			}
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	p0 := writeJPG("big0.jpg", 3200, 2400, 200)   // 7.68MP > 4.5MP
	p1 := writeJPG("big1.jpg", 3200, 2400, 120)   // 7.68MP > 4.5MP
	small := writeJPG("small.jpg", 1024, 768, 90) // 0.78MP <= 4.5MP

	var fullCount, fitCount atomic.Int32
	fitGate := make(chan struct{})
	var gateFit atomic.Bool
	var fullMode atomic.Bool

	rc := NewRingCache(2, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
		fullCount.Add(1)
		return decoder.Decode(ctx, path)
	}, nil)
	rc.PrimaryFitOnDemand = true
	rc.FullNeighborMode = func() bool { return fullMode.Load() }
	rc.NeighborFitDecode = func(ctx context.Context, path string, maxSide int) (*decoder.Asset, error) {
		fitCount.Add(1)
		if gateFit.Load() {
			select {
			case <-fitGate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return decoder.DecodeFitProxy(ctx, path, maxSide)
	}
	rc.FitProxyMaxSide = func() int { return 1600 }
	defer rc.Clear()

	// 1. Cold primary open of >4.5MP image uses FitProxy (NeighborFitDecode) and does NOT decode 91.5 MiB L0.
	rc.SyncWindow([]string{p0, p1})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s0, a0, _ := rc.Get(p0)
		s1, a1, _ := rc.Get(p1)
		if s0 == StateReady && a0 != nil && s1 == StateReady && a1 != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	s0, a0, _ := rc.Get(p0)
	s1, a1, _ := rc.Get(p1)
	if s0 != StateReady || a0 == nil || !a0.IsFitProxy() {
		t.Fatalf("PrimaryFitOnDemand primary p0 should open as FitProxy, got state=%v proxy=%v", s0, a0 != nil && a0.IsFitProxy())
	}
	if s1 != StateReady || a1 == nil || !a1.IsFitProxy() {
		t.Fatalf("neighbor p1 should be FitProxy, got state=%v proxy=%v", s1, a1 != nil && a1.IsFitProxy())
	}
	if got := fullCount.Load(); got != 0 {
		t.Fatalf("expected 0 full-res L0 decodes in default Fit view, got %d", got)
	}

	// 2. Stepping to neighbor p1 keeps it StateReady AND FitProxy without auto-upgrading L0.
	rc.SyncWindow([]string{p1, p0})
	time.Sleep(80 * time.Millisecond)
	if st, ast, _ := rc.Get(p1); st != StateReady || ast == nil || !ast.IsFitProxy() {
		t.Fatalf("stepping to p1 under PrimaryFitOnDemand should stay Ready FitProxy, got state=%v proxy=%v", st, ast != nil && ast.IsFitProxy())
	}
	if got := fullCount.Load(); got != 0 {
		t.Fatalf("stepping in Fit view unexpectedly triggered %d full-res decodes", got)
	}

	// 3. RequestFullRes(p1) upgrades smoothly in background while p1 stays StateReady throughout.
	rc.RequestFullRes(p1)
	if st, _, _ := rc.Get(p1); st != StateReady {
		t.Fatalf("p1 must remain StateReady during RequestFullRes upgrade, got %v", st)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ast, _ := rc.Get(p1); ast != nil && !ast.IsFitProxy() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ast, _ := rc.Get(p1); ast == nil || ast.IsFitProxy() {
		t.Fatal("RequestFullRes(p1) failed to upgrade FitProxy to full resolution")
	} else if bw, bh := ast.Bitmap.Size(); bw != 3200 || bh != 2400 {
		t.Fatalf("upgraded p1 bitmap size = %dx%d, want 3200x2400", bw, bh)
	}
	if got := fullCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 full-res decode after RequestFullRes, got %d", got)
	}

	// 4. Demoting p1 back to neighbor resets fullResRequested so returning to p1 stays FitProxy.
	rc.SyncWindow([]string{p0, p1})
	if _, ast1, _ := rc.Get(p1); ast1 == nil || !ast1.IsFitProxy() {
		t.Fatal("expected former primary p1 demoted back to FitProxy")
	}
	rc.SyncWindow([]string{p1, p0})
	time.Sleep(80 * time.Millisecond)
	if got := fullCount.Load(); got != 1 {
		t.Fatalf("returning to demoted p1 should not auto-upgrade without RequestFullRes, got fullCount=%d", got)
	}

	// 5. Small image (<=4.5MP) decodes at full native resolution directly.
	rc.SyncWindow([]string{small})
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st, ast, _ := rc.Get(small); st == StateReady && ast != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st, ast, _ := rc.Get(small); st != StateReady || ast == nil || ast.IsFitProxy() {
		t.Fatalf("small <=4.5MP image should not be FitProxy, got state=%v proxy=%v", st, ast != nil && ast.IsFitProxy())
	}

	// 6. Calling RequestFullRes while entry is still StateLoading in FitProxy queues upgrade seamlessly.
	p2 := writeJPG("big2.jpg", 3200, 2400, 60)
	gateFit.Store(true)
	rc.SyncWindow([]string{p2})
	time.Sleep(25 * time.Millisecond)
	rc.RequestFullRes(p2)
	gateFit.Store(false)
	close(fitGate)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st, ast, _ := rc.Get(p2); st == StateReady && ast != nil && !ast.IsFitProxy() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st, ast, _ := rc.Get(p2); st != StateReady || ast == nil || ast.IsFitProxy() {
		t.Fatalf("RequestFullRes during FitProxy StateLoading failed to upgrade p2: state=%v proxy=%v", st, ast != nil && ast.IsFitProxy())
	}

	// 7. FullNeighborMode() == true overrides PrimaryFitOnDemand and auto-upgrades active primary.
	rc.SyncWindow([]string{p0})
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st, ast, _ := rc.Get(p0); st == StateReady && ast != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	fullMode.Store(true)
	rc.SyncWindow([]string{p0})
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ast, _ := rc.Get(p0); ast != nil && !ast.IsFitProxy() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ast, _ := rc.Get(p0); ast == nil || ast.IsFitProxy() {
		t.Fatal("FullNeighborMode(true) should auto-upgrade primary p0 to full resolution")
	}
	rc.DrainEvicted()
}
