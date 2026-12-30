package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/imgmeta"
	"aicsiy/internal/radiance"
	myui "github.com/egoist/mygo/ui"
)

func readTestFile(t testing.TB, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestHDRDecorationsPreserveHighlights(t *testing.T) {
	src := radiance.New(200, 160)
	src.Depth = 16
	for i := range src.R {
		src.Set(i, 4.5, 2.25, 1.5, 1)
	}
	frame := editor.FrameOptions{Style: editor.FrameDarkroom}
	wm := editor.WatermarkOptions{Enabled: true, Text: "Test", Corner: editor.WatermarkBottomRight}
	out, ok := editor.ApplyFrameAndWatermark(src, frame, wm, nil).(*radiance.Image)
	if !ok || out.Depth != 16 || out.W <= src.W || out.H <= src.H {
		t.Fatal("decorations lost linear HDR or frame")
	}
	pad := (out.W - src.W) / 2
	i := (pad+10)*out.W + pad + 10
	if out.R[i] != 4.5 || out.G[i] != 2.25 || out.B[i] != 1.5 {
		t.Fatal("uncovered highlight was tone mapped")
	}
	changed := false
	for y := range src.H {
		for x := range src.W {
			if src.R[y*src.W+x] != 4.5 {
				t.Fatal("modified the original")
			}
			if out.R[(pad+y)*out.W+pad+x] != 4.5 {
				changed = true
			}
		}
	}
	if !changed {
		t.Fatal("empty watermark")
	}
}

func TestHDRDecoratedExportAndEmbeddedPreview(t *testing.T) {
	for _, effect := range []string{"watermark", "frame", "heal"} {
		t.Run(effect, func(t *testing.T) {
			path := "../../testdata/compat/13_hdr_pq_16bit.png"
			_, st, a := newWave2BApp(t, "")
			defer a.ReleaseResources()
			defer st.CloseImage()
			if err := st.OpenPath(path); err != nil {
				t.Fatal(err)
			}
			waitReady(t, st)
			a.initSaveModalOpts()
			sx := a.saveExtra()
			rec := editor.NewRecipe()
			switch effect {
			case "watermark":
				sx.watermarkEnabled, sx.watermarkText = true, "Test"
			case "frame":
				sx.frameStyle = editor.FrameDarkroom
			case "heal":
				rec.SpotHeals = []editor.SpotHeal{{X: 0.5, Y: 0.5, Radius: 0.02}}
			}
			export := func(src, dst string) []byte {
				t.Helper()
				job := imageExport{source: src, editSnapshot: editSnapshot{recipe: rec},
					options: a.buildExportOptionsForSave(src, nil, rec, 0, nil, false, true)}
				raw, _, err := job.encode(dst, true, "HDR")
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			jpg := export("../../testdata/compat/05_exif_orient6_p3.jpeg", "export.jpg")
			thumb, _ := imgmeta.ExtractEmbeddedThumbReader(bytes.NewReader(jpg), int64(len(jpg)))
			if len(thumb) != 0 || len(editor.ExtractMetadata(jpg).ICC) == 0 {
				t.Fatal("expected ICC but no stale thumbnail")
			}
			rec.Exposure = 0.30
			data := export(path, "export.png")
			if len(data) < 25 || data[24] != 16 || !bytes.Contains(data, []byte("cICP")) {
				t.Fatal("HDR PNG lost depth or color signaling")
			}
			out := filepath.Join(t.TempDir(), "output.png")
			if err := os.WriteFile(out, data, 0600); err != nil {
				t.Fatal(err)
			}
			got, err := decoder.Decode(t.Context(), out)
			if err != nil {
				t.Fatal(err)
			}
			defer got.Close()
			if !got.IsHDR() {
				t.Fatal("reopened as SDR")
			}
		})
	}
}

func TestCleanSaveAndMetadataVersionChecks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "photo.jpg")
	makeTestEXIFJPEG(t, p, 100, 60)
	original := readTestFile(t, p)
	_, st, a := newWave2BApp(t, p)
	defer a.ReleaseResources()
	defer st.CloseImage()
	st.EnterQuickEdit(false)
	a.saveOverwriteAndFinish(nil)
	if !a.WaitForPendingSaves(3*time.Second) || !bytes.Equal(original, readTestFile(t, p)) {
		t.Fatal("unmodified JPEG was rewritten")
	}
	st.ExitQuickEdit()
	if !a.openEXIFEditModal(p) {
		t.Fatal("EXIF editor unavailable")
	}
	a.exifEdit.artist = "New credit"
	if a.RequestWindowClose(func() {}) {
		t.Fatal("allowed closing with a modified EXIF draft")
	}
	a.requestStripMetadata(p)
	if !a.confirmStripMetaOpen {
		t.Fatal("no strip confirmation")
	}
	replacement := filepath.Join(t.TempDir(), "new.jpg")
	makeTestEXIFJPEG(t, replacement, 170, 100)
	newData := readTestFile(t, replacement)
	if err := os.Rename(replacement, p); err != nil {
		t.Fatal(err)
	}
	a.submitEXIFEdit(nil, true)
	if !a.exifEdit.open || a.exifEdit.errMsg != a.tr().SaveSourceChanged || a.exifEdit.artist != "New credit" {
		t.Fatalf("stale EXIF editor: %+v", a.exifEdit)
	}
	a.executeStripMetadata(nil, p, true)
	if !a.confirmStripMetaOpen || !bytes.Equal(newData, readTestFile(t, p)) {
		t.Fatal("replaced image changed")
	}
}

