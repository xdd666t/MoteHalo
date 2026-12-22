package antigravity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

func TestAntigravityWeeklyExhaustedGatingAndForbiddenNoRestore(t *testing.T) {
	nowMs := int64(1_800_000_000_000)

	// 1. isForbidden 绝不在本地把过期桶恢复为 100%
	qForb := &Quota{
		IsForbidden: true,
		Buckets: []QuotaBucket{
			{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 0, ResetAt: nowMs - 10_000, Exhausted: true},
			{Key: "gemini:weekly", Group: "gemini", Period: "weekly", Percentage: 0, ResetAt: nowMs - 10_000, Exhausted: true},
		},
	}
	effForb := computeEffectiveAntigravityBuckets(qForb, nowMs, false)
	if effForb[0].Percentage != 0 || effForb[1].Percentage != 0 {
		t.Fatalf("expected forbidden buckets never locally restored, got %+v", effForb)
	}

	// 2. 同组 weekly 耗尽且未到期时，已到期 5h 按官方口径独立回满 100%，但 weekly 仍保持 0% 且账号综合评分归零
	qBlocked := &Quota{
		Buckets: []QuotaBucket{
			{Key: "claude:5h", Group: "claude", Period: "5h", Percentage: 0, ResetAt: nowMs - 60_000, Exhausted: true},
			{Key: "claude:weekly", Group: "claude", Period: "weekly", Percentage: 0, ResetAt: nowMs + 86_400_000, Exhausted: true},
		},
	}
	effBlocked := computeEffectiveAntigravityBuckets(qBlocked, nowMs, false)
	if effBlocked[0].Percentage != 100 || effBlocked[1].Percentage != 0 {
		t.Fatalf("expected expired 5h to follow official 100%% while weekly stays 0%%, got %+v", effBlocked)
	}
	projBlocked := New().ProjectAccount(spi.StoredAccount{ID: "wk-0", Identity: "wk0@example.com", Quota: hostenv.MustMarshalJSON(qBlocked)}, nowMs)
	if projBlocked.Score != 0 || projBlocked.RemainingPct == nil || *projBlocked.RemainingPct != 0 {
		t.Fatalf("expected weekly-exhausted account scored at 0 with RemainingPct=0, got score=%.1f rem=%v", projBlocked.Score, projBlocked.RemainingPct)
	}

	// 3. 同组耗尽 weekly 到期恢复后，同步解除无 ResetAt 的被阻断 5h 桶
	qUnblocked := &Quota{
		Buckets: []QuotaBucket{
			{Key: "claude:5h", Group: "claude", Period: "5h", Percentage: 0, ResetAt: 0, Exhausted: true},
			{Key: "claude:weekly", Group: "claude", Period: "weekly", Percentage: 0, ResetAt: nowMs - 60_000, Exhausted: true},
		},
	}
	effUnblocked := computeEffectiveAntigravityBuckets(qUnblocked, nowMs, false)
	if effUnblocked[0].Percentage != 100 || effUnblocked[1].Percentage != 100 {
		t.Fatalf("expected weekly expiry to unblock 5h without resetAt, got %+v", effUnblocked)
	}
}

