package background

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
)

func buildTestCockpitZip(t *testing.T, files map[string]any) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, val := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		raw, err := json.Marshal(val)
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		if _, err := w.Write(raw); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func newTestFullAIRuntime(t *testing.T) *airuntime.Runtime {
	t.Helper()
	root := t.TempDir()
	paths := foundation.AppPaths{
		DataDir:    filepath.Join(root, "data"),
		DBPath:     filepath.Join(root, "data", "motehalo.db"),
		BackupsDir: filepath.Join(root, "backups"),
		TempDir:    filepath.Join(root, "tmp"),
	}
	_ = os.MkdirAll(paths.DataDir, 0o755)
	st, err := persistence.OpenStore(paths.DBPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	vault, err := persistence.OpenSecretVault(paths.DataDir)
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	rt, err := airuntime.NewRuntimeWithHome(
		filepath.Join(root, "home"),
		paths,
		st,
		vault,
		logging.NewLogger(50),
		nil,
		defaultAIPlugins()...,
	)
	if err != nil {
		t.Fatalf("new ai runtime: %v", err)
	}
	t.Cleanup(func() { rt.Close() })
	return rt
}

func TestCockpitToolsDataTransferFullImportWithGroups(t *testing.T) {
	rt := newTestFullAIRuntime(t)
	ctx := context.Background()

	payload := map[string]any{
		"schema":      "cockpit-tools.data-transfer",
		"version":     1,
		"exported_at": "2026-12-06T12:00:00Z",
		"accounts": map[string]any{
			"platforms": map[string]any{
				"codex": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":      "codex-user@example.com",
							"account_id": "acct_cx_1",
							"plan_type":  "plus",
							"tags":       []string{"主力"},
							"notes":      "codex note",
							"tokens": map[string]any{
								"access_token":  "cx-access-1",
								"refresh_token": "cx-refresh-1",
								"id_token":      "cx-id-1",
							},
							"quota": map[string]any{
								"hourly_percentage": 88,
								"weekly_percentage": 72,
							},
						},
					},
				},
				"antigravity": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email": "ag-user@gmail.com",
							"name":  "AG One",
							"tags":  []string{"高速"},
							"token": map[string]any{
								"refresh_token": "1//ag-refresh-token-1",
								"access_token":  "ya29.ag-access-1",
							},
							"quota": map[string]any{
								"subscription_tier": "ULTRA",
								"models": []any{
									map[string]any{"name": "gemini-2.5-pro", "percentage": 90},
									map[string]any{"name": "claude-sonnet-4", "percentage": 65},
								},
							},
						},
					},
				},
				"antigravity_ide": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":         "ag-user@gmail.com",
							"refresh_token": "1//ag-refresh-token-1",
							"tags":          []string{"IDE同步"},
						},
					},
				},
				"workbuddy": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email": "wb-user@qq.com",
							"uid":   "wb_uid_99",
							"tags":  []string{"签到"},
							"auth_raw": map[string]any{
								"accessToken":  "wb-access-raw",
								"refreshToken": "wb-refresh-raw",
							},
							"profile_raw": map[string]any{
								"uid":      "wb_uid_99",
								"nickname": "WB测试",
							},
						},
					},
				},
				"trae_cn": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":   "trae-cn@example.com",
							"user_id": "tr_1",
							"tags":    []string{"国内"},
							"trae_auth_raw": map[string]any{
								"token": "tr-access-cn",
							},
						},
					},
				},
				"qoder_cn": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email": "qoder-cn@example.com",
							"tags":  []string{"QCN"},
							"auth_user_info_raw": map[string]any{
								"id":           "qd_1",
								"email":        "qoder-cn@example.com",
								"token":        "qd-access-cn",
								"login_source": "qoder_cn",
							},
						},
					},
				},
				"kiro": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":          "kiro-user@example.com",
							"idc_region":     "us-east-1",
							"client_id_hash": "0123456789abcdef0123456789abcdef01234567",
							"tags":           []string{"AWS"},
							"kiro_auth_token_raw": map[string]any{
								"accessToken":  "kiro-at-1",
								"refreshToken": "kiro-rt-1",
							},
						},
					},
				},
				"cursor": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":           "cursor-user@example.com",
							"membership_type": "pro",
							"access_token":    "user_abc::cursor-jwt-token",
							"tags":            []string{"PRO"},
							"cursor_auth_raw": map[string]any{"email": "cursor-user@example.com"},
						},
					},
				},
				"unknown_tool": map[string]any{
					"exported_data": []any{map[string]any{"email": "x@y.com"}},
				},
			},
		},
		"config": map[string]any{
			"account_groups": []any{
				map[string]any{
					"name":        "AG核心组",
					"accountRefs": []any{map[string]any{"email": "ag-user@gmail.com"}},
				},
			},
			"codex_account_groups": []any{
				map[string]any{
					"name":        "Codex主力组",
					"accountRefs": []any{map[string]any{"email": "codex-user@example.com"}},
				},
			},
			"platform_account_groups": map[string]any{
				"workbuddy": []any{
					map[string]any{
						"name":        "WB签到组",
						"accountRefs": []any{map[string]any{"uid": "wb_uid_99"}},
					},
				},
			},
		},
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	prev, err := rt.Transfer.PreviewImportBytes(ctx, "cockpit-export.json", raw, "", "")
	if err != nil {
		t.Fatalf("preview import: %v", err)
	}
	if prev.DetectedFormat != "cockpit-tools.data-transfer" {
		t.Fatalf("unexpected format: %s", prev.DetectedFormat)
	}
	// 7 platforms (antigravity + antigravity_ide deduped into 1)
	if prev.TotalAccounts != 7 {
		t.Fatalf("expected 7 deduped accounts across 7 platforms, got %d (platforms=%+v)", prev.TotalAccounts, prev.Platforms)
	}
	if prev.GroupCount != 3 {
		t.Fatalf("expected 3 groups, got %d", prev.GroupCount)
	}
	if len(prev.SkippedPlatforms) != 1 || prev.SkippedPlatforms[0].Platform != "unknown_tool" {
		t.Fatalf("expected 1 skipped platform unknown_tool, got %+v", prev.SkippedPlatforms)
	}

	commit, err := rt.Transfer.CommitImport(ctx, spi.ImportCommitInput{
		PreviewID:    prev.PreviewID,
		ImportGroups: true,
		RefreshAfter: false,
	})
	if err != nil {
		t.Fatalf("commit import: %v", err)
	}
	if commit.ImportedCount != 7 || commit.GroupCount != 3 {
		t.Fatalf("unexpected commit result: %+v", commit)
	}

	// Verify Antigravity dedupe merged tags + bound group + parsed buckets
	agSnap, err := rt.BuildPlatformSnapshot(ctx, "antigravity")
	if err != nil || len(agSnap.Accounts) != 1 {
		t.Fatalf("antigravity snapshot mismatch: len=%d err=%v", len(agSnap.Accounts), err)
	}
	agAcc := agSnap.Accounts[0]
	if agAcc.GroupID == "" {
		t.Fatalf("expected antigravity account bound to AG核心组")
	}
	if len(agAcc.Tags) != 2 {
		t.Fatalf("expected merged tags [高速, IDE同步], got %+v", agAcc.Tags)
	}
	if len(agAcc.Quota) == 0 {
		t.Fatalf("expected antigravity quota preserved")
	}

	// Verify Codex group + quota + notes
	cxSnap, err := rt.BuildPlatformSnapshot(ctx, "codex")
	if err != nil || len(cxSnap.Accounts) != 1 || cxSnap.Accounts[0].GroupID == "" || cxSnap.Accounts[0].Notes != "codex note" {
		t.Fatalf("codex account mismatch: %+v", cxSnap.Accounts)
	}

	// Verify WorkBuddy nested auth_raw + group by uid
	wbSnap, err := rt.BuildPlatformSnapshot(ctx, "workbuddy")
	if err != nil || len(wbSnap.Accounts) != 1 || wbSnap.Accounts[0].GroupID == "" {
		t.Fatalf("workbuddy account mismatch: %+v", wbSnap.Accounts)
	}

	// Verify Trae CN variant & Qoder CN channel
	trSnap, _ := rt.BuildPlatformSnapshot(ctx, "trae")
	if len(trSnap.Accounts) != 1 || trSnap.Accounts[0].PartitionKey != "trae_cn" {
		t.Fatalf("trae_cn partition mismatch: %+v", trSnap.Accounts)
	}
	qdSnap, _ := rt.BuildPlatformSnapshot(ctx, "qoder")
	if len(qdSnap.Accounts) != 1 || qdSnap.Accounts[0].PartitionKey != "qoder_cn" {
		t.Fatalf("qoder_cn partition mismatch: %+v", qdSnap.Accounts)
	}
}

