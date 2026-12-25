package appserver

import (
	"testing"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

func TestLocalizeModelCatalogFollowsRuntimeLocale(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	cached := proto.CodexModelCatalog{
		Models: []proto.CodexModelOption{
			{ID: "gpt-6.3-astra", DisplayName: "GPT-6.3 Astra（推荐）", IsDefault: true},
			{ID: "gpt-6.2-sol", DisplayName: "GPT-6.2 Sol"},
		},
		DefaultModel: "gpt-6.3-astra",
		Source:       "cache",
	}

	i18n.SetLocale(i18n.LocaleEnUS)
	en := localizeModelCatalog(cached)
	if got := en.Models[0].DisplayName; got != "GPT-6.3 Astra (Recommended)" {
		t.Fatalf("en-US displayName = %q, want GPT-6.3 Astra (Recommended)", got)
	}
	if got := en.Models[1].DisplayName; got != "GPT-6.2 Sol" {
		t.Fatalf("non-default model mutated: %q", got)
	}

	i18n.SetLocale(i18n.LocaleZhCN)
	zh := localizeModelCatalog(en)
	if got := zh.Models[0].DisplayName; got != "GPT-6.3 Astra（推荐）" {
		t.Fatalf("zh-CN displayName = %q, want GPT-6.3 Astra（推荐）", got)
	}
}