func TestOverwriteRejectsReplacementWithSameSizeAndTime(t *testing.T) {
	writeBMP := func(path string, c color.RGBA) {
		img := image.NewRGBA(image.Rect(0, 0, 64, 32))
		img.SetRGBA(0, 0, c)
		data, err := editor.EncodeBytes(img, ".bmp")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "photo.bmp")
	other := filepath.Join(t.TempDir(), "replacement.bmp")
	writeBMP(path, color.RGBA{R: 200, A: 255})
	writeBMP(other, color.RGBA{B: 200, A: 255})
	_, st, a := newWave2BApp(t, path)
	defer a.ReleaseResources()
	defer st.CloseImage()
	st.EnterQuickEdit(false)
	a.rotateCW()
	_, asset, _ := st.CurrentAsset()
	if err := os.Chtimes(other, asset.SourceModified, asset.SourceModified); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	replacement := readTestFile(t, path)
	a.saveOverwriteAndFinish(nil)
	if !a.WaitForPendingSaves(3*time.Second) || !bytes.Equal(replacement, readTestFile(t, path)) || !a.hasUnsavedEdits() {
		t.Fatal("edits were applied to the replacement file")
	}
}

func TestEXIFCopyRejectsChangedSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.jpg")
	makeTestEXIFJPEG(t, path, 100, 60)
	host, st, a := newWave2BApp(t, path)
	defer a.ReleaseResources()
	defer st.CloseImage()
	if !a.openEXIFEditModal(path) {
		t.Fatal("EXIF editor unavailable")
	}
	a.exifEdit.artist = "Original artist"
	makeTestEXIFJPEG(t, path, 170, 90)
	host.saveDst = filepath.Join(t.TempDir(), "copy.jpg")
	a.submitEXIFEdit(nil, false)
	if wave2bFileExists(host.saveDst) || !a.exifEdit.open || a.exifEdit.saving ||
		a.exifEdit.artist != "Original artist" || a.exifEdit.errMsg != a.tr().SaveSourceChanged {
		t.Fatalf("stale EXIF copy: %+v", a.exifEdit)
	}
}

