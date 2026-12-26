package freebies

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/freebies/portablesync"
)

// ExportPortableBundle 导出羊毛雷达可跨机移植数据；任一密文凭据解密失败则中止返回错误，杜绝导出空凭据毒备份。
func (rt *Runtime) ExportPortableBundle(ctx context.Context) (PortableBundle, error) {
	policy := rt.repo.getPolicy(ctx)
	feeds, err := rt.repo.listFeeds(ctx)
	if err != nil {
		return PortableBundle{}, err
	}
	offers, err := rt.repo.listOffers(ctx)
	if err != nil {
		return PortableBundle{}, err
	}
	states, err := rt.repo.listOfferStates(ctx)
	if err != nil {
		return PortableBundle{}, err
	}
	keys, err := rt.repo.listVaultKeys(ctx)
	if err != nil {
		return PortableBundle{}, err
	}
	proxies, err := rt.repo.listProxies(ctx)
	if err != nil {
		return PortableBundle{}, err
	}
	pKeys, err := exportPortableKeys(rt.vault, keys)
	if err != nil {
		return PortableBundle{}, err
	}
	pProxies, err := exportPortableProxies(rt.vault, proxies)
	if err != nil {
		return PortableBundle{}, err
	}
	return PortableBundle{
		Policy: policy, CustomFeeds: filterCustomFeeds(feeds), CustomOffers: filterCustomOffers(offers),
		OfferStates: states, VaultKeys: pKeys, Proxies: pProxies,
	}, nil
}

func filterCustomFeeds(feeds []FeedSource) []FeedSource {
	var out []FeedSource
	for _, f := range feeds {
		if f.BuiltIn {
			continue
		}
		f.ETag, f.LastModified, f.LastFetchedAt, f.LastError = "", "", 0, ""
		out = append(out, f)
	}
	return out
}

func filterCustomOffers(offers []OfferItem) []OfferItem {
	var out []OfferItem
	for _, o := range offers {
		if o.FeedID == "manual" && o.RemovedAt == 0 {
			out = append(out, o)
		}
	}
	return out
}

