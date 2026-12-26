package webdav

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

// TestConnection 校验连接可达性并自动建立远端目录（含坚果云根目录自适应）。
func (r *Runtime) TestConnection(ctx context.Context, override *ConfigInput) (TestConnectionResult, error) {
	if !r.beginOperation("testing") {
		return TestConnectionResult{}, errors.New(i18n.T("webdav.taskBusy"))
	}
	defer r.endOperation()

	cfg, pass, _, err := r.resolveCredentials(override)
	if err != nil {
		return TestConnectionResult{}, err
	}
	baseURL, remoteDir, targetDirURL, err := resolveTargetURLs(cfg.URL, cfg.RemoteDir)
	if err != nil {
		return TestConnectionResult{}, err
	}
	if err = verifyRootEndpoint(ctx, r.client, cfg.Username, pass, baseURL, remoteDir != ""); err != nil {
		return TestConnectionResult{}, err
	}

	effectiveDir := remoteDir
	effectiveTargetURL := targetDirURL
	if remoteDir != "" {
		effectiveDir, err = ensureRemoteDirectory(ctx, r.client, cfg.Username, pass, baseURL, remoteDir)
		if err != nil {
			return TestConnectionResult{}, err
		}
		if effectiveDir != remoteDir && override == nil {
			effectiveTargetURL = baseURL + "/" + encodeRemoteDirPath(effectiveDir)
			r.mu.Lock()
			r.config.RemoteDir = effectiveDir
			_ = r.saveConfigLocked(ctx)
			r.mu.Unlock()
		} else if effectiveDir != remoteDir {
			effectiveTargetURL = baseURL + "/" + encodeRemoteDirPath(effectiveDir)
		}
	}

	return TestConnectionResult{
		OK:           true,
		BaseURL:      baseURL,
		RemoteDir:    effectiveDir,
		TargetDirURL: effectiveTargetURL,
		Message:      formatConnectionSuccessMessage(remoteDir, effectiveDir, effectiveTargetURL),
	}, nil
}

func (r *Runtime) listBackupsInternal(ctx context.Context, cfg persistedConfig, pass string) ([]RemoteBackupItem, string, string, error) {
	baseURL, remoteDir, targetDirURL, err := resolveTargetURLs(cfg.URL, cfg.RemoteDir)
	if err != nil {
		return nil, "", "", err
	}
	resp, err := r.client.send(ctx, cfg.Username, pass, httpRequestSpec{
		URL:    targetDirURL + "/",
		Method: "PROPFIND",
		Headers: map[string]string{
			"Depth":        "1",
			"Content-Type": "application/xml; charset=utf-8",
		},
		Body: []byte(propfindListBody),
	})
	if err != nil {
		return nil, baseURL, remoteDir, err
	}
	if resp.Status == 404 {
		return []RemoteBackupItem{}, baseURL, remoteDir, nil
	}
	if !resp.OK && resp.Status != 207 {
		return nil, baseURL, remoteDir, buildHTTPError(resp)
	}
	return ParseWebdavPropfindXML(string(resp.BodyBytes), targetDirURL), baseURL, remoteDir, nil
}

// ListBackups 列举远端目录中的全部 MoteHalo 加密快照。
func (r *Runtime) ListBackups(ctx context.Context) ([]RemoteBackupItem, error) {
	if !r.beginOperation("listing") {
		return nil, errors.New(i18n.T("webdav.taskBusy"))
	}
	defer r.endOperation()

	cfg, pass, _, err := r.resolveCredentials(nil)
	if err != nil {
		return nil, err
	}
	items, _, _, err := r.listBackupsInternal(ctx, cfg, pass)
	return items, err
}

// UploadNow 立即打包加密并上传当前全量数据快照；若 force=false 且指纹未变化则智能跳过。
func (r *Runtime) UploadNow(ctx context.Context, force bool) (UploadResult, error) {
	if !r.beginOperation("uploading") {
		return UploadResult{}, errors.New(i18n.T("webdav.taskBusy"))
	}
	defer r.endOperation()
	return r.uploadInternal(ctx, force, time.Now())
}

func (r *Runtime) uploadInternal(ctx context.Context, force bool, now time.Time) (UploadResult, error) {
	cfg, pass, syncPass, err := r.resolveUploadCredentials(ctx)
	if err != nil {
		return UploadResult{}, err
	}
	archiveBytes, fingerprint, skipped, err := r.prepareUploadArchive(ctx, force, now, syncPass)
	if err != nil {
		r.recordSyncError(ctx, err)
		return UploadResult{}, err
	}
	if skipped {
		return UploadResult{
			Skipped: true,
			Message: i18n.T("webdav.skippedUnchanged"),
		}, nil
	}
	fileName := BuildBackupFileName(now)
	effectiveDir, err := r.putRemoteBackupArchive(ctx, cfg, pass, fileName, archiveBytes)
	if err != nil {
		r.recordSyncError(ctx, err)
		return UploadResult{}, err
	}
	return r.finalizeUploadSuccess(ctx, cfg, pass, effectiveDir, fileName, fingerprint, len(archiveBytes), now.UnixMilli()), nil
}

