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

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
)

func (r *Runtime) registerOpsRPC(reg contract.RPCRegistrar, deps RPCDeps) {
	r.registerInstanceRPC(reg)
	r.registerTransferAndBackupRPC(reg)
	r.registerUsageRPC(reg)
	r.registerUsageWindowAndHostRPC(reg, deps)
}

func (r *Runtime) registerInstanceRPC(reg contract.RPCRegistrar) {
	contract.Handle(reg, "ai.listInstances", func(ctx context.Context, p platformParam) ([]spi.ManagedInstance, error) {
		return r.Instances.List(ctx, p.Platform), nil
	})
	contract.Handle(reg, "ai.upsertInstance", func(ctx context.Context, in spi.ManagedInstanceInput) (spi.ManagedInstance, error) {
		return r.Instances.Upsert(ctx, in)
	})
	contract.Handle(reg, "ai.deleteInstance", func(ctx context.Context, p idParam) (map[string]any, error) {
		if err := r.Instances.Delete(ctx, p.ID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.cloneInstance", func(ctx context.Context, p struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}) (spi.ManagedInstance, error) {
		return r.Instances.Clone(ctx, p.ID, p.Name)
	})
	contract.Handle(reg, "ai.resetInstanceProfile", func(ctx context.Context, p struct {
		ID                  string `json:"id"`
		PreserveEditorPrefs bool   `json:"preserveEditorPrefs"`
	}) (map[string]any, error) {
		if err := r.Instances.ResetProfile(ctx, p.ID, p.PreserveEditorPrefs); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.preflightInstance", func(ctx context.Context, p struct {
		ID           string `json:"id"`
		ProbeNetwork bool   `json:"probeNetwork"`
	}) (spi.InstancePreflightReport, error) {
		return r.Instances.Preflight(ctx, p.ID, p.ProbeNetwork)
	})
	contract.Handle(reg, "ai.startInstance", func(ctx context.Context, p struct {
		ID               string `json:"id"`
		UnboundBootstrap bool   `json:"unboundBootstrap"`
	}) (spi.ManagedInstance, error) {
		return r.Instances.StartWithOptions(ctx, p.ID, p.UnboundBootstrap)
	})
	contract.Handle(reg, "ai.stopInstance", func(ctx context.Context, p struct {
		ID    string `json:"id"`
		Force bool   `json:"force"`
	}) (map[string]any, error) {
		if err := r.Instances.Stop(ctx, p.ID, p.Force); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.stopAllInstances", func(ctx context.Context, p struct {
		Platform string `json:"platform"`
		Force    bool   `json:"force"`
	}) (map[string]any, error) {
		return map[string]any{"stopped": r.Instances.StopAll(ctx, p.Platform, p.Force)}, nil
	})
	contract.Handle(reg, "ai.focusInstance", func(ctx context.Context, p idParam) (map[string]any, error) {
		focused, err := r.Instances.FocusWindow(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"focused": focused}, nil
	})
}

