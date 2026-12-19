package workbuddy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestWorkBuddyAutoGuardStrictThresholdAndWorkspacePathRebind(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ctx := context.Background()
	accs := []spi.StoredAccount{
		{ID: "wb_1", PartitionKey: PartitionCN, Payload: hostenv.MustMarshalJSON(Payload{Partition: PartitionCN}), Quota: hostenv.MustMarshalJSON(Quota{TotalLeft: 100, HasTotalLeft: true})},
		{ID: "wb_2", PartitionKey: PartitionCN, Payload: hostenv.MustMarshalJSON(Payload{Partition: PartitionCN}), Quota: hostenv.MustMarshalJSON(Quota{TotalLeft: 100, HasTotalLeft: true})},
		{ID: "wb_intl", PartitionKey: PartitionGlobal, Payload: hostenv.MustMarshalJSON(Payload{Partition: PartitionGlobal}), Quota: hostenv.MustMarshalJSON(Quota{TotalLeft: 999, HasTotalLeft: true})},
		{ID: "wb_3", PartitionKey: PartitionCN, Payload: hostenv.MustMarshalJSON(Payload{Partition: PartitionCN}), Quota: hostenv.MustMarshalJSON(Quota{TotalLeft: 150, HasTotalLeft: true})},
	}

	// 1a. 默认未开启 AutoSwitch 必须返回不切号
	if dec := plug.EvaluateAutoGuard(ctx, accs, "wb_1", 1000); dec.ShouldSwitch {
		t.Fatalf("expected no switch when disabled, got %+v", dec)
	}

	// 1b. 开启 AutoSwitch (threshold=100)：当前 == 100 应触发；wb_2 == 100 拒绝；跨分区 wb_intl 拒绝；严格大于阈值的 wb_3 (150) 必须被选中
	cfg := DefaultSettings()
	cfg.Alert.AutoSwitchEnabled = true
	cfg.Alert.CreditLeftThreshold = 100
	if err := plug.svc.Store.SavePlatformSettings(ctx, hostenv.MustMarshalJSON(cfg)); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	dec := plug.EvaluateAutoGuard(ctx, accs, "wb_1", 1000)
	if !dec.ShouldSwitch || dec.CandidateID != "wb_3" {
		t.Fatalf("expected strict threshold switch to wb_3 (rejecting wb_2=100 and cross-partition wb_intl=999), got %+v", dec)
	}

	// 1c. 若当前剩余(150) > 阈值(100)，不应触发切号
	if decOK := plug.EvaluateAutoGuard(ctx, accs, "wb_3", 1000); decOK.ShouldSwitch {
		t.Fatalf("expected no switch when active account above threshold, got %+v", decOK)
	}

	// 1d. 若移除 wb_3，仅剩 wb_2 == 100 与跨区 wb_intl，必须拒绝切号
	if decNone := plug.EvaluateAutoGuard(ctx, accs[:3], "wb_1", 1000); decNone.ShouldSwitch {
		t.Fatalf("expected no switch when only equal-threshold or cross-partition candidates exist, got %+v", decNone)
	}

	// 2. relocateUIDScopedWorkspacePath
	got, changed := relocateUIDScopedWorkspacePath(`C:\Users\me\WorkBuddyExtension\Data\uid_old\ws1`, "uid_old", "uid_new")
	if !changed || got != `C:\Users\me\WorkBuddyExtension\Data\uid_new\ws1` {
		t.Fatalf("unexpected Windows path rebind: changed=%v got=%q", changed, got)
	}
	if _, ch := relocateUIDScopedWorkspacePath(`/Users/me/projects/demo`, "uid_old", "uid_new"); ch {
		t.Fatalf("expected unrelated path unchanged")
	}
}

func TestWorkBuddyResourceV59ValidationLimitsAndNumericDedupe(t *testing.T) {
	var mode atomic.Value
	mode.Store("dedupe")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		curMode, _ := mode.Load().(string)
		switch r.URL.Path {
		case "/billing/meter/get-user-resource-summary":
			if curMode == "missing_intl_packages" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"Total": 100}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"Packages": []any{}}})
		case "/billing/meter/get-user-resource-paid-packages":
			switch curMode {
			case "accounts_invalid":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"Accounts": "not-an-array"}})
			case "page_limit":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"TotalCount": 999999, "Accounts": []any{}}})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
					"TotalCount": 1,
					"Accounts": []any{
						map[string]any{"ResourceId": float64(778899), "PackageCode": wbPkgProMon, "CycleCapacityRemain": 200},
					},
				}})
			}
		case "/billing/meter/get-user-resource-free-packages":
			// Duplicate numeric ResourceId as string "778899" must dedupe against float64(778899)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
				"TotalCount": 1,
				"Accounts": []any{
					map[string]any{"ResourceId": "778899", "PackageCode": wbPkgProMon, "CycleCapacityRemain": 200},
				},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	plug.APIBase = srv.URL
	plug.GlobalAPIBase = srv.URL
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	ctx := context.Background()
	merged, err := plug.fetchResourceV59(ctx, PartitionCN, "tok", "u1", "")
	if err != nil {
		t.Fatalf("dedupe fetch failed: %v", err)
	}
	resList, _ := merged["data"].(map[string]any)["resources"].([]any)
	if len(resList) != 1 {
		t.Fatalf("expected numeric/string ResourceId 778899 to dedupe to 1 item, got %d", len(resList))
	}

	mode.Store("accounts_invalid")
	if _, err := plug.fetchResourceV59(ctx, PartitionCN, "tok", "u1", ""); err == nil || !strings.Contains(err.Error(), "BUDDY_RESOURCE_ACCOUNTS_INVALID") {
		t.Fatalf("expected BUDDY_RESOURCE_ACCOUNTS_INVALID, got %v", err)
	}

	mode.Store("page_limit")
	if _, err := plug.fetchResourceV59(ctx, PartitionCN, "tok", "u1", ""); err == nil || !strings.Contains(err.Error(), "BUDDY_RESOURCE_PAGE_LIMIT") {
		t.Fatalf("expected BUDDY_RESOURCE_PAGE_LIMIT, got %v", err)
	}

	mode.Store("missing_intl_packages")
	if _, err := plug.fetchResourceV59(ctx, PartitionGlobal, "tok", "u1", ""); err == nil || !strings.Contains(err.Error(), "BUDDY_RESOURCE_SUMMARY_MISSING") {
		t.Fatalf("expected BUDDY_RESOURCE_SUMMARY_MISSING on intl without Packages, got %v", err)
	}
}