func TestPrivacyStripOrientation(t *testing.T) {
	for _, ext := range []string{".webp", ".png", ".jpg"} {
		t.Run(ext, func(t *testing.T) {
			img := image.NewNRGBA(image.Rect(0, 0, 40, 18))
			img.SetNRGBA(2, 3, color.NRGBA{G: 255, A: 255})
			src, err := editor.EncodeWithOptions(img, ext, editor.ExportOptions{Quality: 100})
			if err != nil {
				t.Fatal(err)
			}
			// Metadata injection normalizes orientation to 1 for rendered pixels.
			// Restore the input tag afterwards to simulate an unrotated camera file.
			tiff := orientationTIFF(2)
			raw := editor.InjectMetadata(src, ext, editor.SourceMetadata{EXIF: tiff, XMP: []byte("<xmp>private</xmp>")})
			offset := bytes.Index(raw, editor.ResetEXIFOrientation(tiff))
			if offset < 0 {
				t.Fatal("missing fixture EXIF")
			}
			for orientation := 1; orientation <= 8; orientation++ {
				binary.LittleEndian.PutUint16(raw[offset+18:], uint16(orientation))
				if ext == ".png" {
					end := offset + len(tiff)
					binary.BigEndian.PutUint32(raw[end:], crc32.ChecksumIEEE(raw[offset-4:end]))
				}
				if got := int(imgmeta.ReadOrientation(raw)); got != orientation {
					t.Fatalf("fixture expects %d, got %d", orientation, got)
				}
				clean, ok := stripPrivacyMetadataBytes(raw, ext)
				got := max(int(imgmeta.ReadOrientation(clean)), 1)
				if !ok || got != orientation || bytes.Contains(clean, []byte("private")) {
					t.Fatalf("orientation %d became %d, strip=%t", orientation, got, ok)
				}
				if _, _, err := image.Decode(bytes.NewReader(clean)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestBatchArchiveMetadataAndSequenceRetry(t *testing.T) {
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	f, err := writer.Create("folder/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	src := readTestFile(t, "../../testdata/compat/05_exif_orient6_p3.jpeg")
	if _, err = f.Write(src); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "album.zip")
	if err = os.WriteFile(archivePath, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	_, st, a := newWave2BApp(t, archivePath)
	defer a.ReleaseResources()
	defer st.CloseImage()
	out := t.TempDir()
	for _, strip := range []bool{false, true} {
		saved, err := convertBatchItem(t.Context(), batchConvertJob{OutDir: out, Ext: ".jpg", Quality: 89, StripMeta: strip}, st.Playlist.Current())
		if err != nil {
			t.Fatal(err)
		}
		md := editor.ExtractMetadata(readTestFile(t, saved))
		if len(md.ICC) == 0 || (len(md.EXIF) == 0) != strip {
			t.Fatalf("strip=%t exif=%d icc=%d", strip, len(md.EXIF), len(md.ICC))
		}
	}
	items := []string{"../../testdata/compat/15_alpha_transparent.png", "../../testdata/compat/11_animated_vp8x.webp", "../../testdata/compat/08_multipage_16bit.tiff"}
	if !a.openBatchConvert(items) {
		t.Fatal("cannot open conversion")
	}
	s := &a.w2b().batch
	s.convFormat, s.convOutDir = ".png", t.TempDir()
	if !a.startBatchConvert() || len(s.paths) != 2 || s.currentRun().summary == "" {
		t.Fatal("missing retry list")
	}
	results := s.currentRun().results
	if got := s.currentRun().summary; got != "1 saved · 2 skipped · 0 failed · 0 unfinished" {
		t.Fatalf("unexpected batch summary: %s", got)
	}
	if len(a.pendingToasts) > 0 && a.pendingToasts[0].Type == "error" {
		t.Fatal("intentional skips reported as errors")
	}
	if len(results) != 3 || !wave2bFileExists(results[0].output) ||
		!errors.Is(results[1].err, decoder.ErrSequence) || !errors.Is(results[2].err, decoder.ErrSequence) {
		t.Fatalf("incorrect per-file report: %+v", results)
	}
	s.firstOnly = true
	if !a.startBatchConvert() || a.batchModalOpen() {
		t.Fatalf("first frame export failed: %v", wave2bToasts(a))
	}
	if entries, err := os.ReadDir(s.convOutDir); err != nil || len(entries) != 3 {
		t.Fatalf("retry duplicated files: %v %v", entries, err)
	}
}

func TestConcurrentGeneratedNamesAndCancel(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			text := fmt.Sprint(i)
			dst, err := saveUniqueOutput(t.Context(), dir, "same.png", []byte(text))
			if err != nil {
				t.Error(err)
				return
			}
			if data, err := os.ReadFile(dst); err != nil || string(data) != text {
				t.Errorf("unexpected file %s: %v %q", dst, err, data)
			}
		})
	}
	wg.Wait()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := saveUniqueOutput(ctx, dir, "cancel.png", []byte("discard")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 8 {
		t.Fatalf("outputs: %v %v", files, err)
	}
}

func TestBatchCancellationAfterCommit(t *testing.T) {
	dir := t.TempDir()
	good := "../../testdata/compat/15_alpha_transparent.png"
	missing := filepath.Join(dir, "missing.png")
	job := batchConvertJob{Paths: []string{missing, good, good}, OutDir: dir, Ext: ".png"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	outputs, errs := runBatchConvert(ctx, job, func(done int, output string, err error) {
		if done == 2 {
			if err != nil || !wave2bFileExists(output) {
				t.Fatalf("progress before commit: %s, %v", output, err)
			}
			cancel()
		}
	})
	if len(outputs) != 1 || len(errs) != 2 || !errors.Is(errs[1], context.Canceled) {
		t.Fatalf("outputs=%v errors=%v", outputs, errs)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("unexpected output directory after cancellation: %v (%v)", files, err)
	}
}

func TestSaveExpandedAtMinimumSize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jpg")
	makeTestEXIFJPEG(t, p, 100, 60)
	_, st, a := newWave2BApp(t, p)
	defer a.ReleaseResources()
	defer st.CloseImage()
	defer a.WaitForPendingSaves(3 * time.Second)
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	st.EnterQuickEdit(false)
	a.Recipe.Exposure = .3
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangZHTW, i18n.LangJA, i18n.LangEN} {
		st.Lang = lang
		for _, scale := range []int{100, 150, 200} {
			st.Settings.UIScale = scale
			a.requestFinishEditing()
			sx := a.saveExtra()
			sx.frameWatermarkExpanded, sx.frameStyle = true, editor.FrameDarkroom
			sx.watermarkEnabled, sx.watermarkText = true, "Photo"
			tt := myui.NewTester(a.View, 640, 460)
			tt.Frame()
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
			tr := a.tr()
			for _, label := range []string{tr.SaveAsNewBtn, tr.SaveToCurrentBtn, tr.CancelBtn, tr.DraftSaved, tr.DontSaveBtn} {
				r, ok := tt.Find(label)
				if !ok || r.H < 24 || r.W < 25 || r.X < 0 || r.Y < 0 || r.Y+r.H > 460 || r.X+r.W > 640 {
					t.Errorf("%v %d%%: %q clipped %+v", lang, scale, label, r)
				}
			}
			if err := tt.Click(tr.CancelBtn); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.savePrompt != savePromptNone {
				t.Fatal("cancel not active")
			}
		}
	}
}
