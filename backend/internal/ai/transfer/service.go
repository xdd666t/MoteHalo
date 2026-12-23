package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/spi/risk"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	maxPreviewCache = 8
	previewTTL      = 15 * time.Minute
)

// PluginHost 抽象 transfer 对平台插件注册表、刷新触发和快照构建的只读访问（完全零平台硬编码）。
type PluginHost interface {
	AllPlugins() []spi.PlatformPlugin
	Plugin(platformID string) (spi.PlatformPlugin, bool)
	BuildOverview(ctx context.Context) spi.OverviewSnapshot
	TriggerRefreshAccounts(ctx context.Context, accountsByPlatform map[string][]string)
	NotifyPlatformChanged(platformID string)
}

type pendingImportGroup struct {
	Platform   string
	ID         string
	Name       string
	MemberKeys []string
}

type pendingPreview struct {
	ID                string
	CreatedAt         time.Time
	DetectedFormat    string
	Encrypted         bool
	SourceLabel       string
	ExportedAt        string
	Commands          map[string][]spi.UpsertAccountCmd
	RiskEvents        map[string][]spi.PortableRiskEvent
	Groups            []pendingImportGroup
	Tags              []spi.AccountTag
	PlatformCfg       map[string]json.RawMessage
	UsagePrefs        []spi.AccountUsagePref
	CalibrationBundle spi.PortableCalibrationBundle
	Skipped           []spi.ImportSkippedPlatform
	Warnings          []string
}

// Service 统一编排全新 motehalo.ai.bundle.v2 导出、插件认领式导入、定时加密备份与 WebDAV 跨机同步（零平台分支）。
type Service struct {
	repo      *store.Repository
	env       *hostenv.Env
	host      PluginHost
	bgCtx     context.Context
	bgWG      *sync.WaitGroup
	mu        sync.Mutex
	previews  map[string]*pendingPreview
	sealIters int // 0 时使用生产默认 pbkdf2Iterations；仅单测覆盖加速非 KDF 逻辑测试。
}

func NewService(repo *store.Repository, env *hostenv.Env, host PluginHost, bgCtx context.Context, bgWG *sync.WaitGroup) *Service {
	return &Service{
		repo:     repo,
		env:      env,
		host:     host,
		bgCtx:    bgCtx,
		bgWG:     bgWG,
		previews: make(map[string]*pendingPreview),
	}
}

func (s *Service) BackupDir() string {
	base := ""
	if s.env != nil {
		base = spi.NonEmptyOr(s.env.AppPaths.BackupsDir, filepath.Join(s.env.AppPaths.DataDir, "backups"))
	}
	return filepath.Join(base, "ai_backups")
}

