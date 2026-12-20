package i18n

import (
	"strings"
	"sync"
	"testing"
)

func TestNormalizeAndParseLocale(t *testing.T) {
	cases := []struct {
		raw  string
		want Locale
		ok   bool
	}{
		{"zh-CN", LocaleZhCN, true},
		{"zh_CN", LocaleZhCN, true},
		{"zh", LocaleZhCN, true},
		{"en-US", LocaleEnUS, true},
		{"en_GB", LocaleEnUS, true},
		{"EN", LocaleEnUS, true},
		{"fr-FR", DefaultLocale, false},
		{"", DefaultLocale, false},
	}
	for _, tc := range cases {
		got, ok := ParseLocale(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseLocale(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
		if norm := NormalizeLocale(tc.raw); norm != tc.want {
			t.Errorf("NormalizeLocale(%q) = %q, want %q", tc.raw, norm, tc.want)
		}
	}
}

func TestRegistryLookupFallbackAndFormatting(t *testing.T) {
	reg := NewRegistry()
	if err := reg.RegisterJSON("settings", LocaleZhCN, []byte(`{
		"title": "设置",
		"percent": "进度 50%",
		"nested": {
			"greeting": "你好，{name}，共 {count} 项",
			"err": "读取 %s 失败: %d"
		},
		"onlyZh": "仅中文"
	}`)); err != nil {
		t.Fatalf("register zh failed: %v", err)
	}
	if err := reg.RegisterJSON("settings", LocaleEnUS, []byte(`{
		"title": "Settings",
		"percent": "Progress 50%",
		"nested": {
			"greeting": "Hello, {name}, {count} items",
			"err": "Failed to read %s: %d"
		}
	}`)); err != nil {
		t.Fatalf("register en failed: %v", err)
	}

	if got := reg.TF(LocaleZhCN, "settings.title"); got != "设置" {
		t.Errorf("zh title = %q", got)
	}
	if got := reg.TF(LocaleEnUS, "settings.title"); got != "Settings" {
		t.Errorf("en title = %q", got)
	}
	if got := reg.TF(LocaleEnUS, "settings.percent"); got != "Progress 50%" {
		t.Errorf("percent literal corrupted: %q", got)
	}
	if got := reg.TF(LocaleEnUS, "settings.nested.greeting", Vars{"name": "Mote", "count": 3}); got != "Hello, Mote, 3 items" {
		t.Errorf("named vars = %q", got)
	}
	if got := reg.TF(LocaleEnUS, "settings.nested.err", "config.json", 404); got != "Failed to read config.json: 404" {
		t.Errorf("sprintf = %q", got)
	}
	if got := reg.TF(LocaleEnUS, "settings.onlyZh"); got != "仅中文" {
		t.Errorf("fallback to zh failed: %q", got)
	}
	if got := reg.TF(LocaleEnUS, "settings.missing"); got != "settings.missing" {
		t.Errorf("missing key should echo key, got %q", got)
	}
	if reg.HasKey(LocaleEnUS, "settings.onlyZh") {
		t.Errorf("HasKey should not treat zh fallback as present in en-US")
	}
}

func TestAuditParityDetectsMissingEmptyAndPlaceholderDrift(t *testing.T) {
	zh := []byte(`{
		"ok": "你好 {name}",
		"missingInEn": "缺少英文",
		"emptyEn": "空英文",
		"badNamed": "共 {count} 项",
		"badPrintf": "错误 %s (%d)"
	}`)
	en := []byte(`{
		"ok": "Hello {name}",
		"missingInZh": "Extra",
		"emptyEn": "   ",
		"badNamed": "Total {total} items",
		"badPrintf": "Error %s"
	}`)
	issues, err := AuditNamespaceJSON("demo", zh, en)
	if err != nil {
		t.Fatalf("AuditNamespaceJSON failed: %v", err)
	}
	joined := make([]string, 0, len(issues))
	for _, iss := range issues {
		joined = append(joined, iss.String())
	}
	all := strings.Join(joined, "\n")
	for _, want := range []string{"missing_en", "missing_zh", "empty_en", "badNamed", "badPrintf"} {
		if !strings.Contains(all, want) {
			t.Errorf("expected parity issue containing %q, got:\n%s", want, all)
		}
	}
}

func TestSetLocaleNotifiesListenersConcurrently(t *testing.T) {
	t.Cleanup(func() { SetLocale(LocaleZhCN) })
	SetLocale(LocaleZhCN)

	var mu sync.Mutex
	var seen []Locale
	unsub := OnLocaleChanged(func(loc Locale) {
		mu.Lock()
		seen = append(seen, loc)
		mu.Unlock()
	})
	defer unsub()

	if changed := SetLocale(LocaleZhCN); changed {
		t.Fatal("setting same locale should return false")
	}
	if changed := SetLocale(LocaleEnUS); !changed {
		t.Fatal("setting en-US should return true")
	}
	if CurrentLocale() != LocaleEnUS {
		t.Fatalf("CurrentLocale = %q, want en-US", CurrentLocale())
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				_ = CurrentLocale()
				_ = T("nonexistent.key")
			}
		}()
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || seen[0] != LocaleEnUS {
		t.Fatalf("listeners saw %v, want [en-US]", seen)
	}
}
