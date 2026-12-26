package platform

import (
	"context"
	"errors"
	"image"
	"runtime"
	"strings"
	"testing"
)

func TestWinOCRRecognitionAndEdgeCases(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		if _, err := RecognizeText(context.Background(), nil); err == nil {
			t.Fatal("expected error for nil image")
		}
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := RecognizeText(canceledCtx, image.NewNRGBA(image.Rect(0, 0, 32, 32))); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		_, err := RecognizeImage(context.Background(), image.NewNRGBA(image.Rect(0, 0, 64, 64)))
		if OCRAvailable() {
			if err != nil && !errors.Is(err, ErrOCRNoLanguage) {
				t.Fatalf("expected nil or ErrOCRNoLanguage when OCRAvailable() is true on %s, got %v", runtime.GOOS, err)
			}
		} else if !errors.Is(err, ErrOCRUnsupported) && !errors.Is(err, ErrOCRNoLanguage) {
			t.Fatalf("expected ErrOCRUnsupported or ErrOCRNoLanguage when OCRAvailable() is false on %s, got %v", runtime.GOOS, err)
		}
		return
	}
	if runtime.GOOS != "windows" {
		if OCRAvailable() {
			t.Fatal("expected OCRAvailable() == false on unsupported platform")
		}
		if _, err := RecognizeText(context.Background(), image.NewNRGBA(image.Rect(0, 0, 16, 16))); !errors.Is(err, ErrOCRUnsupported) {
			t.Fatalf("expected ErrOCRUnsupported on unsupported platform, got %v", err)
		}
		return
	}

	// Nil image returns error gracefully without panic.
	if _, err := RecognizeText(context.Background(), nil); err == nil {
		t.Fatal("expected error for nil image")
	}

	// Pre-canceled context returns context.Canceled immediately.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RecognizeText(canceledCtx, image.NewNRGBA(image.Rect(0, 0, 32, 32))); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if !OCRAvailable() {
		t.Skip("Windows OCR engine or language pack not installed on this runner")
	}

	img := renderOCRTestTextImage([]string{"HELLO WORLD", "AICSIY 2026"})
	if img == nil {
		t.Fatal("failed to render synthetic OCR test image")
	}
	res, err := RecognizeImage(context.Background(), img)
	if err != nil {
		t.Fatalf("RecognizeImage failed: %v", err)
	}
	compact := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(res.Text, " ", ""), "\n", ""))
	if !strings.Contains(compact, "HELLO") || !strings.Contains(compact, "WORLD") || !strings.Contains(compact, "2026") {
		t.Fatalf("Windows OCR output mismatch: got Text=%q Lines=%v Lang=%q", res.Text, res.Lines, res.Language)
	}

	// RecognizeText wrapper returns identical text.
	txt, err := RecognizeText(context.Background(), img)
	if err != nil || txt != res.Text {
		t.Fatalf("RecognizeText wrapper mismatch: txt=%q err=%v want=%q", txt, err, res.Text)
	}
}