func (r *Runtime) registerTransferAndBackupRPC(reg contract.RPCRegistrar) {
	contract.Handle(reg, "ai.exportData", func(ctx context.Context, req spi.ExportRequest) (spi.ExportResult, error) {
		return r.Transfer.ExportData(ctx, req)
	})
	contract.Handle(reg, "ai.previewImport", func(ctx context.Context, p struct {
		FilePaths       []string `json:"filePaths"`
		FileName        string   `json:"fileName"`
		FileBytesBase64 string   `json:"fileBytesBase64"`
		RawText         string   `json:"rawText"`
		PlatformHint    string   `json:"platformHint"`
		Passphrase      string   `json:"passphrase"`
	}) (spi.ImportPreviewResult, error) {
		if strings.TrimSpace(p.FileBytesBase64) != "" {
			decoded, dErr := base64.StdEncoding.DecodeString(strings.TrimSpace(p.FileBytesBase64))
			if dErr != nil {
				return spi.ImportPreviewResult{}, fmt.Errorf("%s", i18n.T("ai.runtime.decodeUploadErr", i18n.Vars{"err": dErr}))
			}
			return r.Transfer.PreviewImportBytes(ctx, p.FileName, decoded, p.PlatformHint, p.Passphrase)
		}
		return r.Transfer.PreviewImport(ctx, p.FilePaths, p.RawText, p.PlatformHint, p.Passphrase)
	})
	contract.Handle(reg, "ai.importTokens", r.handleImportTokens)
	contract.Handle(reg, "ai.commitImport", func(ctx context.Context, in spi.ImportCommitInput) (spi.ImportCommitResult, error) {
		return r.Transfer.CommitImport(ctx, in)
	})
	contract.HandleNoParams(reg, "ai.listBackups", func(_ context.Context) (map[string]any, error) {
		dir, items := r.Transfer.ListBackups()
		return map[string]any{"backupDir": dir, "items": items}, nil
	})
	contract.Handle(reg, "ai.createBackup", func(ctx context.Context, p struct {
		Format     string `json:"format"`
		Passphrase string `json:"passphrase"`
	}) (spi.AutoBackupEntry, error) {
		return r.Transfer.CreateBackup(ctx, "manual", p.Format, p.Passphrase)
	})
	contract.Handle(reg, "ai.deleteBackup", func(_ context.Context, p struct {
		FileName string `json:"fileName"`
	}) (map[string]any, error) {
		if err := r.Transfer.DeleteBackup(p.FileName); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.HandleNoParams(reg, "ai.cleanupBackups", func(ctx context.Context) (map[string]any, error) {
		return map[string]any{"removed": r.Transfer.CleanupBackups(ctx)}, nil
	})
	contract.HandleNoParams(reg, "ai.openBackupDir", func(_ context.Context) (map[string]any, error) {
		dir := r.Transfer.BackupDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := foundation.OpenPath(dir); err != nil {
			return nil, err
		}
		return map[string]any{"dir": dir, "ok": true}, nil
	})
	reg.RegisterHTTPHandler("/api/ai/import/preview-upload", r.handlePreviewUploadHTTP(reg))
}

type importTokensReq struct {
	Platform      string `json:"platform"`
	RawText       string `json:"rawText"`
	PartitionKey  string `json:"partitionKey"`
	Passphrase    string `json:"passphrase"`
	ForcePlatform bool   `json:"forcePlatform"`
	RefreshAfter  bool   `json:"refreshAfter"`
}

func (r *Runtime) handleImportTokens(ctx context.Context, p importTokensReq) (spi.ImportCommitResult, error) {
	hint := ""
	if p.ForcePlatform || strings.TrimSpace(p.PartitionKey) != "" {
		hint = spi.NonEmptyOr(p.PartitionKey, p.Platform)
	}
	prev, err := r.Transfer.PreviewImport(ctx, nil, p.RawText, hint, p.Passphrase)
	if err != nil {
		return spi.ImportCommitResult{}, err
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
		return spi.ImportCommitResult{}, err
	}
	if len(platforms) > 0 && res.ImportedCount == 0 && res.UpdatedCount == 0 {
		return spi.ImportCommitResult{}, fmt.Errorf("%s", i18n.T("ai.runtime.importPlatformMismatch", i18n.Vars{"platform": platforms[0]}))
	}
	return res, nil
}

func (r *Runtime) handlePreviewUploadHTTP(reg contract.RPCRegistrar) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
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
			req.Header.Get("X-MoteHalo-File-Name"),
			body,
			req.Header.Get("X-MoteHalo-Import-Hint"),
			req.Header.Get("X-MoteHalo-Import-Passphrase"),
		)
		w.Header().Set("Content-Type", "application/json")
		if pErr != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": pErr.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	}
}