func TestCockpitToolsZipAccountsFolderImport(t *testing.T) {
	rt := newTestFullAIRuntime(t)
	ctx := context.Background()

	zipBytes := buildTestCockpitZip(t, map[string]any{
		"accounts/codex.json": []any{
			map[string]any{
				"email":         "zip-codex@example.com",
				"access_token":  "zip-cx-at",
				"refresh_token": "zip-cx-rt",
			},
		},
		"accounts/antigravity.json": []any{
			map[string]any{
				"email":         "zip-ag@gmail.com",
				"refresh_token": "1//zip-ag-rt",
			},
		},
		"accounts/trae_solo_cn.json": []any{
			map[string]any{
				"email":        "zip-solo@example.com",
				"access_token": "zip-tr-at",
			},
		},
		"accounts/other_vendor.json": []any{
			map[string]any{"email": "other@example.com"},
		},
	})

	// Even if a single platformHint is erroneously passed, accounts/<stem>.json must resolve each platform accurately
	prev, err := rt.Transfer.PreviewImportBytes(ctx, "cockpit-backup.zip", zipBytes, "antigravity", "")
	if err != nil {
		t.Fatalf("preview zip: %v", err)
	}
	if prev.DetectedFormat != "cockpit-tools.auto-backup-archive" {
		t.Fatalf("unexpected format: %s", prev.DetectedFormat)
	}
	if prev.TotalAccounts != 3 {
		t.Fatalf("expected 3 accounts from zip, got %d (%+v)", prev.TotalAccounts, prev.Platforms)
	}
	if len(prev.SkippedPlatforms) != 1 || prev.SkippedPlatforms[0].Platform != "other_vendor" {
		t.Fatalf("expected skipped other_vendor, got %+v", prev.SkippedPlatforms)
	}

	commit, err := rt.Transfer.CommitImport(ctx, spi.ImportCommitInput{
		PreviewID:    prev.PreviewID,
		ImportGroups: true,
	})
	if err != nil || commit.ImportedCount != 3 {
		t.Fatalf("commit zip failed: res=%+v err=%v", commit, err)
	}
	trSnap, _ := rt.BuildPlatformSnapshot(ctx, "trae")
	if len(trSnap.Accounts) != 1 || trSnap.Accounts[0].PartitionKey != "trae_solo_cn" {
		t.Fatalf("expected trae_solo_cn partition, got %+v", trSnap.Accounts)
	}
}