// BuildPortableBundle 构建全新 motehalo.ai.bundle.v2 统一导出包（0 个 switch platform）。
func (s *Service) BuildPortableBundle(ctx context.Context, platformFilter string, idFilter []string, mode string, stripPersonalMeta bool) (spi.PortableBundleV2, error) {
	plat := strings.ToLower(strings.TrimSpace(platformFilter))
	idSet := make(map[string]struct{}, len(idFilter))
	for _, id := range idFilter {
		if t := strings.TrimSpace(id); t != "" {
			idSet[t] = struct{}{}
		}
	}
	var accounts []spi.StoredAccount
	var err error
	if plat == "" || plat == "all" {
		accounts, err = s.repo.ListAllAccounts(ctx)
	} else {
		accounts, err = s.repo.ListAccounts(ctx, plat)
	}
	if err != nil {
		return spi.PortableBundleV2{}, err
	}

	usedGroupIDs := make(map[string]struct{})
	riskByAcct, _ := s.repo.ListPortableRiskEventsByAccount(ctx, plat, spi.MaxSyncRiskEventsPerAccount, stripPersonalMeta)
	outAccounts := make([]spi.PortableAccount, 0, len(accounts))
	for _, a := range accounts {
		if len(idSet) > 0 {
			if _, ok := idSet[a.ID]; !ok {
				continue
			}
		}
		pa := spi.PortableAccount{
			ID:                a.ID,
			Platform:          a.Platform,
			Identity:          a.Identity,
			DisplayName:       a.DisplayName,
			PartitionKey:      a.PartitionKey,
			GroupID:           a.GroupID,
			Tags:              append([]string(nil), a.Tags...),
			Notes:             a.Notes,
			Priority:          a.Priority,
			Status:            a.Status,
			RequiresReauth:    a.RequiresReauth,
			ReauthReason:      risk.TruncateRunes(a.ReauthReason, spi.MaxSyncQuotaErrorRunes),
			QuotaError:        risk.TruncateRunes(a.QuotaError, spi.MaxSyncQuotaErrorRunes),
			RiskEvents:        riskByAcct[a.Platform+"\x00"+a.ID],
			Payload:           a.Payload,
			Quota:             a.Quota,
			CreatedAt:         a.CreatedAt,
			LastUsedAt:        a.LastUsedAt,
			LastSwitchedAt:    a.LastSwitchedAt,
			LastRefreshedAt:   a.LastRefreshedAt,
			MetadataUpdatedAt: a.MetadataUpdatedAt,
		}
		if a.CredentialsSealed != "" {
			if plain := s.env.OpenSecret(a.CredentialsSealed); plain != "" {
				pa.Credentials = json.RawMessage(plain)
			}
		}
		if stripPersonalMeta {
			pa.GroupID, pa.Tags, pa.Notes = "", nil, ""
			pa.Priority, pa.CreatedAt, pa.LastUsedAt, pa.LastSwitchedAt = 0, 0, 0, 0
			pa.MetadataUpdatedAt = 0
		} else if pa.GroupID != "" {
			usedGroupIDs[pa.GroupID] = struct{}{}
		}
		if plug, ok := s.host.Plugin(a.Platform); ok {
			if tc := spi.ResolveCapabilities(plug).Transfer.Transfer; tc != nil {
				pa = tc.SanitizeExportAccount(pa, mode)
			}
		}
		outAccounts = append(outAccounts, pa)
	}

	bundle := spi.PortableBundleV2{
		Schema:     spi.BundleSchemaV2,
		AppVersion: foundation.AppVersion(),
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		Platform:   spi.NonEmptyOr(plat, "all"),
		Accounts:   outAccounts,
	}
	if !stripPersonalMeta {
		allGroups, _ := s.repo.ListGroups(ctx, plat)
		for _, g := range allGroups {
			if len(idSet) == 0 {
				bundle.Groups = append(bundle.Groups, g)
			} else if _, used := usedGroupIDs[g.ID]; used {
				bundle.Groups = append(bundle.Groups, g)
			}
		}
		if len(idSet) == 0 {
			bundle.Tags, _ = s.repo.ListTags(ctx, plat)
		}
		s.exportUsagePortableData(ctx, plat, &bundle)
	}
	return bundle, nil
}

func (s *Service) ExportData(ctx context.Context, req spi.ExportRequest) (spi.ExportResult, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "encrypted"
	}
	if mode == "cockpit_json" {
		return s.exportCockpitJSON(ctx, req)
	}
	if mode == "sanitized" {
		return spi.ExportResult{}, errors.New(i18n.T("ai.transfer.sanitizedRemoved"))
	}
	if mode == "motehalo_json" && strings.TrimSpace(req.Passphrase) == "" {
		return spi.ExportResult{}, errors.New(i18n.T("ai.transfer.plainExportForbidden"))
	}
	bundle, err := s.BuildPortableBundle(ctx, req.Platform, req.AccountIDs, mode, req.StripPersonalMeta)
	if err != nil {
		return spi.ExportResult{}, err
	}
	plainBytes, mErr := json.Marshal(bundle)
	if mErr != nil {
		return spi.ExportResult{}, mErr
	}
	output, err := sealWithPassphraseIters(plainBytes, req.Passphrase, s.sealIters)
	if err != nil {
		return spi.ExportResult{}, err
	}
	res := spi.ExportResult{
		Mode:         "encrypted",
		Format:       EncryptedEnvelopeFormatV2,
		AccountCount: len(bundle.Accounts),
		Encrypted:    true,
	}
	if savePath := strings.TrimSpace(req.SavePath); savePath != "" {
		if err = persistence.AtomicWriteFile(savePath, output, 0o600); err != nil {
			return spi.ExportResult{}, fmt.Errorf("%s", i18n.T("ai.transfer.writeExportErr", i18n.Vars{"err": err}))
		}
		res.SavedPath = savePath
		decPath := filepath.Join(filepath.Dir(savePath), "motehalo-offline-decryptor.html")
		html := persistence.BuildOfflineDecryptorHTML(string(output))
		if persistence.AtomicWriteFile(decPath, []byte(html), 0o600) == nil {
			res.DecryptorPath = decPath
		}
	} else {
		res.Content = string(output)
	}
	return res, nil
}

