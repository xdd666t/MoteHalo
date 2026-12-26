package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
)

const maxImportSkippedSamples = 5

// PreviewImport 解析一个或多个文件 (.zip / .json) 或原始粘贴文本，委托各平台插件认领条目，零硬编码。
func (s *Service) PreviewImport(ctx context.Context, filePaths []string, rawText, platformHint, passphrase string) (spi.ImportPreviewResult, error) {
	pv := newPendingPreview()
	var labels []string

	for _, rawPath := range filePaths {
		clean := filepath.Clean(strings.TrimSpace(rawPath))
		if clean == "" {
			continue
		}
		info, err := os.Stat(clean)
		if err != nil || info.IsDir() {
			return spi.ImportPreviewResult{}, fmt.Errorf("%s", i18n.T("ai.transfer.readImportFileErr", i18n.Vars{"path": clean}))
		}
		if info.Size() > maxZipTotalBytes {
			return spi.ImportPreviewResult{}, fmt.Errorf("%s", i18n.T("ai.transfer.importFileTooLarge", i18n.Vars{"name": filepath.Base(clean)}))
		}
		data, err := os.ReadFile(clean)
		if err != nil {
			return spi.ImportPreviewResult{}, err
		}
		labels = append(labels, filepath.Base(clean))
		if needsPass, err := s.parseDataIntoPreview(data, filepath.Base(clean), platformHint, passphrase, pv); needsPass {
			return spi.ImportPreviewResult{
				DetectedFormat: EncryptedEnvelopeFormatV2, SourceLabel: filepath.Base(clean),
				Encrypted: true, NeedsPassphrase: true,
				Platforms: []spi.ImportPlatformPreview{},
			}, nil
		} else if err != nil {
			return spi.ImportPreviewResult{}, err
		}
	}

	if trimmed := strings.TrimSpace(rawText); trimmed != "" {
		labels = append(labels, i18n.T("ai.transfer.pastedTextLabel"))
		if needsPass, err := s.parseDataIntoPreview([]byte(trimmed), "paste.json", platformHint, passphrase, pv); needsPass {
			return spi.ImportPreviewResult{
				DetectedFormat: EncryptedEnvelopeFormatV2, SourceLabel: i18n.T("ai.transfer.encryptedBackupLabel"),
				Encrypted: true, NeedsPassphrase: true,
				Platforms: []spi.ImportPlatformPreview{},
			}, nil
		} else if err != nil {
			return spi.ImportPreviewResult{}, err
		}
	}

	s.dedupePreviewCommands(pv)
	if pv.totalCount() == 0 {
		return spi.ImportPreviewResult{}, errors.New(i18n.T("ai.transfer.noValidAccounts"))
	}
	pv.SourceLabel = strings.Join(labels, ", ")
	if pv.DetectedFormat == "" {
		pv.DetectedFormat = "auto"
	}
	s.storePreview(pv)
	return s.buildPreviewResult(ctx, pv), nil
}

func (s *Service) PreviewImportBytes(ctx context.Context, fileName string, data []byte, platformHint, passphrase string) (spi.ImportPreviewResult, error) {
	if len(data) == 0 {
		return spi.ImportPreviewResult{}, errors.New(i18n.T("ai.transfer.uploadEmpty"))
	}
	if int64(len(data)) > maxZipTotalBytes {
		return spi.ImportPreviewResult{}, errors.New(i18n.T("ai.transfer.uploadTooLarge"))
	}
	pv := newPendingPreview()
	cleanName := spi.NonEmptyOr(filepath.Base(strings.TrimSpace(fileName)), "upload.json")
	if needsPass, err := s.parseDataIntoPreview(data, cleanName, platformHint, passphrase, pv); needsPass {
		return spi.ImportPreviewResult{
			DetectedFormat: EncryptedEnvelopeFormatV2, SourceLabel: cleanName,
			Encrypted: true, NeedsPassphrase: true,
			Platforms: []spi.ImportPlatformPreview{},
		}, nil
	} else if err != nil {
		return spi.ImportPreviewResult{}, err
	}
	s.dedupePreviewCommands(pv)
	if pv.totalCount() == 0 {
		return spi.ImportPreviewResult{}, errors.New(i18n.T("ai.transfer.noValidAccounts"))
	}
	pv.SourceLabel = cleanName
	if pv.DetectedFormat == "" {
		pv.DetectedFormat = "auto"
	}
	s.storePreview(pv)
	return s.buildPreviewResult(ctx, pv), nil
}

