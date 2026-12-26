package i18n

import (
	"reflect"
	"strings"
	"testing"
)

func TestLocaleDetectionAndCatalogs(t *testing.T) {
	if got := DetectFromTags([]string{"zh-Hans-CN", "en-US"}); got != LangZH {
		t.Fatalf("expected LangZH for zh-Hans-CN, got %v", got)
	}
	if got := DetectFromTags([]string{"en-US", "zh-CN"}); got != LangEN {
		t.Fatalf("expected LangEN for en-US first, got %v", got)
	}
	if got := DetectFromTags(nil); got != LangZH {
		t.Fatalf("expected LangZH default, got %v", got)
	}
	if LangZH.Next() != LangEN || LangEN.Next() != LangZH {
		t.Fatalf("Lang.Next toggle broken")
	}

	zhVal := reflect.ValueOf(*Get(LangZH))
	enVal := reflect.ValueOf(*Get(LangEN))
	typ := zhVal.Type()
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		if zhVal.Field(i).String() == "" {
			t.Errorf("zhStrings.%s is empty", name)
		}
		if enVal.Field(i).String() == "" {
			t.Errorf("enStrings.%s is empty", name)
		}
	}

	for _, lang := range []Lang{LangZH, LangEN} {
		val := Get(lang).AboutCodecsVal
		if strings.Contains(val, "等") || strings.Contains(strings.ToLower(val), "including") || strings.Contains(val, "...") {
			t.Errorf("lang=%v AboutCodecsVal must not abbreviate formats: %q", lang, val)
		}
		if got := len(strings.Split(val, ", ")); got != 37 {
			t.Errorf("lang=%v AboutCodecsVal has %d comma-separated entries, want 37: %q", lang, got, val)
		}
	}
}

func TestOSAwareStringsParity(t *testing.T) {
	// Windows strings remain exact & unchanged.
	winZH := GetForOS(LangZH, "windows")
	winEN := GetForOS(LangEN, "windows")
	if !strings.Contains(winZH.MenuShowInFolder, "资源管理器") || !strings.Contains(winEN.MenuShowInFolder, "Explorer") {
		t.Fatalf("Windows Reveal copy changed unexpectedly: zh=%q en=%q", winZH.MenuShowInFolder, winEN.MenuShowInFolder)
	}
	if !strings.Contains(winZH.MenuMoveToTrash, "回收站") || !strings.Contains(winEN.ConfirmDeleteTitle, "Recycle Bin") {
		t.Fatalf("Windows Trash copy changed unexpectedly: zh=%q en=%q", winZH.MenuMoveToTrash, winEN.ConfirmDeleteTitle)
	}

	// macOS & Linux strings must be non-empty, keep 37 codecs, and avoid stale Windows-only terms.
	for _, goos := range []string{"darwin", "linux"} {
		for _, lang := range []Lang{LangZH, LangEN} {
			s := GetForOS(lang, goos)
			v := reflect.ValueOf(*s)
			typ := v.Type()
			for i := 0; i < typ.NumField(); i++ {
				name := typ.Field(i).Name
				val := v.Field(i).String()
				if val == "" {
					t.Errorf("goos=%s lang=%v %s is empty", goos, lang, name)
				}
				for _, banned := range []string{"Explorer", "资源管理器", "Recycle Bin", "Windows 原生", "Windows Native", "Windows Open With", "Windows「打开方式」"} {
					if strings.Contains(val, banned) {
						t.Errorf("goos=%s lang=%v %s contains Windows-only text %q: %q", goos, lang, name, banned, val)
					}
				}
			}
			if got := len(strings.Split(s.AboutCodecsVal, ", ")); got != 37 {
				t.Errorf("goos=%s lang=%v AboutCodecsVal has %d entries, want 37", goos, lang, got)
			}
		}
	}

	if got := GetForOS(LangZH, "darwin").MenuShowInFolder; !strings.Contains(got, "访达") {
		t.Fatalf("darwin ZH MenuShowInFolder expected 访达, got %q", got)
	}
	if got := GetForOS(LangEN, "darwin").MenuShowInFolder; !strings.Contains(got, "Finder") {
		t.Fatalf("darwin EN MenuShowInFolder expected Finder, got %q", got)
	}
	if got := GetForOS(LangZH, "darwin").MenuMoveToTrash; !strings.Contains(got, "废纸篓") {
		t.Fatalf("darwin ZH MenuMoveToTrash expected 废纸篓, got %q", got)
	}
	if got := GetForOS(LangEN, "linux").MenuShowInFolder; !strings.Contains(got, "File Manager") {
		t.Fatalf("linux EN MenuShowInFolder expected File Manager, got %q", got)
	}
	if got := GetForOS(LangZH, "linux").CmdOCR; !strings.Contains(got, "Tesseract") {
		t.Fatalf("linux ZH CmdOCR expected Tesseract, got %q", got)
	}
}
