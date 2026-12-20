package transfer

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/i18n"
)

const (
	cockpitArchiveFormat         = "cockpit-tools.auto-backup-archive"
	cockpitDataTransferSchema    = "cockpit-tools.data-transfer"
	cockpitAccountTransferSchema = "cockpit-tools.account-transfer"
)

func (s *Service) resolvePluginByHint(hint string) (spi.PlatformPlugin, bool) {
	clean := strings.ToLower(strings.TrimSpace(hint))
	if clean == "" {
		return nil, false
	}
	plugins := s.host.AllPlugins()
	for _, p := range plugins {
		if strings.ToLower(p.Descriptor().ID) == clean {
			return p, true
		}
		if cc := spi.ResolveCapabilities(p).Transfer.CockpitImport; cc != nil {
			for _, alias := range cc.ImportAliases() {
				if strings.ToLower(strings.TrimSpace(alias)) == clean {
					return p, true
				}
			}
		}
	}
	for _, p := range plugins {
		if strings.HasPrefix(clean, strings.ToLower(p.Descriptor().ID)+"_") {
			return p, true
		}
	}
	return nil, false
}

func (s *Service) parseCockpitZipIntoPreview(data []byte, platformHint, passphrase string, pv *pendingPreview) error {
	entries, err := readZipJSONEntries(data)
	if err != nil {
		return err
	}
	byLower := make(map[string]zipJSONEntry, len(entries))
	for _, e := range entries {
		byLower[strings.ToLower(e.Name)] = e
	}

	pv.DetectedFormat = cockpitArchiveFormat
	if backupEntry, ok := byLower["backup.json"]; ok {
		if _, parseErr := s.parseJSONPayload(backupEntry.Raw, "", passphrase, pv); parseErr == nil && pv.totalCount() > 0 {
			pv.DetectedFormat = cockpitArchiveFormat
			return nil
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	for _, e := range entries {
		low := strings.ToLower(e.Name)
		if low == "backup.json" {
			continue
		}
		if strings.HasPrefix(low, "accounts/") && strings.HasSuffix(low, ".json") {
			stem := strings.TrimSuffix(filepath.Base(low), ".json")
			if _, ok := s.resolvePluginByHint(stem); ok {
				_, _ = s.parseJSONPayload(e.Raw, stem, passphrase, pv)
			} else {
				var arr []any
				if json.Unmarshal(bytesTrimBOM(e.Raw), &arr) == nil && len(arr) > 0 {
					pv.recordSkippedPlatform(stem, len(arr), i18n.T("ai.transfer.skippedPluginUnsupported"))
				}
			}
			continue
		}
		hint := inferHintFromPath(e.Name, platformHint)
		_, _ = s.parseJSONPayload(e.Raw, hint, passphrase, pv)
	}
	return nil
}

func (s *Service) parseCockpitStructuredRoot(root map[string]any, pv *pendingPreview) bool {
	schema := strings.TrimSpace(hostenv.FirstString(root, "schema"))
	if schema == cockpitDataTransferSchema {
		pv.DetectedFormat = schema
		pv.ExportedAt = hostenv.FirstString(root, "exported_at", "exportedAt")
		if accs, ok := root["accounts"].(map[string]any); ok {
			s.parseCockpitPlatformsMap(accs["platforms"], pv)
		}
		if cfg, ok := root["config"].(map[string]any); ok {
			s.parseCockpitConfigGroups(cfg, pv)
		}
		return true
	}
	if schema == cockpitAccountTransferSchema || root["platforms"] != nil {
		if _, isMap := root["platforms"].(map[string]any); isMap || schema == cockpitAccountTransferSchema {
			pv.DetectedFormat = spi.NonEmptyOr(schema, cockpitAccountTransferSchema)
			pv.ExportedAt = hostenv.FirstString(root, "exported_at", "exportedAt")
			s.parseCockpitPlatformsMap(root["platforms"], pv)
			return true
		}
	}
	return false
}

func (s *Service) parseCockpitPlatformsMap(raw any, pv *pendingPreview) {
	pm, ok := raw.(map[string]any)
	if !ok {
		return
	}
	keys := make([]string, 0, len(pm))
	for k := range pm {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		items := extractPlatformSectionItems(pm[k])
		if len(items) == 0 {
			continue
		}
		hint := strings.ToLower(strings.TrimSpace(k))
		if _, known := s.resolvePluginByHint(hint); !known {
			pv.recordSkippedPlatform(k, len(items), i18n.T("ai.transfer.skippedPluginUnsupported"))
			continue
		}
		claimedAny := false
		for _, item := range items {
			if s.claimItemViaPlugins(item, hint, pv) {
				claimedAny = true
			}
		}
		if !claimedAny {
			pv.recordSkippedPlatform(k, len(items), i18n.T("ai.transfer.skippedNoCredentials"))
		}
	}
}

func extractPlatformSectionItems(raw any) []map[string]any {
	switch v := raw.(type) {
	case []any:
		return anySliceToMaps(v)
	case map[string]any:
		for _, key := range []string{"exported_data", "data", "accounts"} {
			if arr, ok := v[key].([]any); ok && len(arr) > 0 {
				return anySliceToMaps(arr)
			}
		}
	}
	return nil
}

func anySliceToMaps(arr []any) []map[string]any {
	out := make([]map[string]any, 0, len(arr))
	for _, el := range arr {
		if m, ok := el.(map[string]any); ok && len(m) > 0 {
			out = append(out, m)
		}
	}
	return out
}

func extractCockpitGroupMemberKeys(raw any) []string {
	refs, ok := raw.([]any)
	if !ok {
		return nil
	}
	var keys []string
	for _, rEl := range refs {
		rm, ok := rEl.(map[string]any)
		if !ok {
			continue
		}
		for _, cand := range []string{
			hostenv.FirstString(rm, "email"),
			hostenv.FirstString(rm, "uid"),
			hostenv.FirstString(rm, "userId", "user_id"),
			hostenv.FirstString(rm, "accountId", "account_id"),
			hostenv.FirstString(rm, "id"),
		} {
			if cand != "" {
				keys = append(keys, strings.ToLower(cand))
			}
		}
	}
	return keys
}

func appendCockpitGroups(platformID string, raw any, pv *pendingPreview) {
	arr, ok := raw.([]any)
	if !ok {
		return
	}
	for _, el := range arr {
		gm, ok := el.(map[string]any)
		if !ok {
			continue
		}
		name := hostenv.FirstString(gm, "name")
		if name == "" {
			continue
		}
		pv.Groups = append(pv.Groups, pendingImportGroup{
			Platform:   platformID,
			Name:       name,
			MemberKeys: extractCockpitGroupMemberKeys(gm["accountRefs"]),
		})
	}
}

func (s *Service) parseCockpitConfigGroups(cfg map[string]any, pv *pendingPreview) {
	// 插件声明的顶层配置分组键（零平台硬编码）
	for _, plug := range s.host.AllPlugins() {
		cc := spi.ResolveCapabilities(plug).Transfer.CockpitImport
		if cc == nil {
			continue
		}
		pid := plug.Descriptor().ID
		for _, cfgKey := range cc.CockpitGroupConfigKeys() {
			if raw, exists := cfg[cfgKey]; exists {
				appendCockpitGroups(pid, raw, pv)
			}
		}
	}

	// 通用 platform_account_groups 动态映射
	pGroups, ok := cfg["platform_account_groups"].(map[string]any)
	if !ok {
		return
	}
	keys := make([]string, 0, len(pGroups))
	for k := range pGroups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if plug, ok := s.resolvePluginByHint(k); ok {
			appendCockpitGroups(plug.Descriptor().ID, pGroups[k], pv)
		}
	}
}

func (p *pendingPreview) recordSkippedPlatform(platform string, count int, reason string) {
	if count <= 0 {
		return
	}
	key := strings.TrimSpace(platform)
	for i := range p.Skipped {
		if strings.EqualFold(p.Skipped[i].Platform, key) {
			p.Skipped[i].Count += count
			return
		}
	}
	p.Skipped = append(p.Skipped, spi.ImportSkippedPlatform{
		Platform: key,
		Count:    count,
		Reason:   reason,
	})
}

// dedupePreviewCommands 按平台插件的去重键（缺省按 ID / Identity）合并同批导入的重复账号并保留并集标签。
func (s *Service) dedupePreviewCommands(pv *pendingPreview) {
	for plat, list := range pv.Commands {
		if len(list) <= 1 {
			continue
		}
		plug, _ := s.host.Plugin(plat)
		cc := spi.ResolveCapabilities(plug).Transfer.CockpitImport
		hasCC := cc != nil
		seen := make(map[string]int, len(list))
		out := make([]spi.UpsertAccountCmd, 0, len(list))
		for _, cmd := range list {
			key := ""
			if hasCC {
				key = strings.ToLower(strings.TrimSpace(cc.DedupeImportKey(cmd)))
			}
			if key == "" {
				key = strings.ToLower(spi.NonEmptyOr(cmd.ID, cmd.Identity))
			}
			if key == "" {
				out = append(out, cmd)
				continue
			}
			if idx, dup := seen[key]; dup {
				out[idx] = mergeImportCommands(out[idx], cmd)
				continue
			}
			seen[key] = len(out)
			out = append(out, cmd)
		}
		pv.Commands[plat] = out
	}
}

func mergeImportCommands(base, incoming spi.UpsertAccountCmd) spi.UpsertAccountCmd {
	if base.ID == "" {
		base.ID = incoming.ID
	}
	if base.Identity == "" {
		base.Identity = incoming.Identity
	}
	if base.DisplayName == "" {
		base.DisplayName = incoming.DisplayName
	}
	if base.PartitionKey == "" {
		base.PartitionKey = incoming.PartitionKey
	}
	if base.GroupID == "" {
		base.GroupID = incoming.GroupID
	}
	if base.Notes == "" {
		base.Notes = incoming.Notes
	}
	if base.CredentialsSealed == "" {
		base.CredentialsSealed = incoming.CredentialsSealed
	}
	if len(base.Payload) == 0 {
		base.Payload = incoming.Payload
	}
	if len(base.Quota) == 0 {
		base.Quota = incoming.Quota
	}
	if len(incoming.Tags) > 0 {
		base.Tags = store.NormalizeTags(append(append([]string(nil), base.Tags...), incoming.Tags...))
	}
	if len(incoming.ImportRefKeys) > 0 {
		base.ImportRefKeys = append(base.ImportRefKeys, incoming.ImportRefKeys...)
	}
	return base
}

func matchCommandGroupID(cmd spi.UpsertAccountCmd, memberMap map[string]string) string {
	if len(memberMap) == 0 {
		return ""
	}
	for _, cand := range append([]string{cmd.Identity, cmd.ID}, cmd.ImportRefKeys...) {
		if k := strings.ToLower(strings.TrimSpace(cand)); k != "" {
			if gid, ok := memberMap[k]; ok && gid != "" {
				return gid
			}
		}
	}
	return ""
}