func (s *Service) CommitImport(ctx context.Context, in spi.ImportCommitInput) (spi.ImportCommitResult, error) {
	pv := s.takePreview(in.PreviewID)
	if pv == nil {
		return spi.ImportCommitResult{}, errors.New(i18n.T("ai.transfer.previewExpired"))
	}
	allowPlat := make(map[string]bool)
	for _, p := range in.Platforms {
		allowPlat[strings.ToLower(strings.TrimSpace(p))] = true
	}

	groupCount, memberGroupByPlat, groupIDRemapByPlat := s.commitImportGroupsAndTags(ctx, pv, allowPlat, in.ImportGroups)
	imported, updated, skipped, skippedReasons, touched, importedIDsByPlat, summariesByPlat := s.commitImportAccounts(ctx, pv, allowPlat, in.ImportGroups, memberGroupByPlat, groupIDRemapByPlat)
	platformSummaries := s.orderImportPlatformSummaries(summariesByPlat)
	s.commitImportUsageMetadata(ctx, pv, allowPlat)

	if in.RefreshAfter && len(importedIDsByPlat) > 0 {
		s.host.TriggerRefreshAccounts(ctx, importedIDsByPlat)
	}
	return spi.ImportCommitResult{
		ImportedCount:     imported,
		UpdatedCount:      updated,
		GroupCount:        groupCount,
		SkippedCount:      skipped,
		SkippedReasons:    skippedReasons,
		Platforms:         touched,
		DetectedFormat:    pv.DetectedFormat,
		Encrypted:         pv.Encrypted,
		PlatformSummaries: platformSummaries,
		Overview:          s.host.BuildOverview(ctx),
	}, nil
}

func (s *Service) commitImportGroupsAndTags(ctx context.Context, pv *pendingPreview, allowPlat map[string]bool, importGroups bool) (int, map[string]map[string]string, map[string]map[string]string) {
	memberGroupByPlat := make(map[string]map[string]string)
	groupIDRemapByPlat := make(map[string]map[string]string)
	if !importGroups {
		return 0, memberGroupByPlat, groupIDRemapByPlat
	}
	groupCount := 0
	for _, g := range pv.Groups {
		if len(allowPlat) > 0 && !allowPlat[g.Platform] {
			continue
		}
		saved, err := s.repo.UpsertGroup(ctx, g.Platform, g.ID, g.Name)
		if err != nil {
			continue
		}
		groupCount++
		plat := strings.ToLower(strings.TrimSpace(saved.Platform))
		if oldID := strings.TrimSpace(g.ID); oldID != "" && saved.ID != "" && oldID != saved.ID {
			if groupIDRemapByPlat[plat] == nil {
				groupIDRemapByPlat[plat] = make(map[string]string)
			}
			groupIDRemapByPlat[plat][oldID] = saved.ID
			_, _ = s.repo.RebindOrphanGroupID(ctx, plat, oldID, saved.ID)
		}
		if len(g.MemberKeys) == 0 {
			continue
		}
		if memberGroupByPlat[g.Platform] == nil {
			memberGroupByPlat[g.Platform] = make(map[string]string)
		}
		for _, mk := range g.MemberKeys {
			if cleanKey := strings.ToLower(strings.TrimSpace(mk)); cleanKey != "" {
				memberGroupByPlat[g.Platform][cleanKey] = saved.ID
			}
		}
	}
	for _, t := range pv.Tags {
		if len(allowPlat) > 0 && !allowPlat[t.Platform] {
			continue
		}
		_, _ = s.repo.UpsertTag(ctx, t.Platform, t.ID, t.Name)
	}
	return groupCount, memberGroupByPlat, groupIDRemapByPlat
}