func (r *Runtime) resolveUploadCredentials(ctx context.Context) (persistedConfig, string, string, error) {
	cfg, pass, syncPass, err := r.resolveCredentials(nil)
	if err != nil {
		r.recordSyncError(ctx, err)
		return persistedConfig{}, "", "", err
	}
	if strings.TrimSpace(syncPass) == "" {
		err = errors.New(i18n.T("webdav.setSyncPassphraseFirst"))
		r.recordSyncError(ctx, err)
		return persistedConfig{}, "", "", err
	}
	if r.dataPort == nil {
		return persistedConfig{}, "", "", errors.New(i18n.T("webdav.bridgeNotReady"))
	}
	return cfg, pass, syncPass, nil
}

func (r *Runtime) prepareUploadArchive(ctx context.Context, force bool, now time.Time, syncPass string) ([]byte, string, bool, error) {
	portable, stats, err := r.dataPort.CollectPortableData()
	if err != nil {
		return nil, "", false, err
	}
	fingerprint, err := ComputePortableFingerprint(portable)
	if err != nil {
		return nil, "", false, err
	}

	r.mu.RLock()
	prevFingerprint := r.syncState.LastUploadedFingerprint
	r.mu.RUnlock()

	if !force && prevFingerprint != "" && prevFingerprint == fingerprint {
		r.mu.Lock()
		r.syncState.LastAutoSkipAt = now.UnixMilli()
		_ = r.saveSyncStateLocked(ctx)
		r.mu.Unlock()
		return nil, fingerprint, true, nil
	}

	bundle := SyncBundle{
		Format:      webdavBundleFormat,
		Version:     foundation.AppVersion(),
		ExportedAt:  now.UTC().Format(time.RFC3339),
		ExportedMs:  now.UnixMilli(),
		DeviceName:  r.deviceName,
		Fingerprint: fingerprint,
		Payload:     portable,
	}
	archiveBytes, err := PackEncryptedArchive(bundle, stats, syncPass)
	if err != nil {
		return nil, "", false, err
	}
	return archiveBytes, fingerprint, false, nil
}

func (r *Runtime) putRemoteBackupArchive(ctx context.Context, cfg persistedConfig, pass, fileName string, archiveBytes []byte) (string, error) {
	baseURL, remoteDir, _, err := resolveTargetURLs(cfg.URL, cfg.RemoteDir)
	if err != nil {
		return "", err
	}
	effectiveDir := remoteDir
	if remoteDir != "" {
		effectiveDir, err = ensureRemoteDirectory(ctx, r.client, cfg.Username, pass, baseURL, remoteDir)
		if err != nil {
			return "", err
		}
	}
	targetDirURL := baseURL
	if effectiveDir != "" {
		targetDirURL += "/" + encodeRemoteDirPath(effectiveDir)
	}
	putResp, err := r.client.send(ctx, cfg.Username, pass, httpRequestSpec{
		URL:     targetDirURL + "/" + url.PathEscape(fileName),
		Method:  http.MethodPut,
		Headers: map[string]string{"Content-Type": "application/octet-stream"},
		Body:    archiveBytes,
		Timeout: 60 * time.Second,
	})
	if err != nil {
		return "", err
	}
	if !putResp.OK && putResp.Status != 201 && putResp.Status != 204 {
		return "", buildHTTPError(putResp)
	}
	return effectiveDir, nil
}

func (r *Runtime) finalizeUploadSuccess(ctx context.Context, cfg persistedConfig, pass, effectiveDir, fileName, fingerprint string, sizeBytes int, nowMs int64) UploadResult {
	deletedExpired := r.cleanupExpiredRemoteBackups(ctx, persistedConfig{
		URL: cfg.URL, Username: cfg.Username, RemoteDir: effectiveDir, RetentionDays: cfg.RetentionDays,
	}, pass, fileName, nowMs)

	r.mu.Lock()
	if effectiveDir != "" {
		r.config.RemoteDir = effectiveDir
		_ = r.saveConfigLocked(ctx)
	}
	r.syncState.LastSyncAt = nowMs
	r.syncState.LastSyncStatus = "success"
	r.syncState.LastSyncError = ""
	r.syncState.LastUploadFileName = fileName
	r.syncState.LastUploadedFingerprint = fingerprint
	r.syncState.LastAutoSkipAt = 0
	r.remoteNotice = nil
	_ = r.saveSyncStateLocked(ctx)
	r.mu.Unlock()

	msg := i18n.T("webdav.uploaded", fileName)
	if len(deletedExpired) > 0 {
		msg = i18n.T("webdav.prunedSuffix", msg, len(deletedExpired))
	}
	if r.logger != nil {
		r.logger.Info("webdav", "%s", msg)
	}
	return UploadResult{
		Skipped:             false,
		FileName:            fileName,
		UploadedAt:          nowMs,
		SizeBytes:           int64(sizeBytes),
		RemoteDir:           effectiveDir,
		DeletedExpiredFiles: deletedExpired,
		Message:             msg,
	}
}

