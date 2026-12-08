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