func (s *Service) commitImportAccounts(
	ctx context.Context,
	pv *pendingPreview,
	allowPlat map[string]bool,
	importGroups bool,
	memberGroupByPlat map[string]map[string]string,
	groupIDRemapByPlat map[string]map[string]string,
) (imported, updated, skipped int, skippedReasons []spi.ImportFailureSample, touched []string, importedIDsByPlat map[string][]string, summariesByPlat map[string]spi.ImportPlatformPreview) {
	importedIDsByPlat = make(map[string][]string)
	summariesByPlat = make(map[string]spi.ImportPlatformPreview)
	for plat, cmds := range pv.Commands {
		if len(allowPlat) > 0 && !allowPlat[plat] {
			skipped += len(cmds)
			if len(skippedReasons) < maxImportSkippedSamples {
				skippedReasons = append(skippedReasons, spi.ImportFailureSample{
					Platform: plat,
					Reason:   i18n.T("ai.transfer.skipPlatformFiltered", i18n.Vars{"platform": plat, "count": len(cmds)}),
				})
			}
			continue
		}
		touched = append(touched, plat)
		pNew, pUpdated, pSkip, pReasons, ids, samples := s.commitPlatformImportCommands(ctx, cmds, pv.RiskEvents, importGroups, memberGroupByPlat[plat], groupIDRemapByPlat[plat])
		imported += pNew
		updated += pUpdated
		skipped += pSkip
		for _, r := range pReasons {
			if len(skippedReasons) >= maxImportSkippedSamples {
				break
			}
			skippedReasons = append(skippedReasons, r)
		}
		if len(ids) > 0 {
			importedIDsByPlat[plat] = ids
		}
		if pNew+pUpdated > 0 {
			label := plat
			if plug, ok := s.host.Plugin(plat); ok {
				label = spi.NonEmptyOr(plug.Descriptor().DisplayName, plat)
			}
			summariesByPlat[plat] = spi.ImportPlatformPreview{
				Platform: plat, Label: label, Count: pNew + pUpdated, NewCount: pNew, MergeCount: pUpdated, Samples: samples,
			}
		}
		s.host.NotifyPlatformChanged(plat)
	}
	return imported, updated, skipped, skippedReasons, touched, importedIDsByPlat, summariesByPlat
}

func (s *Service) commitPlatformImportCommands(ctx context.Context, cmds []spi.UpsertAccountCmd, riskEvents map[string][]spi.PortableRiskEvent, importGroups bool, mMap, groupIDRemap map[string]string) (pNew, pUpdated, pSkip int, skipReasons []spi.ImportFailureSample, ids, samples []string) {
	seenIDs := make(map[string]bool, len(cmds))
	samples = make([]string, 0, 3)
	for _, cmd := range cmds {
		if !importGroups {
			cmd.GroupID = ""
		} else if gid := strings.TrimSpace(cmd.GroupID); gid != "" {
			if mapped := groupIDRemap[gid]; mapped != "" {
				cmd.GroupID = mapped
			}
		} else if len(mMap) > 0 {
			cmd.GroupID = matchCommandGroupID(cmd, mMap)
		}
		saved, isNew, err := s.repo.UpsertAccount(ctx, cmd)
		if err != nil {
			pSkip++
			if len(skipReasons) < maxImportSkippedSamples {
				skipReasons = append(skipReasons, spi.ImportFailureSample{
					Platform: cmd.Platform,
					Label:    spi.NonEmptyOr(cmd.DisplayName, spi.NonEmptyOr(cmd.Identity, cmd.ID)),
					Reason:   logging.RedactSecrets(err.Error()),
				})
			}
			continue
		}
		if evs := riskEvents[saved.Platform+"\x00"+saved.ID]; len(evs) > 0 {
			_ = s.repo.MergeSyncedAccountRiskEvents(ctx, saved.Platform, saved.ID, evs, false)
		}
		if saved.ID != "" && !seenIDs[saved.ID] {
			seenIDs[saved.ID] = true
			ids = append(ids, saved.ID)
		}
		if isNew {
			pNew++
		} else {
			pUpdated++
		}
		if len(samples) < 3 {
			if lbl := spi.NonEmptyOr(cmd.DisplayName, spi.NonEmptyOr(cmd.Identity, cmd.ID)); lbl != "" {
				samples = append(samples, lbl)
			}
		}
	}
	return pNew, pUpdated, pSkip, skipReasons, ids, samples
}

