package platformkit

import (
	"encoding/json"
	"testing"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
)

func TestFormatPercentTaskbarQuota(t *testing.T) {
	base := contract.TaskbarAIPlatformQuota{Platform: "demo", AccountLabel: "user@demo.test"}

	unlimited := FormatPercentTaskbarQuota(base, PercentTaskbarSpec{
		ShortName:    "Demo",
		PrimaryLabel: "CR",
		Unlimited:    true,
	})
	if !unlimited.Unlimited || unlimited.PrimaryPct != 100 || unlimited.PrimaryText != "MAX" || unlimited.HasAlert {
		t.Fatalf("unexpected unlimited taskbar quota: %+v", unlimited)
	}

	low := FormatPercentTaskbarQuota(base, PercentTaskbarSpec{
		ShortName:    "Demo",
		PrimaryLabel: "CR",
		RemainingPct: 12.4,
		HasUsage:     true,
	})
	if low.PrimaryPct != 12 || low.PrimaryText != "12%" || !low.HasAlert {
		t.Fatalf("expected low alert quota, got %+v", low)
	}

	unknown := FormatPercentTaskbarQuota(base, PercentTaskbarSpec{ShortName: "Demo", PrimaryLabel: "CR"})
	if unknown.PrimaryPct != -1 || unknown.PrimaryText != "--" || unknown.SecondaryText != "user@demo.test" {
		t.Fatalf("unexpected unknown quota: %+v", unknown)
	}
}

func TestBaseCockpitExportItemAndSettingsHelpers(t *testing.T) {
	acc := spi.StoredAccount{
		ID:         "acc_1",
		Identity:   "a@b.test",
		Tags:       []string{"vip"},
		Notes:      "primary",
		CreatedAt:  1_700_000_000_000,
		LastUsedAt: 1_700_000_100_000,
	}
	item, cm := BaseCockpitExportItem(acc, json.RawMessage(`{"accessToken":"at1","refreshToken":"rt1"}`))
	if item["access_token"] != "at1" || item["refresh_token"] != "rt1" || item["notes"] != "primary" || cm == nil {
		t.Fatalf("unexpected cockpit export item: %+v", item)
	}

	if !IsTokenExpiringSoon(1000, 900, 200) || IsTokenExpiringSoon(2000, 900, 200) || IsTokenExpiringSoon(0, 900, 200) {
		t.Fatalf("IsTokenExpiringSoon logic mismatch")
	}

	type sampleCfg struct {
		Max int `json:"max"`
	}
	raw := NormalizeJSONSettings(json.RawMessage(`{"max":-5}`), func() sampleCfg { return sampleCfg{Max: 10} }, func(c *sampleCfg) {
		if c.Max <= 0 {
			c.Max = 10
		}
	})
	if string(raw) != `{"max":10}` {
		t.Fatalf("unexpected normalized settings: %s", string(raw))
	}
}