// ExportRecycled 导出回收站中的选中账号（强制主密码加密）。
func (s *Service) ExportRecycled(ctx context.Context, recycleIDs []string, passphrase string) (string, bool, error) {
	entries, err := s.repo.ListRecycledEntries(ctx, recycleIDs)
	if err != nil {
		return "", false, err
	}
	if len(entries) == 0 {
		return "", false, errors.New(i18n.T("ai.transfer.recycleEmpty"))
	}
	accs := make([]spi.PortableAccount, 0, len(entries))
	for _, e := range entries {
		a := e.Account
		pa := spi.PortableAccount{
			ID: a.ID, Platform: a.Platform, Identity: a.Identity, DisplayName: a.DisplayName,
			PartitionKey: a.PartitionKey, GroupID: a.GroupID, Tags: a.Tags, Notes: a.Notes,
			Payload: a.Payload, Quota: a.Quota,
		}
		if a.CredentialsSealed != "" {
			if plain := s.env.OpenSecret(a.CredentialsSealed); plain != "" {
				pa.Credentials = json.RawMessage(plain)
			}
		}
		if plug, ok := s.host.Plugin(a.Platform); ok {
			if tc := spi.ResolveCapabilities(plug).Transfer.Transfer; tc != nil {
				pa = tc.SanitizeExportAccount(pa, "encrypted")
			}
		}
		accs = append(accs, pa)
	}
	bundle := spi.PortableBundleV2{
		Schema: spi.BundleSchemaV2, AppVersion: foundation.AppVersion(),
		ExportedAt: time.Now().UTC().Format(time.RFC3339), Platform: "recycled", Accounts: accs,
	}
	plain, _ := json.Marshal(bundle)
	sealed, err := sealWithPassphraseIters(plain, passphrase, s.sealIters)
	if err != nil {
		return "", false, err
	}
	return string(sealed), true, nil
}

// --- WebDAV 零平台分支同步桥 ---

func (s *Service) ExportSyncBundle(ctx context.Context) spi.PortableBundleV2 {
	bundle, _ := s.BuildPortableBundle(ctx, "all", nil, "sync", false)
	gs := s.repo.GetGlobalSettings(ctx)
	// 本机客户端绝对路径与本机备份时间戳仅限本机生效，不参与跨机同步
	gs.CustomClientPaths = nil
	gs.AutoBackup.LastBackupAt = 0
	bundle.GlobalSettings = &gs
	rawPlatformSettings := s.repo.ListAllPlatformSettings(ctx)
	if len(rawPlatformSettings) > 0 {
		sanitized := make(map[string]json.RawMessage, len(rawPlatformSettings))
		for plat, raw := range rawPlatformSettings {
			cleaned := stripMachineLocalPlatformSettingPaths(raw)
			if plug, ok := s.host.Plugin(plat); ok {
				if san := spi.ResolveCapabilities(plug).Transfer.SettingsSyncSanitizer; san != nil {
					cleaned = san.SanitizeSyncedSettings(cleaned, nil)
				}
			}
			sanitized[plat] = cleaned
		}
		bundle.PlatformSettings = sanitized
	}
	bundle.WakeupTasks, _ = s.repo.ListWakeupTasks(ctx, "all")
	s.exportInfraIntoBundle(ctx, &bundle)
	return bundle
}