func (r *Runtime) registerUsageRPC(reg contract.RPCRegistrar) {
	contract.Handle(reg, "ai.getUsageSummaries", func(ctx context.Context, p struct {
		Platform  string `json:"platform"`
		ForceScan bool   `json:"forceScan"`
	}) (spi.UsageSummariesResponse, error) {
		return r.Usage.GetSummaries(ctx, p.Platform, p.ForceScan)
	})
	contract.Handle(reg, "ai.getUsageDashboard", func(ctx context.Context, q spi.UsageDashboardQuery) (spi.UsageDashboardResult, error) {
		return r.Usage.GetDashboard(ctx, q)
	})
	contract.Handle(reg, "ai.getUsageEvents", func(ctx context.Context, q spi.UsageEventsQuery) (spi.UsageEventsPage, error) {
		return r.Usage.GetEvents(ctx, q)
	})
	contract.Handle(reg, "ai.getUsagePricing", func(ctx context.Context, p platformParam) (spi.PricingState, error) {
		return r.Usage.GetPricing(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.getWeeklyBudgetHistory", func(ctx context.Context, p struct {
		Platform   string `json:"platform"`
		AccountKey string `json:"accountKey"`
	}) (spi.WeeklyBudgetHistoryResult, error) {
		return r.Usage.GetWeeklyBudgetHistory(ctx, p.Platform, p.AccountKey)
	})
	contract.Handle(reg, "ai.resetUsageCalibration", func(ctx context.Context, p struct {
		Platform   string `json:"platform"`
		AccountKey string `json:"accountKey"`
	}) (map[string]any, error) {
		removed, err := r.Usage.ResetAccountCalibration(ctx, p.Platform, p.AccountKey)
		if err != nil {
			return nil, err
		}
		return map[string]any{"removed": removed}, nil
	})
	contract.Handle(reg, "ai.refreshUsagePricing", func(ctx context.Context, p platformParam) (spi.PricingState, error) {
		return r.Usage.RefreshPricing(ctx, p.Platform)
	})
	contract.Handle(reg, "ai.triggerUsageScan", func(ctx context.Context, p struct {
		Platform     string `json:"platform"`
		ForceReparse bool   `json:"forceReparse"`
	}) (map[string]any, error) {
		if err := r.Usage.TriggerScan(ctx, p.Platform, p.ForceReparse); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.getAccountUsagePref", func(ctx context.Context, p struct {
		Platform   string `json:"platform"`
		AccountKey string `json:"accountKey"`
	}) (spi.AccountUsagePref, error) {
		return r.Usage.GetAccountUsagePref(ctx, p.Platform, p.AccountKey), nil
	})
	contract.Handle(reg, "ai.listAccountUsagePrefs", func(ctx context.Context, p platformParam) (map[string]spi.AccountUsagePref, error) {
		return r.Usage.ListAccountUsagePrefs(ctx, p.Platform), nil
	})
	contract.Handle(reg, "ai.setAccountUsagePref", func(ctx context.Context, patch spi.AccountUsagePrefPatch) (spi.AccountUsagePref, error) {
		return r.Usage.SetAccountUsagePref(ctx, patch)
	})
	contract.Handle(reg, "ai.getUsageRecoveryStatus", func(ctx context.Context, p struct {
		Scope string `json:"scope"`
	}) (spi.UsageRecoveryStatus, error) {
		return r.Usage.GetRecoveryStatus(ctx, p.Scope)
	})
	contract.Handle(reg, "ai.runUsageRecoveryScan", func(ctx context.Context, req spi.UsageRecoveryRunReq) (spi.UsageRecoveryRunResult, error) {
		return r.Usage.RunRecoveryScan(ctx, req)
	})
	contract.Handle(reg, "ai.dismissUsageRecoveryPrompt", func(ctx context.Context, p struct {
		Fingerprint string `json:"fingerprint"`
	}) (map[string]any, error) {
		if err := r.Usage.DismissRecoveryPrompt(ctx, p.Fingerprint); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.assignUnattributedUsage", func(ctx context.Context, p struct {
		Platform         string `json:"platform"`
		TargetAccountKey string `json:"targetAccountKey"`
	}) (spi.UsageRecoveryRunResult, error) {
		return r.Usage.AssignUnattributedEvents(ctx, p.Platform, p.TargetAccountKey)
	})
}

func (r *Runtime) registerUsageWindowAndHostRPC(reg contract.RPCRegistrar, deps RPCDeps) {
	contract.Handle(reg, "ai.openUsageWindow", func(_ context.Context, p contract.PlatformUsageWindowTarget) (map[string]any, error) {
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
	contract.HandleNoParams(reg, "ai.closeUsageWindow", func(_ context.Context) (map[string]any, error) {
		if deps.UsageWindowHost != nil {
			deps.UsageWindowHost.CloseUsageWindow()
		}
		return map[string]any{"ok": true}, nil
	})
	contract.HandleNoParams(reg, "ai.minimizeUsageWindow", func(_ context.Context) (map[string]any, error) {
		if deps.UsageWindowHost != nil {
			deps.UsageWindowHost.MinimizeUsageWindow()
		}
		return map[string]any{"ok": true}, nil
	})
	contract.HandleNoParams(reg, "ai.maximizeUsageWindow", func(_ context.Context) (map[string]any, error) {
		if deps.UsageWindowHost != nil {
			deps.UsageWindowHost.MaximizeUsageWindow()
		}
		return map[string]any{"ok": true}, nil
	})
	contract.Handle(reg, "ai.setTaskbarPopoverPlatform", func(ctx context.Context, p platformParam) (map[string]any, error) {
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
	contract.Handle(reg, "ai.focusMainWindow", func(_ context.Context, p platformParam) (map[string]any, error) {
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