func (s *Service) orderImportPlatformSummaries(summariesByPlat map[string]spi.ImportPlatformPreview) []spi.ImportPlatformPreview {
	var out []spi.ImportPlatformPreview
	for _, plug := range s.host.AllPlugins() {
		id := plug.Descriptor().ID
		if sum, ok := summariesByPlat[id]; ok {
			out = append(out, sum)
			delete(summariesByPlat, id)
		}
	}
	for _, sum := range summariesByPlat {
		out = append(out, sum)
	}
	return out
}

func (s *Service) commitImportUsageMetadata(ctx context.Context, pv *pendingPreview, allowPlat map[string]bool) {
	if len(pv.UsagePrefs) > 0 {
		var filteredPrefs []spi.AccountUsagePref
		for _, pref := range pv.UsagePrefs {
			if len(allowPlat) == 0 || allowPlat[strings.ToLower(strings.TrimSpace(pref.Platform))] {
				filteredPrefs = append(filteredPrefs, pref)
			}
		}
		if len(filteredPrefs) > 0 {
			_ = s.repo.MergeAccountUsagePrefs(ctx, filteredPrefs, "merge")
		}
	}
	if len(pv.CalibrationBundle.Memories) > 0 || len(pv.CalibrationBundle.DeviceLedgers) > 0 ||
		len(pv.CalibrationBundle.WeeklyHistory) > 0 || len(pv.CalibrationBundle.OfficialShifts) > 0 {
		filtered := filterCalibrationBundleByPlatforms(pv.CalibrationBundle, allowPlat)
		s.importUsageCalibrationBundle(filtered, "merge", nil)
	}
}

func (s *Service) parseDataIntoPreview(data []byte, fileName, platformHint, passphrase string, pv *pendingPreview) (needsPass bool, err error) {
	if strings.HasSuffix(strings.ToLower(fileName), ".zip") || isZipMagic(data) {
		if zErr := s.parseCockpitZipIntoPreview(data, platformHint, passphrase, pv); zErr != nil {
			return false, zErr
		}
		return false, nil
	}
	return s.parseJSONPayload(data, platformHint, passphrase, pv)
}