func TestAntigravityLoopbackDebugPortPreservationAndStderrRedaction(t *testing.T) {
	if got := extractSafeLoopbackDebugArgs([]string{"Antigravity.exe", "--remote-debugging-port=9222", "--remote-debugging-address=127.0.0.1"}, true); len(got) != 2 || got[0] != "--remote-debugging-port=9222" {
		t.Fatalf("expected loopback port+address preserved, got %v", got)
	}
	if got := extractSafeLoopbackDebugArgs([]string{"Antigravity.exe", "--remote-debugging-port=0"}, true); len(got) != 1 || got[0] != "--remote-debugging-port=0" {
		t.Fatalf("expected ephemeral port=0 (agy-powertools) preserved, got %v", got)
	}
	if got := extractSafeLoopbackDebugArgs([]string{"Antigravity.exe", "--remote-debugging-port", "0"}, true); len(got) != 1 || got[0] != "--remote-debugging-port=0" {
		t.Fatalf("expected space-separated port 0 preserved, got %v", got)
	}
	if got := extractSafeLoopbackDebugArgs([]string{"Antigravity.exe", "--remote-debugging-port=-1"}, true); got != nil {
		t.Fatalf("expected negative debug port rejected, got %v", got)
	}
	if got := extractSafeLoopbackDebugArgs([]string{"Antigravity.exe", "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=9222"}, true); got != nil {
		t.Fatalf("expected Composer temporary pair ignored on desktop, got %v", got)
	}
	if got := extractSafeLoopbackDebugArgs([]string{"Antigravity.exe", "--remote-debugging-port=9222", "--remote-debugging-address=0.0.0.0"}, true); got != nil {
		t.Fatalf("expected non-loopback address rejected, got %v", got)
	}
	if got := extractSafeLoopbackDebugArgs([]string{"Antigravity.exe", "--type=renderer", "--remote-debugging-port=9222"}, true); got != nil {
		t.Fatalf("expected child process ignored, got %v", got)
	}

	// stderr 脱敏与 auth required 检测
	_, cliErr := parseAgyCLIUsageOutput(nil, []byte("AGY_ERROR: failed via http://alice:secret@127.0.0.1:7890 with Bearer ya29.supersecrettoken12345"), false)
	if cliErr == nil || cliErr.Code != "ANTIGRAVITY_QUOTA_CLI_FAILED" || strings.Contains(cliErr.Message, "secret") || strings.Contains(cliErr.Message, "ya29.") {
		t.Fatalf("expected redacted CLI failure error, got %+v", cliErr)
	}
	_, authErr := parseAgyCLIUsageOutput(nil, []byte("Error: authentication required, please login again"), false)
	if authErr == nil || authErr.Code != "ANTIGRAVITY_QUOTA_AUTH_REQUIRED" {
		t.Fatalf("expected ANTIGRAVITY_QUOTA_AUTH_REQUIRED, got %+v", authErr)
	}
	if formatAntigravityDisplayTier("ULTRA LITE") != "ULTRA 5X" || formatAntigravityDisplayTier("ULTRA") != "ULTRA 20X" {
		t.Fatalf("unexpected tier formatting: %q / %q", formatAntigravityDisplayTier("ULTRA LITE"), formatAntigravityDisplayTier("ULTRA"))
	}
}

func TestAntigravityReconcileInstanceWriteback(t *testing.T) {
	p, rt, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "ag_wb_1", Platform: PlatformID, Identity: "alice@gmail.com",
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: "ya29.old", RefreshToken: "1//rt_old"}),
		Payload:           hostenv.MustMarshalJSON(Payload{TokenExpirySec: time.Now().Unix() + 100}),
	})
	if err != nil {
		t.Fatal(err)
	}

	prof := t.TempDir()
	tokPath := filepath.Join(prof, ".gemini", agFallbackFileName)
	_ = os.MkdirAll(filepath.Dir(tokPath), 0o700)

	// 1. 跨号邮箱不得写回
	otherRaw, _ := json.Marshal(map[string]any{
		"id_token_email": "bob@gmail.com",
		"token": map[string]any{
			"access_token": "ya29.other", "refresh_token": "1//rt_other",
			"expiry": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		},
	})
	_ = os.WriteFile(tokPath, otherRaw, 0o600)
	if p.ReconcileInstanceWriteback(ctx, prof, acc) {
		t.Fatalf("expected cross-account email writeback rejected")
	}

	// 2. 同账号续期 token 正确写回
	sameRaw, _ := json.Marshal(map[string]any{
		"id_token_email": "alice@gmail.com",
		"token": map[string]any{
			"access_token": "ya29.new", "refresh_token": "1//rt_new",
			"expiry": time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339),
		},
	})
	_ = os.WriteFile(tokPath, sameRaw, 0o600)
	if !p.ReconcileInstanceWriteback(ctx, prof, acc) {
		t.Fatalf("expected same-account rotated token writeback to succeed")
	}
	got, ok, _ := rt.Repo.GetAccount(ctx, PlatformID, acc.ID)
	if !ok || p.openCredentials(got).AccessToken != "ya29.new" || p.openCredentials(got).RefreshToken != "1//rt_new" {
		t.Fatalf("expected persisted rotated creds, got %+v", p.openCredentials(got))
	}
}

type agRecordingLauncher struct {
	hostenv.NoopClientLauncher
	runningImgs map[string]bool
	stoppedImgs [][]string
	launched    []string
	lastExe     string
	lastArgs    []string
}

func (l *agRecordingLauncher) IsAnyImageRunning(imgs []string) bool {
	for _, img := range imgs {
		if l.runningImgs[img] {
			return true
		}
	}
	return false
}