func syncedAccountCommand(pa spi.PortableAccount) spi.UpsertAccountCmd {
	return spi.UpsertAccountCmd{
		ID: strings.TrimSpace(pa.ID), Platform: strings.ToLower(strings.TrimSpace(pa.Platform)),
		Identity: pa.Identity, DisplayName: pa.DisplayName, PartitionKey: pa.PartitionKey,
		GroupID: pa.GroupID, Tags: pa.Tags, Notes: pa.Notes, Priority: &pa.Priority,
		Status: pa.Status, RequiresReauth: pa.RequiresReauth,
		ReauthReason: pa.ReauthReason, QuotaError: pa.QuotaError,
		Payload: pa.Payload, Quota: pa.Quota,
		CreatedAt: pa.CreatedAt, LastUsedAt: pa.LastUsedAt, LastSwitchedAt: pa.LastSwitchedAt,
		LastRefreshedAt: pa.LastRefreshedAt, MetadataUpdatedAt: pa.MetadataUpdatedAt,
	}
}

func (s *Service) DiffSyncModules(ctx context.Context, incoming spi.PortableBundleV2, mode string) []contract.SyncModuleDiffEntry {
	modules := s.diffSyncedAccounts(ctx, incoming.Accounts, mode)
	diffIDs := func(label string, localIDs, inIDs map[string]bool) {
		if entry, ok := computeIDSetDiff(label, localIDs, inIDs, mode); ok {
			modules = append(modules, entry)
		}
	}
	locGroups, _ := s.repo.ListGroups(ctx, "all")
	diffIDs(i18n.T("ai.transfer.diffGroups"), idSetFromSlice(locGroups, func(g spi.AccountGroup) string { return g.Platform + "|" + g.ID }), idSetFromSlice(incoming.Groups, func(g spi.AccountGroup) string { return g.Platform + "|" + g.ID }))

	locTags, _ := s.repo.ListTags(ctx, "all")
	diffIDs(i18n.T("ai.transfer.diffTags"), idSetFromSlice(locTags, func(t spi.AccountTag) string { return t.Platform + "|" + t.ID }), idSetFromSlice(incoming.Tags, func(t spi.AccountTag) string { return t.Platform + "|" + t.ID }))

	locWks, _ := s.repo.ListWakeupTasks(ctx, "all")
	diffIDs(i18n.T("ai.transfer.diffWakeups"), idSetFromSlice(locWks, func(w spi.WakeupTask) string { return w.ID }), idSetFromSlice(incoming.WakeupTasks, func(w spi.WakeupTask) string { return w.ID }))

	s.diffInfraSyncModules(ctx, incoming, mode, diffIDs)
	return modules
}

func computeIDSetDiff(label string, localIDs, inIDs map[string]bool, mode string) (contract.SyncModuleDiffEntry, bool) {
	if len(localIDs) == 0 && len(inIDs) == 0 {
		return contract.SyncModuleDiffEntry{}, false
	}
	added, updated, kept, removed := 0, 0, 0, 0
	for id := range inIDs {
		if localIDs[id] {
			updated++
		} else {
			added++
		}
	}
	for id := range localIDs {
		if !inIDs[id] {
			if mode == "replace" {
				removed++
			} else {
				kept++
			}
		}
	}
	return contract.SyncModuleDiffEntry{Label: label, Added: added, Updated: updated, KeptLocal: kept, Removed: removed}, true
}

func (s *Service) diffSyncedAccounts(ctx context.Context, incomingAccounts []spi.PortableAccount, mode string) []contract.SyncModuleDiffEntry {
	localAll, _ := s.repo.ListAllAccounts(ctx)
	localByPlat := make(map[string]map[string]spi.StoredAccount)
	for _, a := range localAll {
		if localByPlat[a.Platform] == nil {
			localByPlat[a.Platform] = make(map[string]spi.StoredAccount)
		}
		localByPlat[a.Platform][a.ID] = a
	}
	inByPlat := make(map[string][]spi.PortableAccount)
	for _, a := range incomingAccounts {
		plat := strings.ToLower(strings.TrimSpace(a.Platform))
		inByPlat[plat] = append(inByPlat[plat], a)
	}
	var modules []contract.SyncModuleDiffEntry
	for _, plug := range s.host.AllPlugins() {
		d := plug.Descriptor()
		loc, inc := localByPlat[d.ID], inByPlat[d.ID]
		if len(loc) == 0 && len(inc) == 0 {
			continue
		}
		added, updated, kept, removed := diffPlatformAccountSet(loc, inc, mode)
		modules = append(modules, contract.SyncModuleDiffEntry{
			Label: i18n.T("ai.transfer.diffPlatformAccounts", i18n.Vars{"name": d.DisplayName}), Added: added, Updated: updated, KeptLocal: kept, Removed: removed,
		})
	}
	return modules
}

