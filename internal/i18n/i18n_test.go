package i18n

import "testing"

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

	zh := Get(LangZH)
	en := Get(LangEN)
	if zh.SaveCopy == "" || en.SaveCopy == "" || zh.SaveCopy == en.SaveCopy {
		t.Fatalf("expected distinct localized SaveCopy labels, got zh=%q en=%q", zh.SaveCopy, en.SaveCopy)
	}
	if zh.BackToInspect == "" || en.BackToInspect == "" {
		t.Fatalf("missing BackToInspect translation")
	}
}
