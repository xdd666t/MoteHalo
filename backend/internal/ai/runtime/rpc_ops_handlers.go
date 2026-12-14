package runtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
	"mote/backend/internal/core/foundation"
)

func (r *Runtime) registerOpsRPC(reg contract.RPCRegistrar, deps RPCDeps) {
	// --- 多开实例 ---
	reg.Register("ai.listInstances", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform string `json:"platform"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Instances.List(ctx, p.Platform), nil
	})
	reg.Register("ai.upsertInstance", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[spi.ManagedInstanceInput](raw)
		if err != nil {
			return nil, err
		}
		return r.Instances.Upsert(ctx, in)
	})
	reg.Register("ai.deleteInstance", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID string `json:"id"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if err = r.Instances.Delete(ctx, p.ID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.cloneInstance", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Instances.Clone(ctx, p.ID, p.Name)
	})
	reg.Register("ai.resetInstanceProfile", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID                  string `json:"id"`
			PreserveEditorPrefs bool   `json:"preserveEditorPrefs"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if err = r.Instances.ResetProfile(ctx, p.ID, p.PreserveEditorPrefs); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.preflightInstance", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID           string `json:"id"`
			ProbeNetwork bool   `json:"probeNetwork"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Instances.Preflight(ctx, p.ID, p.ProbeNetwork)
	})
	reg.Register("ai.startInstance", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID               string `json:"id"`
			UnboundBootstrap bool   `json:"unboundBootstrap"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Instances.StartWithOptions(ctx, p.ID, p.UnboundBootstrap)
	})
	reg.Register("ai.stopInstance", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID    string `json:"id"`
			Force bool   `json:"force"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if err = r.Instances.Stop(ctx, p.ID, p.Force); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.stopAllInstances", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, _ := contract.DecodeParams[struct {
			Platform string `json:"platform"`
			Force    bool   `json:"force"`
		}](raw)
		stopped := r.Instances.StopAll(ctx, p.Platform, p.Force)
		return map[string]any{"stopped": stopped}, nil
	})
	reg.Register("ai.focusInstance", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			ID string `json:"id"`
		}](raw)
		if err != nil {
			return nil, err
		}
		focused, err := r.Instances.FocusWindow(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"focused": focused}, nil
	})

	// --- 导入导出与定时加密备份 ---
	reg.Register("ai.exportData", func(ctx context.Context, raw json.RawMessage) (any, error) {
		req, err := contract.DecodeParams[spi.ExportRequest](raw)
		if err != nil {
			return nil, err
		}
		return r.Transfer.ExportData(ctx, req)
	})
	reg.Register("ai.previewImport", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			FilePaths       []string `json:"filePaths"`
			FileName        string   `json:"fileName"`
			FileBytesBase64 string   `json:"fileBytesBase64"`
			RawText         string   `json:"rawText"`
			PlatformHint    string   `json:"platformHint"`
			Passphrase      string   `json:"passphrase"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.FileBytesBase64) != "" {
			decoded, dErr := base64.StdEncoding.DecodeString(strings.TrimSpace(p.FileBytesBase64))
			if dErr != nil {
				return nil, fmt.Errorf("解码上传文件内容失败: %w", dErr)
			}
			return r.Transfer.PreviewImportBytes(ctx, p.FileName, decoded, p.PlatformHint, p.Passphrase)
		}
		return r.Transfer.PreviewImport(ctx, p.FilePaths, p.RawText, p.PlatformHint, p.Passphrase)
	})
	reg.Register("ai.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform      string `json:"platform"`
			RawText       string `json:"rawText"`
			PartitionKey  string `json:"partitionKey"`
			Passphrase    string `json:"passphrase"`
			ForcePlatform bool   `json:"forcePlatform"`
			RefreshAfter  bool   `json:"refreshAfter"`
		}](raw)
		if err != nil {
			return nil, err
		}
		hint := ""
		if p.ForcePlatform || strings.TrimSpace(p.PartitionKey) != "" {
			hint = spi.NonEmptyOr(p.PartitionKey, p.Platform)
		}
		prev, err := r.Transfer.PreviewImport(ctx, nil, p.RawText, hint, p.Passphrase)
		if err != nil {
			return nil, err
		}
		if prev.NeedsPassphrase {
			return spi.ImportCommitResult{
				DetectedFormat:  prev.DetectedFormat,
				Encrypted:       true,
				NeedsPassphrase: true,
			}, nil
		}
		var platforms []string
		if p.ForcePlatform {
			if target := strings.ToLower(strings.TrimSpace(p.Platform)); target != "" {
				platforms = []string{target}
			}
		}
		res, err := r.Transfer.CommitImport(ctx, spi.ImportCommitInput{
			PreviewID:    prev.PreviewID,
			Platforms:    platforms,
			ImportGroups: prev.GroupCount > 0,
			RefreshAfter: p.RefreshAfter,
		})
		if err != nil {
			return nil, err
		}
		if len(platforms) > 0 && res.ImportedCount == 0 && res.UpdatedCount == 0 {
			return nil, fmt.Errorf("未匹配到指定平台（%s）的有效账号凭据，请核对平台或分区选择", platforms[0])
		}
		return res, nil
	})
	reg.Register("ai.commitImport", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[spi.ImportCommitInput](raw)
		if err != nil {
			return nil, err
		}
		return r.Transfer.CommitImport(ctx, in)
	})
	reg.Register("ai.listBackups", func(_ context.Context, _ json.RawMessage) (any, error) {
		dir, items := r.Transfer.ListBackups()
		return map[string]any{"backupDir": dir, "items": items}, nil
	})
	reg.Register("ai.createBackup", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Format     string `json:"format"`
			Passphrase string `json:"passphrase"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Transfer.CreateBackup(ctx, "manual", p.Format, p.Passphrase)
	})
	reg.Register("ai.deleteBackup", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			FileName string `json:"fileName"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if err = r.Transfer.DeleteBackup(p.FileName); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.cleanupBackups", func(ctx context.Context, _ json.RawMessage) (any, error) {
		removed := r.Transfer.CleanupBackups(ctx)
		return map[string]any{"removed": removed}, nil
	})
	reg.Register("ai.openBackupDir", func(_ context.Context, _ json.RawMessage) (any, error) {
		dir := r.Transfer.BackupDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := foundation.OpenPath(dir); err != nil {
			return nil, err
		}
		return map[string]any{"dir": dir, "ok": true}, nil
	})
	reg.RegisterHTTPHandler("/api/ai/import/preview-upload", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !reg.CheckAuth(req) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, rErr := io.ReadAll(io.LimitReader(req.Body, 64*1024*1024+1))
		if rErr != nil {
			http.Error(w, rErr.Error(), http.StatusBadRequest)
			return
		}
		res, pErr := r.Transfer.PreviewImportBytes(
			req.Context(),
			req.Header.Get("X-Mote-File-Name"),
			body,
			req.Header.Get("X-Mote-Import-Hint"),
			req.Header.Get("X-Mote-Import-Passphrase"),
		)
		w.Header().Set("Content-Type", "application/json")
		if pErr != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": pErr.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})

	// --- 用量统计与独立弹窗 ---
	reg.Register("ai.getUsageSummaries", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform  string `json:"platform"`
			ForceScan bool   `json:"forceScan"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.GetSummaries(ctx, p.Platform, p.ForceScan)
	})
	reg.Register("ai.getUsageDashboard", func(ctx context.Context, raw json.RawMessage) (any, error) {
		q, err := contract.DecodeParams[spi.UsageDashboardQuery](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.GetDashboard(ctx, q)
	})
	reg.Register("ai.getUsageEvents", func(ctx context.Context, raw json.RawMessage) (any, error) {
		q, err := contract.DecodeParams[spi.UsageEventsQuery](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.GetEvents(ctx, q)
	})
	reg.Register("ai.getUsagePricing", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform string `json:"platform"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.GetPricing(ctx, p.Platform)
	})
	reg.Register("ai.getWeeklyBudgetHistory", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform   string `json:"platform"`
			AccountKey string `json:"accountKey"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.GetWeeklyBudgetHistory(ctx, p.Platform, p.AccountKey)
	})
	reg.Register("ai.resetUsageCalibration", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform   string `json:"platform"`
			AccountKey string `json:"accountKey"`
		}](raw)
		if err != nil {
			return nil, err
		}
		removed, err := r.Usage.ResetAccountCalibration(ctx, p.Platform, p.AccountKey)
		if err != nil {
			return nil, err
		}
		return map[string]any{"removed": removed}, nil
	})
	reg.Register("ai.refreshUsagePricing", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform string `json:"platform"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.RefreshPricing(ctx, p.Platform)
	})
	reg.Register("ai.triggerUsageScan", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform     string `json:"platform"`
			ForceReparse bool   `json:"forceReparse"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if err = r.Usage.TriggerScan(ctx, p.Platform, p.ForceReparse); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.getAccountUsagePref", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform   string `json:"platform"`
			AccountKey string `json:"accountKey"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.GetAccountUsagePref(ctx, p.Platform, p.AccountKey), nil
	})
	reg.Register("ai.listAccountUsagePrefs", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform string `json:"platform"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.ListAccountUsagePrefs(ctx, p.Platform), nil
	})
	reg.Register("ai.setAccountUsagePref", func(ctx context.Context, raw json.RawMessage) (any, error) {
		patch, err := contract.DecodeParams[spi.AccountUsagePrefPatch](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.SetAccountUsagePref(ctx, patch)
	})
	reg.Register("ai.getUsageRecoveryStatus", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, _ := contract.DecodeParams[struct {
			Scope string `json:"scope"`
		}](raw)
		return r.Usage.GetRecoveryStatus(ctx, p.Scope)
	})
	reg.Register("ai.runUsageRecoveryScan", func(ctx context.Context, raw json.RawMessage) (any, error) {
		req, err := contract.DecodeParams[spi.UsageRecoveryRunReq](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.RunRecoveryScan(ctx, req)
	})
	reg.Register("ai.dismissUsageRecoveryPrompt", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Fingerprint string `json:"fingerprint"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if err = r.Usage.DismissRecoveryPrompt(ctx, p.Fingerprint); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.assignUnattributedUsage", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform         string `json:"platform"`
			TargetAccountKey string `json:"targetAccountKey"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return r.Usage.AssignUnattributedEvents(ctx, p.Platform, p.TargetAccountKey)
	})
	reg.Register("ai.openUsageWindow", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[contract.PlatformUsageWindowTarget](raw)
		if err != nil {
			return nil, err
		}
		p.Platform = strings.ToLower(strings.TrimSpace(p.Platform))
		if deps.HidePopover != nil {
			deps.HidePopover()
		}
		if deps.UsageWindowHost == nil || deps.BaseURL == nil {
			return map[string]any{"standalone": false}, nil
		}
		standalone, err := deps.UsageWindowHost.OpenUsageWindow(deps.BaseURL(), p)
		if err != nil {
			return nil, err
		}
		return map[string]any{"standalone": standalone}, nil
	})
	reg.Register("ai.closeUsageWindow", func(_ context.Context, _ json.RawMessage) (any, error) {
		if deps.UsageWindowHost != nil {
			deps.UsageWindowHost.CloseUsageWindow()
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.minimizeUsageWindow", func(_ context.Context, _ json.RawMessage) (any, error) {
		if deps.UsageWindowHost != nil {
			deps.UsageWindowHost.MinimizeUsageWindow()
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.maximizeUsageWindow", func(_ context.Context, _ json.RawMessage) (any, error) {
		if deps.UsageWindowHost != nil {
			deps.UsageWindowHost.MaximizeUsageWindow()
		}
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.setTaskbarPopoverPlatform", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform string `json:"platform"`
		}](raw)
		if err != nil {
			return nil, err
		}
		plat := strings.ToLower(strings.TrimSpace(p.Platform))
		if deps.PersistTaskbarPlatform != nil {
			deps.PersistTaskbarPlatform(ctx, plat)
		}
		if deps.TaskbarHost != nil {
			deps.TaskbarHost.SelectPlatform(plat)
		}
		r.NotifyPopoverPlatform(plat)
		return map[string]any{"ok": true}, nil
	})
	reg.Register("ai.focusMainWindow", func(_ context.Context, raw json.RawMessage) (any, error) {
		p, err := contract.DecodeParams[struct {
			Platform string `json:"platform"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if deps.HidePopover != nil {
			deps.HidePopover()
		}
		if deps.FocusMainWindow != nil {
			if err := deps.FocusMainWindow(p.Platform); err != nil {
				return nil, err
			}
		}
		return map[string]any{"ok": true}, nil
	})
}