func exportPortableKeys(vault *persistence.SecretVault, keys []VaultKeyRecord) ([]PortableVaultKey, error) {
	out := make([]PortableVaultKey, 0, len(keys))
	for _, k := range keys {
		plain, err := openSealedField(vault, k.KeySealed, "freebies.decryptAPIKeyFailed", k.Name)
		if err != nil {
			return nil, err
		}
		out = append(out, PortableVaultKey{ID: k.ID, Name: k.Name, Provider: k.Provider, APIStyle: k.APIStyle, BaseURL: k.BaseURL, APIKey: plain, FreeModels: k.FreeModels, DailyLimitText: k.DailyLimitText, ExpiresAt: k.ExpiresAt, ProxyID: k.ProxyID, LinkedOfferID: k.LinkedOfferID, ProbeURL: k.ProbeURL, Notes: k.Notes, UpdatedAt: k.UpdatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func exportPortableProxies(vault *persistence.SecretVault, proxies []ProxyRecord) ([]PortableProxy, error) {
	out := make([]PortableProxy, 0, len(proxies))
	for _, p := range proxies {
		plain, err := openSealedField(vault, p.AuthSealed, "freebies.decryptProxyCredFailed", p.Name)
		if err != nil {
			return nil, err
		}
		out = append(out, PortableProxy{ID: p.ID, Name: p.Name, Scheme: p.Scheme, Host: p.Host, Port: p.Port, Username: p.Username, Password: plain, Enabled: p.Enabled, UpdatedAt: p.UpdatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func openSealedField(vault *persistence.SecretVault, sealed, errKey, name string) (string, error) {
	if strings.TrimSpace(sealed) == "" {
		return "", nil
	}
	plain, err := openString(vault, sealed)
	if err != nil {
		return "", fmt.Errorf("%s (%s): %w", i18n.T(errKey), name, err)
	}
	return plain, nil
}

func (rt *Runtime) loadLocalSyncIndex(ctx context.Context) portablesync.LocalIndex {
	idx := portablesync.LocalIndex{Feeds: map[string]int64{}, Offers: map[string]int64{}, States: map[string]int64{}, Proxies: map[string]int64{}, Keys: map[string]int64{}}
	if feeds, err := rt.repo.listFeeds(ctx); err == nil {
		for _, f := range filterCustomFeeds(feeds) {
			idx.Feeds[f.ID] = f.UpdatedAt
		}
	}
	if offers, err := rt.repo.listOffers(ctx); err == nil {
		for _, o := range filterCustomOffers(offers) {
			idx.Offers[o.ID] = o.LastSeenAt
		}
	}
	if states, err := rt.repo.listOfferStates(ctx); err == nil {
		for _, st := range states {
			idx.States[st.OfferID] = st.UpdatedAt
		}
	}
	if proxies, err := rt.repo.listProxies(ctx); err == nil {
		for _, p := range proxies {
			idx.Proxies[p.ID] = p.UpdatedAt
		}
	}
	if keys, err := rt.repo.listVaultKeys(ctx); err == nil {
		for _, k := range keys {
			idx.Keys[k.ID] = k.UpdatedAt
		}
	}
	return idx
}

func badProxyErrFns() (func(string) error, func() error, func() error) {
	return func(s string) error { return fmt.Errorf("%s", i18n.T("freebies.unsupportedProxyProto", s)) },
		func() error { return fmt.Errorf("%s", i18n.T("freebies.emptyProxyName")) },
		func() error { return fmt.Errorf("%s", i18n.T("freebies.invalidProxyHostPort")) }
}

// ValidatePortableBundle 纯校验便携备份中的代理结构与协议（零 DB 写入），供恢复前全量预检复用。
func ValidatePortableBundle(incoming PortableBundle) error {
	_, _, _, proxies, _ := toSyncRows(incoming)
	badScheme, emptyName, badHostPort := badProxyErrFns()
	return portablesync.ValidateProxies(proxies, badScheme, emptyName, badHostPort)
}

func toSyncRows(in PortableBundle) ([]portablesync.FeedRow, []portablesync.OfferRow, []portablesync.StateRow, []portablesync.ProxyRow, []portablesync.VaultKeyRow) {
	feeds := make([]portablesync.FeedRow, 0, len(in.CustomFeeds))
	for _, f := range in.CustomFeeds {
		feeds = append(feeds, portablesync.FeedRow{ID: f.ID, Name: f.Name, Kind: f.Kind, URL: f.URL, SourceUpdated: f.SourceUpdated, AttributionURL: f.AttributionURL, Enabled: f.Enabled, CooldownMin: maxInt(f.CooldownMin, 30), UpdatedAt: f.UpdatedAt})
	}
	offers := make([]portablesync.OfferRow, 0, len(in.CustomOffers))
	for _, o := range in.CustomOffers {
		o.Category = normalizeCategory(o.Category)
		if o.Fingerprint == "" {
			o.Fingerprint = offerFingerprint(o)
		}
		if o.Thresholds == nil {
			o.Thresholds = []string{}
		}
		offers = append(offers, portablesync.OfferRow{ID: o.ID, Fingerprint: o.Fingerprint, Category: o.Category, Title: o.Title, Provider: o.Provider, ValueText: o.ValueText, HowToClaim: o.HowToClaim, UsableModels: o.UsableModels, ValidityText: o.ValidityText, DeadlineText: o.DeadlineText, VerifiedAtText: o.VerifiedAtText, ClaimURL: o.ClaimURL, CNYValue: o.CNYValue, Thresholds: o.Thresholds, DeadlineAt: o.DeadlineAt, FirstSeenAt: o.FirstSeenAt, LastSeenAt: o.LastSeenAt})
	}
	states := make([]portablesync.StateRow, 0, len(in.OfferStates))
	for _, st := range in.OfferStates {
		if strings.TrimSpace(st.TrackStatus) == "" {
			st.TrackStatus = TrackNone
		}
		states = append(states, portablesync.StateRow{OfferID: st.OfferID, TrackStatus: st.TrackStatus, LinkedKeyID: st.LinkedKeyID, Note: st.Note, Starred: st.Starred, UpdatedAt: st.UpdatedAt})
	}
	proxies := make([]portablesync.ProxyRow, 0, len(in.Proxies))
	for _, p := range in.Proxies {
		proxies = append(proxies, portablesync.ProxyRow{ID: p.ID, Name: p.Name, Scheme: p.Scheme, Host: p.Host, Port: p.Port, Username: p.Username, AuthSealed: p.Password, Enabled: p.Enabled, UpdatedAt: p.UpdatedAt})
	}
	keys := make([]portablesync.VaultKeyRow, 0, len(in.VaultKeys))
	for _, k := range in.VaultKeys {
		keys = append(keys, portablesync.VaultKeyRow{ID: k.ID, Name: k.Name, Provider: k.Provider, APIStyle: k.APIStyle, BaseURL: k.BaseURL, KeySealed: k.APIKey, FreeModels: k.FreeModels, DailyLimitText: k.DailyLimitText, ExpiresAt: k.ExpiresAt, ProxyID: k.ProxyID, LinkedOfferID: k.LinkedOfferID, ProbeURL: k.ProbeURL, Notes: k.Notes, UpdatedAt: k.UpdatedAt})
	}
	return feeds, offers, states, proxies, keys
}

// DiffPortableBundle 预测合并或完整覆盖模式下的羊毛雷达全模块变更统计（不触及明文凭据解密）。
func (rt *Runtime) DiffPortableBundle(ctx context.Context, incoming PortableBundle, mode string) (added, updated, kept, removed int) {
	isReplace := strings.EqualFold(strings.TrimSpace(mode), "replace")
	samePol := reflect.DeepEqual(NormalizePolicyConfig(rt.repo.getPolicy(ctx)), NormalizePolicyConfig(incoming.Policy))
	f, o, st, p, k := toSyncRows(incoming)
	return portablesync.DiffAll(samePol, isReplace, rt.loadLocalSyncIndex(ctx), f, o, st, k, p)
}

// ApplyPortableBundle 先完成全部校验与凭据重封，再在单一 SQLite 事务内原子写入；提交前绝不触发通知或破坏旧数据。
func (rt *Runtime) ApplyPortableBundle(ctx context.Context, incoming PortableBundle, mode string) error {
	isReplace := strings.EqualFold(strings.TrimSpace(mode), "replace")
	now := time.Now().UnixMilli()
	f, o, st, p, k := toSyncRows(incoming)
	badScheme, emptyName, badHostPort := badProxyErrFns()
	prepProxies, prepKeys, err := portablesync.PrepareCredentials(p, k, func(plain string) (string, error) { return sealString(rt.vault, plain) }, maskSecretKey, badScheme, emptyName, badHostPort)
	if err != nil {
		return err
	}
	policyJSON, err := json.Marshal(NormalizePolicyConfig(incoming.Policy))
	if err != nil {
		return err
	}
	idx := rt.loadLocalSyncIndex(ctx)
	tx, err := rt.repo.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `INSERT INTO kv_documents(namespace, key, payload, updated_at) VALUES(?, ?, ?, ?) ON CONFLICT(namespace, key) DO UPDATE SET payload=excluded.payload, updated_at=excluded.updated_at`, kvNamespaceFreebies, kvKeyPolicy, string(policyJSON), now); err != nil {
		return err
	}
	if isReplace {
		if err = portablesync.ClearReplaceTx(ctx, tx); err != nil {
			return err
		}
	}
	if err = portablesync.UpsertFeedsAndOffersTx(ctx, tx, isReplace, f, o, st, idx, now); err != nil {
		return err
	}
	if err = portablesync.UpsertProxiesAndKeysTx(ctx, tx, isReplace, prepProxies, prepKeys, idx, now); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	rt.notifyUpdated()
	return nil
}