func diffPlatformAccountSet(loc map[string]spi.StoredAccount, inc []spi.PortableAccount, mode string) (added, updated, kept, removed int) {
	seen := make(map[string]bool, len(inc))
	for _, a := range inc {
		cmd := syncedAccountCommand(a)
		seen[cmd.ID] = true
		if prev, exists := loc[cmd.ID]; exists {
			if mode != "replace" && store.KeepLocalSyncAccount(prev, cmd) {
				kept++
			} else {
				updated++
			}
		} else {
			added++
		}
	}
	for k := range loc {
		if !seen[k] {
			if mode == "replace" {
				removed++
			} else {
				kept++
			}
		}
	}
	return added, updated, kept, removed
}

func (s *Service) ApplySyncBundle(ctx context.Context, incoming spi.PortableBundleV2, mode string) error {
	touched := make(map[string]bool)
	if mode == "replace" {
		s.pruneGroupsTagsWakeupsForReplace(ctx, incoming)
	}
	groupIDRemap := s.applySyncedGroupsAndTags(ctx, incoming, touched)
	if err := s.applySyncedSettings(ctx, incoming, mode, groupIDRemap, touched); err != nil {
		return err
	}
	if err := s.applySyncedAccounts(ctx, incoming.Accounts, mode, groupIDRemap, touched); err != nil {
		return err
	}
	for _, wk := range incoming.WakeupTasks {
		_ = s.repo.SaveWakeupTask(ctx, wk)
		if wk.Platform != "" {
			touched[wk.Platform] = true
		}
	}
	s.applyInfraSyncBundle(ctx, incoming, mode, touched)
	if incoming.GlobalSettings != nil {
		if host, ok := s.host.(interface{ QuotaStrategiesRestored(context.Context) }); ok {
			host.QuotaStrategiesRestored(ctx)
		}
	}
	for p := range touched {
		s.host.NotifyPlatformChanged(p)
	}
	return nil
}

func (s *Service) applySyncedSettings(ctx context.Context, incoming spi.PortableBundleV2, mode string, groupIDRemap map[string]map[string]string, touched map[string]bool) error {
	if incoming.GlobalSettings != nil {
		nextGS := *incoming.GlobalSettings
		spi.EnforceScheduledPollingResetV1(&nextGS)
		var catalog []spi.PlatformDescriptor
		for _, plug := range s.host.AllPlugins() {
			desc := plug.Descriptor()
			catalog = append(catalog, desc)
			touched[desc.ID] = true
		}
		spi.MigratePlatformQuotaStrategies(&nextGS, catalog, func(desc spi.PlatformDescriptor) bool {
			return spi.LegacyQuotaPollingOptedIn(desc, incoming.PlatformSettings[desc.ID])
		})
		spi.NormalizeGlobalAISettings(&nextGS)
		for id, entry := range nextGS.PlatformStrategies {
			desc := spi.PlatformDescriptor{}
			if plug, ok := s.host.Plugin(id); ok {
				desc = plug.Descriptor()
			}
			entry.PluginSettings = desc.SanitizeQuotaStrategySettings(entry.PluginSettings)
			entry.CustomPluginSettings = desc.SanitizeQuotaStrategySettings(entry.CustomPluginSettings)
			nextGS.PlatformStrategies[id] = entry
		}
		if _, err := s.repo.UpdateGlobalSettings(ctx, func(local *spi.GlobalAISettings) {
			nextGS.CustomClientPaths = cloneStringMap(local.CustomClientPaths)
			nextGS.AutoBackup.LastBackupAt = local.AutoBackup.LastBackupAt
			if mode != "replace" {
				if nextGS.PlatformStrategies == nil {
					nextGS.PlatformStrategies = make(map[string]spi.PlatformQuotaStrategyEntry)
				}
				for id, entry := range local.PlatformStrategies {
					if _, exists := nextGS.PlatformStrategies[id]; !exists {
						nextGS.PlatformStrategies[id] = entry
					}
				}
			}
			*local = nextGS
		}); err != nil {
			return err
		}
	}
	for plat, raw := range incoming.PlatformSettings {
		localRaw := s.repo.GetPlatformSettings(ctx, plat)
		finalRaw := preserveLocalPlatformSettingPaths(raw, localRaw)
		if plug, ok := s.host.Plugin(plat); ok {
			if san := spi.ResolveCapabilities(plug).Transfer.SettingsSyncSanitizer; san != nil {
				finalRaw = san.SanitizeSyncedSettings(finalRaw, localRaw)
			}
		}
		finalRaw = remapPlatformSettingGroupIDs(finalRaw, groupIDRemap[strings.ToLower(strings.TrimSpace(plat))])
		_ = s.repo.SavePlatformSettings(ctx, plat, finalRaw)
	}
	return nil
}