func (s *Service) parseJSONPayload(raw []byte, platformHint, passphrase string, pv *pendingPreview) (needsPass bool, err error) {
	raw = bytesTrimBOM(raw)

	// 1. 加密信封 v2
	if plain, isEnc, needP, decErr := TryOpenEncryptedEnvelope(raw, passphrase); isEnc {
		if needP {
			return true, nil
		}
		if decErr != nil {
			return false, decErr
		}
		raw = plain
		pv.Encrypted = true
		pv.DetectedFormat = EncryptedEnvelopeFormatV2
	}

	// 2. 托管 Vault 备份信封
	var vaultWrap struct {
		Format      string `json:"format"`
		Compression string `json:"compression"`
		Sealed      string `json:"sealed"`
	}
	if json.Unmarshal(raw, &vaultWrap) == nil &&
		(vaultWrap.Format == "motehalo-ai-vault-v2" || vaultWrap.Format == "mote-ai-vault-v2") &&
		vaultWrap.Sealed != "" {
		plain := s.env.OpenSecret(vaultWrap.Sealed)
		if plain == "" {
			return false, errors.New(i18n.T("ai.transfer.vaultDecryptErr"))
		}
		if strings.EqualFold(vaultWrap.Compression, "gzip") {
			unpacked, gErr := persistence.GzipDecompress([]byte(plain), maxZipTotalBytes)
			if gErr != nil {
				return false, fmt.Errorf("%s", i18n.T("ai.transfer.vaultDecompressErr", i18n.Vars{"err": gErr}))
			}
			raw = unpacked
		} else {
			raw = []byte(plain)
		}
		pv.DetectedFormat = "motehalo-ai-vault-v2"
	}

	// 3. 标准 MoteHalo Bundle V2（兼容旧 mote.ai.bundle.v2）
	var bundle spi.PortableBundleV2
	if json.Unmarshal(raw, &bundle) == nil && (bundle.Schema == spi.BundleSchemaV2 || bundle.Schema == "mote.ai.bundle.v2") {
		pv.DetectedFormat = spi.BundleSchemaV2
		pv.ExportedAt = bundle.ExportedAt
		for _, g := range bundle.Groups {
			pv.Groups = append(pv.Groups, pendingImportGroup{Platform: g.Platform, ID: g.ID, Name: g.Name})
		}
		pv.Tags = append(pv.Tags, bundle.Tags...)
		pv.UsagePrefs = append(pv.UsagePrefs, bundle.AccountUsagePrefs...)
		pv.CalibrationBundle.Memories = append(pv.CalibrationBundle.Memories, bundle.UsageCalibrationMemories...)
		pv.CalibrationBundle.DeviceLedgers = append(pv.CalibrationBundle.DeviceLedgers, bundle.UsageDeviceCycleLedgers...)
		pv.CalibrationBundle.WeeklyHistory = append(pv.CalibrationBundle.WeeklyHistory, bundle.UsageWeeklyHistory...)
		pv.CalibrationBundle.OfficialShifts = append(pv.CalibrationBundle.OfficialShifts, bundle.UsageOfficialShifts...)
		for _, pa := range bundle.Accounts {
			var sealed string
			if len(pa.Credentials) > 0 && string(pa.Credentials) != "null" {
				sealed, _ = s.env.SealSecret(string(pa.Credentials))
			}
			cmd := spi.UpsertAccountCmd{
				ID: pa.ID, Platform: pa.Platform, Identity: pa.Identity, DisplayName: pa.DisplayName,
				PartitionKey: pa.PartitionKey, GroupID: pa.GroupID, Tags: pa.Tags, Notes: pa.Notes,
				Status: pa.Status, RequiresReauth: pa.RequiresReauth,
				ReauthReason: pa.ReauthReason, QuotaError: pa.QuotaError,
				CredentialsSealed: sealed, Payload: pa.Payload, Quota: pa.Quota,
				CreatedAt: pa.CreatedAt, LastUsedAt: pa.LastUsedAt,
				LastSwitchedAt: pa.LastSwitchedAt, LastRefreshedAt: pa.LastRefreshedAt,
				MetadataUpdatedAt: pa.MetadataUpdatedAt,
			}
			if len(pa.RiskEvents) > 0 {
				pv.RiskEvents[strings.ToLower(strings.TrimSpace(pa.Platform))+"\x00"+strings.TrimSpace(pa.ID)] = pa.RiskEvents
			}
			pv.Commands[pa.Platform] = append(pv.Commands[pa.Platform], cmd)
		}
		return false, nil
	}

	// 4. cockpit-tools 结构化迁移包（data-transfer / account-transfer / 含 platforms 映射）
	var root map[string]any
	if json.Unmarshal(raw, &root) == nil && len(root) > 0 {
		if s.parseCockpitStructuredRoot(root, pv) {
			return false, nil
		}
	}

	// 5. 第三方 JSON 对象 / 数组 / 按行 Token —— 交给各已注册 TransferCapable 插件认领解析
	items := extractRawCandidateMaps(raw)
	for _, item := range items {
		s.claimItemViaPlugins(item, platformHint, pv)
	}
	return false, nil
}

func (s *Service) claimItemViaPlugins(item map[string]any, hint string, pv *pendingPreview) bool {
	// 优先让与 hint 匹配的平台尝试认领（含平台别名）
	if matched, ok := s.resolvePluginByHint(hint); ok {
		if tc := spi.ResolveCapabilities(matched).Transfer.Transfer; tc != nil {
			if cmd, claimed, err := tc.ClaimImportItem(item, hint); claimed && err == nil {
				cmd.Platform = matched.Descriptor().ID
				pv.Commands[cmd.Platform] = append(pv.Commands[cmd.Platform], cmd)
				return true
			}
		}
	}
	for _, p := range s.host.AllPlugins() {
		if tc := spi.ResolveCapabilities(p).Transfer.Transfer; tc != nil {
			if cmd, claimed, err := tc.ClaimImportItem(item, hint); claimed && err == nil {
				cmd.Platform = p.Descriptor().ID
				pv.Commands[cmd.Platform] = append(pv.Commands[cmd.Platform], cmd)
				return true
			}
		}
	}
	return false
}