func TestCockpitToolsNewPlatformsMultiImportIsolation(t *testing.T) {
	rt := newTestFullAIRuntime(t)
	ctx := context.Background()

	zipBytes := buildTestCockpitZip(t, map[string]any{
		"accounts/github_copilot.json": []any{
			map[string]any{
				"github_login":        "octocat-dev",
				"github_access_token": "ghu_copilot_token_1",
				"copilot_plan":        "pro",
			},
		},
		"accounts/windsurf.json": []any{
			map[string]any{
				"email":             "ws-devin@example.com",
				"windsurf_api_key":  "sk-ws-key-1",
				"devin_auth1_token": "devin-jwt-1",
			},
		},
		"accounts/zed.json": []any{
			map[string]any{
				"user_id": "zed-u-1",
				"github_login": "zeddev",
				"token":   "zed-cred-1",
			},
		},
		"accounts/grok.json": []any{
			map[string]any{
				"email":          "grok@x.ai",
				"access_token":   "grok-at-1",
				"oidc_client_id": "grok-cli",
			},
		},
		"accounts/codebuddy_cn.json": []any{
			map[string]any{
				"email":        "cb-cn@qq.com",
				"uid":          "cb_cn_1",
				"access_token": "cb-cn-at-1",
			},
		},
		"accounts/codebuddy.json": []any{
			map[string]any{
				"email":        "cb-gl@example.com",
				"uid":          "cb_gl_1",
				"access_token": "cb-gl-at-1",
				"domain":       "www.codebuddy.ai",
			},
		},
		"accounts/workbuddy_ai.json": []any{
			map[string]any{
				"email":        "wb-intl@workbuddy.ai",
				"uid":          "wb_intl_1",
				"access_token": "wb-intl-at-1",
			},
		},
		"accounts/zcode.json": []any{
			map[string]any{
				"provider":        "zai",
				"email":           "zcode-zai@example.com",
				"access_token":    "zcode-zai-at-1",
				"zcode_jwt_token": "zcode-zai-jwt-1",
			},
			map[string]any{
				"provider":        "bigmodel",
				"email":           "zcode-bm@example.com",
				"access_token":    "zcode-bm-at-1",
				"zcode_jwt_token": "zcode-bm-jwt-1",
			},
		},
		"accounts/minimax_code.json": []any{
			map[string]any{
				"email":         "mm-cn@example.com",
				"uid":           "mm_cn_1",
				"region":        "cn",
				"access_token":  "mm-cn-at-1",
				"refresh_token": "mm-cn-rt-1",
			},
			map[string]any{
				"email":         "mm-en@example.com",
				"uid":           "mm_en_1",
				"region":        "en",
				"access_token":  "mm-en-at-1",
				"refresh_token": "mm-en-rt-1",
			},
		},
	})

	prev, err := rt.Transfer.PreviewImportBytes(ctx, "cockpit-new-platforms.zip", zipBytes, "", "")
	if err != nil {
		t.Fatalf("preview new platforms zip: %v", err)
	}
	if prev.TotalAccounts != 11 {
		t.Fatalf("expected 11 accounts across new & dual-partition platforms, got %d (platforms=%+v skipped=%+v)", prev.TotalAccounts, prev.Platforms, prev.SkippedPlatforms)
	}

	commit, err := rt.Transfer.CommitImport(ctx, spi.ImportCommitInput{PreviewID: prev.PreviewID})
	if err != nil || commit.ImportedCount != 11 {
		t.Fatalf("commit failed: res=%+v err=%v", commit, err)
	}

	assertCount := func(platform string, want int) []spi.PublicAccountEnvelope {
		t.Helper()
		snap, sErr := rt.BuildPlatformSnapshot(ctx, platform)
		if sErr != nil {
			t.Fatalf("snapshot %s: %v", platform, sErr)
		}
		if len(snap.Accounts) != want {
			t.Fatalf("platform %s expected %d accounts, got %d", platform, want, len(snap.Accounts))
		}
		return snap.Accounts
	}

	assertCount("copilot", 1)
	assertCount("windsurf", 1)
	assertCount("zed", 1)
	assertCount("grok", 1)
	cbAccs := assertCount("codebuddy", 2)
	cbParts := map[string]bool{cbAccs[0].PartitionKey: true, cbAccs[1].PartitionKey: true}
	if !cbParts["codebuddy_cn"] || !cbParts["codebuddy"] {
		t.Fatalf("codebuddy partitions mismatch: %+v", cbParts)
	}
	wbAccs := assertCount("workbuddy", 1)
	if wbAccs[0].PartitionKey != "workbuddy_ai" {
		t.Fatalf("expected workbuddy_ai partition, got %q", wbAccs[0].PartitionKey)
	}
	zcAccs := assertCount("zcode", 2)
	zcParts := map[string]bool{zcAccs[0].PartitionKey: true, zcAccs[1].PartitionKey: true}
	if !zcParts["zai"] || !zcParts["bigmodel"] {
		t.Fatalf("zcode partitions mismatch: %+v", zcParts)
	}
	mmAccs := assertCount("minimaxcode", 2)
	mmParts := map[string]bool{mmAccs[0].PartitionKey: true, mmAccs[1].PartitionKey: true}
	if !mmParts["cn"] || !mmParts["en"] {
		t.Fatalf("minimaxcode partitions mismatch: %+v", mmParts)
	}
}

func makeFakeClerkJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	raw, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal jwt claims: %v", err)
	}
	return hdr + "." + base64.RawURLEncoding.EncodeToString(raw) + ".sig"
}

func TestCockpitToolsAll15PlatformsEndToEndImport(t *testing.T) {
	rt := newTestFullAIRuntime(t)
	ctx := context.Background()

	clerkJWT := makeFakeClerkJWT(t, map[string]any{
		"sub":   "user_2t3all16",
		"sid":   "sess_9t3all16",
		"email": "t3-all16@example.com",
		"exp":   2000000000,
	})

	payload := map[string]any{
		"schema":      "cockpit-tools.data-transfer",
		"version":     1,
		"exported_at": "2026-12-07T12:00:00Z",
		"accounts": map[string]any{
			"platforms": map[string]any{
				"codex": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email": "all16-codex@example.com",
							"tokens": map[string]any{
								"access_token":  "cx-at-16",
								"refresh_token": "cx-rt-16",
							},
						},
					},
				},
				"antigravity": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email": "all16-ag@gmail.com",
							"token": map[string]any{"refresh_token": "1//ag-rt-16"},
						},
					},
				},
				"workbuddy": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email": "all16-wb@qq.com",
							"uid":   "wb_16",
							"auth_raw": map[string]any{
								"accessToken":  "wb-at-16",
								"refreshToken": "wb-rt-16",
							},
						},
					},
				},
				"trae_cn": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":         "all16-trae@example.com",
							"user_id":       "tr_16",
							"trae_auth_raw": map[string]any{"token": "tr-at-16"},
						},
					},
				},
				"qoder_cn": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email": "all16-qoder@example.com",
							"auth_user_info_raw": map[string]any{
								"id":           "qd_16",
								"email":        "all16-qoder@example.com",
								"token":        "qd-at-16",
								"login_source": "qoder_cn",
							},
						},
					},
				},
				"kiro": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":      "all16-kiro@example.com",
							"idc_region": "us-east-1",
							"kiro_auth_token_raw": map[string]any{
								"accessToken":  "kiro-at-16",
								"refreshToken": "kiro-rt-16",
							},
						},
					},
				},
				"cursor": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":           "all16-cursor@example.com",
							"membership_type": "pro",
							"access_token":    "user_16::cursor-jwt-16",
						},
					},
				},
				"github_copilot": map[string]any{
					"exported_data": []any{
						map[string]any{
							"github_login":        "all16-copilot",
							"github_access_token": "ghu_all16_copilot",
						},
					},
				},
				"windsurf": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":             "all16-ws@example.com",
							"windsurf_api_key":  "sk-ws-16",
							"devin_auth1_token": "devin-jwt-16",
						},
					},
				},
				"zed": map[string]any{
					"exported_data": []any{
						map[string]any{
							"user_id":      "zed_16",
							"github_login": "all16-zed",
							"token":        "zed-cred-16",
						},
					},
				},
				"grok": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":          "all16-grok@x.ai",
							"access_token":   "grok-at-16",
							"oidc_client_id": "grok-cli",
						},
					},
				},
				"codebuddy_cn": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":        "all16-cb@qq.com",
							"uid":          "cb_16",
							"access_token": "cb-at-16",
						},
					},
				},
				"zcode": map[string]any{
					"exported_data": []any{
						map[string]any{
							"provider":        "zai",
							"email":           "all16-zcode@example.com",
							"access_token":    "zcode-at-16",
							"zcode_jwt_token": "zcode-jwt-16",
						},
					},
				},
				"minimax_code": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":         "all16-mm@example.com",
							"uid":           "mm_16",
							"region":        "cn",
							"access_token":  "mm-at-16",
							"refresh_token": "mm-rt-16",
						},
					},
				},
				"t3_code": map[string]any{
					"exported_data": []any{
						map[string]any{
							"email":     "t3-all16@example.com",
							"name":      "T3 All16",
							"clerk_jwt": clerkJWT,
							"tags":      []string{"T3"},
						},
					},
				},
			},
		},
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal all-15 payload: %v", err)
	}
	prev, err := rt.Transfer.PreviewImportBytes(ctx, "cockpit-all-15.json", raw, "", "")
	if err != nil {
		t.Fatalf("preview all-15: %v", err)
	}
	if prev.TotalAccounts != 15 {
		t.Fatalf("expected 15 accounts across all 15 platforms, got %d (skipped=%+v platforms=%+v)", prev.TotalAccounts, prev.SkippedPlatforms, prev.Platforms)
	}
	if len(prev.SkippedPlatforms) != 0 {
		t.Fatalf("expected 0 skipped platforms, got %+v", prev.SkippedPlatforms)
	}

	commit, err := rt.Transfer.CommitImport(ctx, spi.ImportCommitInput{
		PreviewID:    prev.PreviewID,
		ImportGroups: true,
	})
	if err != nil || commit.ImportedCount != 15 {
		t.Fatalf("commit all-15 failed: res=%+v err=%v", commit, err)
	}

	all15 := []string{
		"codex", "antigravity", "workbuddy", "trae", "qoder", "kiro", "cursor",
		"copilot", "windsurf", "zed", "grok", "codebuddy", "zcode", "minimaxcode",
		"t3code",
	}
	for _, pid := range all15 {
		snap, sErr := rt.BuildPlatformSnapshot(ctx, pid)
		if sErr != nil {
			t.Fatalf("snapshot %s failed: %v", pid, sErr)
		}
		if len(snap.Accounts) != 1 {
			t.Fatalf("platform %s expected 1 imported account, got %d", pid, len(snap.Accounts))
		}
	}
}