func (r *Runtime) cleanupExpiredRemoteBackups(ctx context.Context, cfg persistedConfig, pass, uploadedFile string, nowMs int64) []string {
	if cfg.RetentionDays <= 0 {
		return nil
	}
	cutoffMs := nowMs - int64(cfg.RetentionDays)*24*60*60*1000
	items, _, _, err := r.listBackupsInternal(ctx, cfg, pass)
	if err != nil {
		return nil
	}
	_, _, targetDirURL, err := resolveTargetURLs(cfg.URL, cfg.RemoteDir)
	if err != nil {
		return nil
	}
	var removed []string
	for _, it := range items {
		if it.FileName == uploadedFile {
			continue
		}
		ts := it.CreatedAt
		if ts == 0 {
			ts = it.LastModified
		}
		if ts <= 0 || ts >= cutoffMs {
			continue
		}
		delResp, delErr := r.client.send(ctx, cfg.Username, pass, httpRequestSpec{
			URL:    targetDirURL + "/" + url.PathEscape(it.FileName),
			Method: http.MethodDelete,
		})
		if delErr == nil && (delResp.OK || delResp.Status == 204 || delResp.Status == 404) {
			removed = append(removed, it.FileName)
		}
	}
	return removed
}

func (r *Runtime) downloadBackupBytes(ctx context.Context, cfg persistedConfig, pass, fileName string) ([]byte, error) {
	if !IsBackupFileName(fileName) {
		return nil, fmt.Errorf("%s", i18n.T("webdav.illegalBackupFileDownload", fileName))
	}
	_, _, targetDirURL, err := resolveTargetURLs(cfg.URL, cfg.RemoteDir)
	if err != nil {
		return nil, err
	}
	resp, err := r.client.send(ctx, cfg.Username, pass, httpRequestSpec{
		URL:     targetDirURL + "/" + url.PathEscape(fileName),
		Method:  http.MethodGet,
		Headers: map[string]string{"Accept": "application/octet-stream, application/zip, */*"},
		Timeout: 60 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, buildHTTPError(resp)
	}
	return resp.BodyBytes, nil
}

// PreviewRemoteBackup 下载云端快照、校验 manifest，并尝试用托管主密码或传入自定义密码解密预测差异。
func (r *Runtime) PreviewRemoteBackup(ctx context.Context, fileName, customPassphrase string) (RestorePreviewResult, error) {
	if !r.beginOperation("restoring") {
		return RestorePreviewResult{}, errors.New(i18n.T("webdav.taskBusy"))
	}
	defer r.endOperation()

	cfg, pass, vaultSyncPass, err := r.resolveCredentials(nil)
	if err != nil {
		return RestorePreviewResult{}, err
	}
	rawBytes, err := r.downloadBackupBytes(ctx, cfg, pass, fileName)
	if err != nil {
		return RestorePreviewResult{}, err
	}
	manifest, envRaw, err := InspectArchive(rawBytes)
	if err != nil {
		return RestorePreviewResult{}, err
	}

	res := RestorePreviewResult{
		FileName:  fileName,
		SizeBytes: int64(len(rawBytes)),
		Manifest:  manifest,
	}

	effectivePwd := strings.TrimSpace(customPassphrase)
	usedVault := false
	if effectivePwd == "" && strings.TrimSpace(vaultSyncPass) != "" {
		effectivePwd = strings.TrimSpace(vaultSyncPass)
		usedVault = true
	}
	if effectivePwd == "" {
		res.NeedsPassword = true
		return res, nil
	}

	bundle, decErr := DecryptArchivePayload(envRaw, effectivePwd)
	if decErr != nil {
		res.NeedsPassword = true
		res.DecryptError = decErr.Error()
		return res, nil
	}

	if r.dataPort != nil {
		mergeDiff, mErr := r.dataPort.DiffPortableData(bundle.Payload, "merge")
		if mErr == nil {
			res.MergeDiff = &mergeDiff
		}
		replaceDiff, rErr := r.dataPort.DiffPortableData(bundle.Payload, "replace")
		if rErr == nil {
			res.ReplaceDiff = &replaceDiff
		}
	}
	res.Unlocked = true
	res.AutoUnlockedVault = usedVault
	return res, nil
}

// ApplyRemoteRestore 下载、解密并将指定快照按 merge 或 replace 模式原子还原至本机。
func (r *Runtime) ApplyRemoteRestore(ctx context.Context, fileName, mode, customPassphrase string) (RestoreApplyResult, error) {
	if !r.beginOperation("restoring") {
		return RestoreApplyResult{}, errors.New(i18n.T("webdav.taskBusy"))
	}
	defer r.endOperation()

	if mode != "replace" {
		mode = "merge"
	}
	cfg, pass, vaultSyncPass, err := r.resolveCredentials(nil)
	if err != nil {
		return RestoreApplyResult{}, err
	}
	if r.dataPort == nil {
		return RestoreApplyResult{}, errors.New(i18n.T("webdav.bridgeNotReady"))
	}
	rawBytes, err := r.downloadBackupBytes(ctx, cfg, pass, fileName)
	if err != nil {
		return RestoreApplyResult{}, err
	}
	_, envRaw, err := InspectArchive(rawBytes)
	if err != nil {
		return RestoreApplyResult{}, err
	}

	effectivePwd := strings.TrimSpace(customPassphrase)
	if effectivePwd == "" {
		effectivePwd = strings.TrimSpace(vaultSyncPass)
	}
	bundle, err := DecryptArchivePayload(envRaw, effectivePwd)
	if err != nil {
		return RestoreApplyResult{}, err
	}

	diff, err := r.dataPort.ApplyPortableData(ctx, bundle.Payload, mode)
	if err != nil {
		return RestoreApplyResult{}, err
	}

	nowMs := time.Now().UnixMilli()
	r.mu.Lock()
	r.syncState.LastRestoreAt = nowMs
	r.syncState.LastRestoreFileName = fileName
	r.remoteNotice = nil
	_ = r.saveSyncStateLocked(ctx)
	r.mu.Unlock()

	if r.logger != nil {
		r.logger.Info("webdav", "%s", i18n.T("webdav.restored", mode, fileName))
	}
	return RestoreApplyResult{
		FileName: fileName,
		Mode:     mode,
		Diff:     diff,
	}, nil
}

// DeleteBackup 删除远端指定备份文件。
func (r *Runtime) DeleteBackup(ctx context.Context, fileName string) error {
	if !r.beginOperation("deleting") {
		return errors.New(i18n.T("webdav.taskBusy"))
	}
	defer r.endOperation()

	if !IsBackupFileName(fileName) {
		return fmt.Errorf("%s", i18n.T("webdav.illegalBackupFileDelete", fileName))
	}
	cfg, pass, _, err := r.resolveCredentials(nil)
	if err != nil {
		return err
	}
	_, _, targetDirURL, err := resolveTargetURLs(cfg.URL, cfg.RemoteDir)
	if err != nil {
		return err
	}
	resp, err := r.client.send(ctx, cfg.Username, pass, httpRequestSpec{
		URL:    targetDirURL + "/" + url.PathEscape(fileName),
		Method: http.MethodDelete,
	})
	if err != nil {
		return err
	}
	if !resp.OK && resp.Status != 204 && resp.Status != 404 {
		return buildHTTPError(resp)
	}
	return nil
}

// ExportOfflineDecryptor 下载指定云端快照的加密信封并在本地备份目录生成单文件零 CDN HTML 解密器。
func (r *Runtime) ExportOfflineDecryptor(ctx context.Context, fileName string) (string, error) {
	if !r.beginOperation("listing") {
		return "", errors.New(i18n.T("webdav.taskBusy"))
	}
	defer r.endOperation()

	cfg, pass, _, err := r.resolveCredentials(nil)
	if err != nil {
		return "", err
	}
	rawBytes, err := r.downloadBackupBytes(ctx, cfg, pass, fileName)
	if err != nil {
		return "", err
	}
	manifest, payloadRaw, err := InspectArchive(rawBytes)
	if err != nil {
		return "", err
	}
	envJSON, err := BuildOfflineEnvelopeJSON(payloadRaw, manifest.CreatedAt)
	if err != nil {
		return "", err
	}
	htmlDoc := persistence.BuildOfflineDecryptorHTML(string(envJSON))
	baseStem := strings.TrimSuffix(fileName, ".enc.zip")
	outPath := filepath.Join(r.paths.BackupsDir, baseStem+"-decryptor.html")
	if err = persistence.AtomicWriteFile(outPath, []byte(htmlDoc), 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}