func extractRawCandidateMaps(raw []byte) []map[string]any {
	trimmed := bytesTrimBOM(raw)
	var arr []map[string]any
	if json.Unmarshal(trimmed, &arr) == nil && len(arr) > 0 {
		return arr
	}
	var single map[string]any
	if json.Unmarshal(trimmed, &single) == nil && len(single) > 0 {
		if sub, ok := single["accounts"].([]any); ok {
			out := make([]map[string]any, 0, len(sub))
			for _, v := range sub {
				if m, ok := v.(map[string]any); ok {
					out = append(out, m)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
		return []map[string]any{single}
	}
	// 按行原始文本 / token 逐行封装为 raw_line 交给插件认领
	var out []map[string]any
	for _, line := range strings.Split(strings.ReplaceAll(string(trimmed), "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(t), &m) == nil && len(m) > 0 {
			out = append(out, m)
		} else {
			out = append(out, map[string]any{"raw_token": t})
		}
	}
	return out
}

func bytesTrimBOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

func inferHintFromPath(entryName, fallback string) string {
	clean := filepath.ToSlash(strings.ToLower(strings.TrimSpace(entryName)))
	base := strings.TrimSuffix(filepath.Base(clean), ".json")
	if base != "" && base != "backup" && base != "accounts" && base != "export" && base != "data" {
		return base
	}
	if strings.TrimSpace(fallback) != "" {
		return fallback
	}
	parts := strings.Split(clean, "/")
	if len(parts) > 1 && parts[0] != "accounts" {
		return parts[0]
	}
	return ""
}

func newPendingPreview() *pendingPreview {
	return &pendingPreview{
		ID:         "imp_" + spi.RandomHex(8),
		CreatedAt:  time.Now(),
		Commands:   make(map[string][]spi.UpsertAccountCmd),
		RiskEvents: make(map[string][]spi.PortableRiskEvent),
	}
}

func (p *pendingPreview) totalCount() int {
	n := 0
	for _, list := range p.Commands {
		n += len(list)
	}
	return n
}

func (s *Service) storePreview(pv *pendingPreview) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, old := range s.previews {
		if now.Sub(old.CreatedAt) > previewTTL {
			delete(s.previews, id)
		}
	}
	if len(s.previews) >= maxPreviewCache {
		for id := range s.previews {
			delete(s.previews, id)
			break
		}
	}
	s.previews[pv.ID] = pv
}

func (s *Service) takePreview(id string) *pendingPreview {
	s.mu.Lock()
	defer s.mu.Unlock()
	pv := s.previews[id]
	delete(s.previews, id)
	return pv
}

func (s *Service) buildPreviewResult(ctx context.Context, pv *pendingPreview) spi.ImportPreviewResult {
	res := spi.ImportPreviewResult{
		PreviewID:        pv.ID,
		DetectedFormat:   pv.DetectedFormat,
		SourceLabel:      pv.SourceLabel,
		ExportedAt:       pv.ExportedAt,
		TotalAccounts:    pv.totalCount(),
		GroupCount:       len(pv.Groups),
		Platforms:        []spi.ImportPlatformPreview{},
		SkippedPlatforms: pv.Skipped,
		Warnings:         pv.Warnings,
	}
	for _, plug := range s.host.AllPlugins() {
		d := plug.Descriptor()
		cmds := pv.Commands[d.ID]
		if len(cmds) == 0 {
			continue
		}
		existing, _ := s.repo.ListAccounts(ctx, d.ID)
		existMap := make(map[string]bool, len(existing))
		for _, a := range existing {
			existMap[a.ID] = true
			if a.Identity != "" {
				existMap[strings.ToLower(a.Identity)] = true
			}
		}
		newCnt, mergeCnt := 0, 0
		samples := make([]string, 0, 3)
		for _, cmd := range cmds {
			if existMap[cmd.ID] || (cmd.Identity != "" && existMap[strings.ToLower(cmd.Identity)]) {
				mergeCnt++
			} else {
				newCnt++
			}
			if len(samples) < 3 {
				samples = append(samples, spi.NonEmptyOr(cmd.DisplayName, spi.NonEmptyOr(cmd.Identity, cmd.ID)))
			}
		}
		res.Platforms = append(res.Platforms, spi.ImportPlatformPreview{
			Platform: d.ID, Label: d.DisplayName, Count: len(cmds),
			NewCount: newCnt, MergeCount: mergeCnt, Samples: samples,
		})
	}
	return res
}