func (s *Service) pruneGroupsTagsWakeupsForReplace(ctx context.Context, incoming spi.PortableBundleV2) {
	inGroupIDs := idSetFromSlice(incoming.Groups, func(g spi.AccountGroup) string { return g.ID })
	if curGroups, err := s.repo.ListGroups(ctx, "all"); err == nil {
		for _, g := range curGroups {
			if !inGroupIDs[g.ID] {
				_ = s.repo.DeleteGroup(ctx, g.ID)
			}
		}
	}
	inTagIDs := idSetFromSlice(incoming.Tags, func(t spi.AccountTag) string { return t.ID })
	if curTags, err := s.repo.ListTags(ctx, "all"); err == nil {
		for _, t := range curTags {
			if !inTagIDs[t.ID] {
				_ = s.repo.DeleteTag(ctx, t.ID)
			}
		}
	}
	inWkIDs := idSetFromSlice(incoming.WakeupTasks, func(w spi.WakeupTask) string { return w.ID })
	if curWks, err := s.repo.ListWakeupTasks(ctx, "all"); err == nil {
		for _, w := range curWks {
			if !inWkIDs[w.ID] {
				_ = s.repo.DeleteWakeupTask(ctx, w.ID)
			}
		}
	}
}

func (s *Service) applySyncedAccounts(ctx context.Context, incomingAccounts []spi.PortableAccount, mode string, groupIDRemap map[string]map[string]string, touched map[string]bool) error {
	commands := make([]spi.UpsertAccountCmd, 0, len(incomingAccounts))
	for _, pa := range incomingAccounts {
		cmd := syncedAccountCommand(pa)
		if gid := strings.TrimSpace(cmd.GroupID); gid != "" {
			if mapped := groupIDRemap[cmd.Platform][gid]; mapped != "" {
				cmd.GroupID = mapped
			}
		}
		if len(pa.Credentials) > 0 && string(pa.Credentials) != "null" {
			sealed, err := s.env.SealSecret(string(pa.Credentials))
			if err != nil {
				return fmt.Errorf("%s", i18n.T("ai.transfer.restoreCredsErr", i18n.Vars{"err": err}))
			}
			cmd.CredentialsSealed = sealed
		}
		commands = append(commands, cmd)
	}
	if mode == "replace" {
		existing, err := s.repo.ListAllAccounts(ctx)
		if err != nil {
			return err
		}
		byPlat := make(map[string][]string)
		for _, a := range existing {
			byPlat[a.Platform] = append(byPlat[a.Platform], a.ID)
			touched[a.Platform] = true
		}
		for plat, ids := range byPlat {
			if _, err := s.repo.DeleteAccountsToRecycle(ctx, plat, ids, nil); err != nil {
				return err
			}
		}
	}
	for i, cmd := range commands {
		var err error
		if mode == "replace" {
			_, _, err = s.repo.UpsertAccount(ctx, cmd)
		} else {
			err = s.repo.MergeSyncedAccount(ctx, cmd)
		}
		if err != nil {
			return fmt.Errorf("%s", i18n.T("ai.transfer.restoreAccountErr", i18n.Vars{"err": err}))
		}
		if i < len(incomingAccounts) {
			_ = s.repo.MergeSyncedAccountRiskEvents(ctx, cmd.Platform, cmd.ID, incomingAccounts[i].RiskEvents, mode == "replace")
		}
		touched[cmd.Platform] = true
	}
	return nil
}