func (l *agRecordingLauncher) StopProcessTree(_ context.Context, imgs []string, _ []string, _ time.Duration) error {
	l.stoppedImgs = append(l.stoppedImgs, append([]string(nil), imgs...))
	for _, img := range imgs {
		delete(l.runningImgs, img)
	}
	return nil
}

func (l *agRecordingLauncher) LaunchDetachedWithEnv(exe string, args []string, _ []string, _ string) (int, error) {
	l.lastExe = exe
	l.launched = append(l.launched, exe)
	l.lastArgs = append([]string(nil), args...)
	return 4242, nil
}

func TestAntigravityPureLaunchAndSymmetricSyncIDERestore(t *testing.T) {
	p, rt, root := newTestAntigravityPlugin(t)
	rec := &agRecordingLauncher{runningImgs: map[string]bool{}}
	p.svc.Host.(*hostenv.Env).ProcLauncher = rec

	fakeDesk := filepath.Join(root, "Antigravity.exe")
	fakeIDE := filepath.Join(root, "Antigravity IDE.exe")
	for _, fp := range []string{fakeDesk, fakeIDE} {
		if err := os.WriteFile(fp, []byte("stub"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	gs := rt.Repo.GetGlobalSettings(ctx)
	gs.CustomClientPaths = map[string]string{PlatformID: fakeDesk, "antigravity_ide": fakeIDE}
	if err := rt.Repo.SaveGlobalSettings(ctx, gs); err != nil {
		t.Fatal(err)
	}

	// 1. 即使存在 agy-powertools 插件目录，也不自动注入 --remote-debugging-port=0，保持纯净启动
	pluginDir := filepath.Join(root, ".gemini", "config", "plugins", "agy-powertools")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), []byte(`{"name":"agy-powertools"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.LaunchClient(ctx, "desktop"); err != nil {
		t.Fatalf("LaunchClient pure: %v", err)
	}
	if len(rec.lastArgs) != 0 {
		t.Fatalf("expected pure launch with zero args, got %v", rec.lastArgs)
	}

	// 2. 显式捕获的回环调试端口参数仍应保留
	if err := p.launchClientWithArgs(ctx, "desktop", []string{"--remote-debugging-port=9222"}); err != nil {
		t.Fatalf("launchClientWithArgs preserved: %v", err)
	}
	if len(rec.lastArgs) != 1 || rec.lastArgs[0] != "--remote-debugging-port=9222" {
		t.Fatalf("expected preserved port 9222, got %v", rec.lastArgs)
	}

	// 3. syncIde=true 对称恢复：若切前 Desktop 与 IDE 均在运行，则双端停启并双端恢复
	swAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:       "ag_pt_sw",
		Platform: PlatformID,
		Identity: "pure@gmail.com",
		CredentialsSealed: p.sealCredentials(Credentials{
			AccessToken:  "ya29.fresh",
			RefreshToken: "1//rt_fresh",
		}),
		Payload: hostenv.MustMarshalJSON(Payload{TokenExpirySec: time.Now().Unix() + 3600}),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec.launched = nil
	rec.stoppedImgs = nil
	rec.lastArgs = nil
	rec.runningImgs = map[string]bool{"Antigravity.exe": true, "Antigravity IDE.exe": true}

	swRes, err := p.SwitchAccount(ctx, swAcc, spi.SwitchOptions{Target: "desktop"})
	if err != nil {
		t.Fatalf("SwitchAccount symmetric both: %v", err)
	}
	if !swRes.Restarted || len(rec.launched) != 2 || rec.launched[0] != fakeDesk || rec.launched[1] != fakeIDE {
		t.Fatalf("expected both desktop and IDE relaunched symmetrically, got restarted=%v launched=%v", swRes.Restarted, rec.launched)
	}
	if len(rec.lastArgs) != 0 {
		t.Fatalf("expected zero extra args on pure SwitchAccount restart, got %v", rec.lastArgs)
	}

	// 4. syncIde=true 且仅 Desktop 运行时，仅停启 Desktop、不顺手拉起 IDE
	rec.launched = nil
	rec.stoppedImgs = nil
	rec.runningImgs = map[string]bool{"Antigravity.exe": true}
	if _, err = p.SwitchAccount(ctx, swAcc, spi.SwitchOptions{Target: "desktop"}); err != nil {
		t.Fatalf("SwitchAccount desktop only: %v", err)
	}
	if len(rec.launched) != 1 || rec.launched[0] != fakeDesk {
		t.Fatalf("expected only desktop relaunched, got %v", rec.launched)
	}
}
