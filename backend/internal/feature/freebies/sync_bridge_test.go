package freebies

import (
	"context"
	"strings"
	"testing"
)

func TestPortableSyncAtomicityAndDecryptErrorGuards(t *testing.T) {
	ctx := context.Background()
	rt := newTestRuntime(t, nil)

	// 准备既有全模块数据
	_, err := rt.repo.savePolicy(ctx, PolicyConfig{AutoRefreshFeedHours: 12})
	if err != nil {
		t.Fatalf("savePolicy: %v", err)
	}
	_, err = rt.repo.upsertFeed(ctx, FeedSource{ID: "feed-local", Name: "Local", Kind: "json", URL: "https://example.com/a.json", Enabled: true, UpdatedAt: 100})
	if err != nil {
		t.Fatalf("upsertFeed: %v", err)
	}
	_, err = rt.repo.upsertCustomOffer(ctx, OfferItem{ID: "off-local", Title: "Local Offer", Category: "daily", FirstSeenAt: 100, LastSeenAt: 100})
	if err != nil {
		t.Fatalf("upsertCustomOffer: %v", err)
	}
	if err = rt.repo.upsertOfferState(ctx, OfferState{OfferID: "off-local", TrackStatus: TrackClaimed, Starred: true, UpdatedAt: 100}); err != nil {
		t.Fatalf("upsertOfferState: %v", err)
	}
	prx, err := rt.UpsertProxy(ctx, ProxyUpsertInput{Name: "KeepProxy", Scheme: "http", Host: "127.0.0.1", Port: 7890, Password: "pw1", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertProxy: %v", err)
	}
	vk, err := rt.UpsertVaultKey(ctx, VaultKeyUpsertInput{Name: "KeepKey", Provider: "Test", APIStyle: "openai", BaseURL: "https://api.example.com/v1", APIKey: "sk-keep-1234567890"})
	if err != nil {
		t.Fatalf("UpsertVaultKey: %v", err)
	}

	// 1. 损坏带密文前缀的真实 key_sealed 时 ExportPortableBundle 必须报错，绝不静默导出空密钥
	validKeySealed, err := sealString(rt.vault, "sk-keep-1234567890")
	if err != nil {
		t.Fatalf("seal key: %v", err)
	}
	badKeySealed := validKeySealed[:len(validKeySealed)-6] + "AAAA=="
	if _, err = rt.repo.db.ExecContext(ctx, `UPDATE freebies_vault_keys SET key_sealed = ? WHERE id = ?`, badKeySealed, vk.ID); err != nil {
		t.Fatalf("corrupt key_sealed: %v", err)
	}
	if _, err = rt.ExportPortableBundle(ctx); err == nil {
		t.Fatal("expected ExportPortableBundle error when key_sealed fails to decrypt")
	}

	// 恢复合法密文并验证代理密码密文损坏同样阻断导出
	if _, err = rt.repo.db.ExecContext(ctx, `UPDATE freebies_vault_keys SET key_sealed = ? WHERE id = ?`, validKeySealed, vk.ID); err != nil {
		t.Fatalf("restore key_sealed: %v", err)
	}
	validProxySealed, err := sealString(rt.vault, "pw1")
	if err != nil {
		t.Fatalf("seal proxy: %v", err)
	}
	badProxySealed := validProxySealed[:len(validProxySealed)-6] + "AAAA=="
	if _, err = rt.repo.db.ExecContext(ctx, `UPDATE freebies_proxies SET auth_sealed = ? WHERE id = ?`, badProxySealed, prx.ID); err != nil {
		t.Fatalf("corrupt auth_sealed: %v", err)
	}
	if _, err = rt.ExportPortableBundle(ctx); err == nil {
		t.Fatal("expected ExportPortableBundle error when auth_sealed fails to decrypt")
	}

	// 2. ApplyPortableBundle(replace) 在 seal 失败时必须零数据丢失
	savedVault := rt.vault
	rt.vault = nil
	incomingFail := PortableBundle{
		Policy:    PolicyConfig{AutoRefreshFeedHours: 48},
		VaultKeys: []PortableVaultKey{{ID: "vk-new", Name: "New", APIStyle: "openai", BaseURL: "https://x.com", APIKey: "sk-new", UpdatedAt: 999}},
	}
	if err = rt.ApplyPortableBundle(ctx, incomingFail, "replace"); err == nil {
		t.Fatal("expected ApplyPortableBundle failure when vault unavailable")
	}
	rt.vault = savedVault
	if keys, _ := rt.repo.listVaultKeys(ctx); len(keys) != 1 || keys[0].ID != vk.ID {
		t.Fatalf("existing vaultKeys must remain intact after seal failure, got %+v", keys)
	}
	if proxies, _ := rt.repo.listProxies(ctx); len(proxies) != 1 || proxies[0].ID != prx.ID {
		t.Fatalf("existing proxies must remain intact after seal failure, got %+v", proxies)
	}

	// 3. ApplyPortableBundle(replace) 在事务写入失败时（触发器模拟）必须完整回滚，且不触发更新通知
	notified := 0
	rt.broadcast = func(topic string, _ any) {
		if topic == "freebies.updated" {
			notified++
		}
	}
	if _, err = rt.repo.db.ExecContext(ctx, `CREATE TRIGGER fail_vk_insert BEFORE INSERT ON freebies_vault_keys BEGIN SELECT RAISE(ABORT, 'boom'); END;`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	incomingBoom := PortableBundle{
		Policy:    PolicyConfig{AutoRefreshFeedHours: 24},
		VaultKeys: []PortableVaultKey{{ID: "vk-boom", Name: "Boom", APIStyle: "openai", BaseURL: "https://x.com", APIKey: "sk-boom-123456", UpdatedAt: 999}},
	}
	if err = rt.ApplyPortableBundle(ctx, incomingBoom, "replace"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected tx rollback error 'boom', got %v", err)
	}
	if notified != 0 {
		t.Fatalf("expected zero notifyUpdated calls on rollback, got %d", notified)
	}
	if keys, _ := rt.repo.listVaultKeys(ctx); len(keys) != 1 || keys[0].ID != vk.ID {
		t.Fatalf("replace tx rollback must preserve vaultKeys, got %+v", keys)
	}
	if proxies, _ := rt.repo.listProxies(ctx); len(proxies) != 1 || proxies[0].ID != prx.ID {
		t.Fatalf("replace tx rollback must preserve proxies, got %+v", proxies)
	}
	if pol := rt.repo.getPolicy(ctx); pol.AutoRefreshFeedHours != 12 {
		t.Fatalf("replace tx rollback must preserve policy=12, got %d", pol.AutoRefreshFeedHours)
	}
	if _, err = rt.repo.db.ExecContext(ctx, `DROP TRIGGER fail_vk_insert`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}

	// 4. DiffPortableBundle 统计 Policy/CustomFeeds/CustomOffers/OfferStates/Keys/Proxies 且 replace 清理多余条目
	incomingClean := PortableBundle{
		Policy:       PolicyConfig{AutoRefreshFeedHours: 8},
		CustomFeeds:  []FeedSource{{ID: "feed-new", Name: "NewFeed", Kind: "json", URL: "https://new.example.com", Enabled: true, UpdatedAt: 500}},
		CustomOffers: []OfferItem{{ID: "off-new", Title: "NewOffer", Category: "weekly", FirstSeenAt: 500, LastSeenAt: 500}},
		OfferStates:  []OfferState{{OfferID: "off-new", TrackStatus: TrackWatch, Starred: true, UpdatedAt: 500}},
	}
	// replace: policy(updated=1) + 3 new(added=3) + 5 local-only(removed=5: feed-local, off-local, state off-local, prx, vk)
	a, u, k, r := rt.DiffPortableBundle(ctx, incomingClean, "replace")
	if a != 3 || u != 1 || k != 0 || r != 5 {
		t.Fatalf("unexpected replace diff: added=%d updated=%d kept=%d removed=%d", a, u, k, r)
	}
	if err = rt.ApplyPortableBundle(ctx, incomingClean, "replace"); err != nil {
		t.Fatalf("replace apply failed: %v", err)
	}
	if notified != 1 {
		t.Fatalf("expected 1 notifyUpdated after commit, got %d", notified)
	}
	if feeds, _ := rt.repo.listFeeds(ctx); len(filterCustomFeeds(feeds)) != 1 || filterCustomFeeds(feeds)[0].ID != "feed-new" {
		t.Fatalf("expected extra custom feeds purged, got %+v", feeds)
	}
	if offers, _ := rt.repo.listOffers(ctx); len(filterCustomOffers(offers)) != 1 || filterCustomOffers(offers)[0].ID != "off-new" {
		t.Fatalf("expected extra custom offers purged, got %+v", offers)
	}
	if states, _ := rt.repo.listOfferStates(ctx); len(states) != 1 || states[0].OfferID != "off-new" {
		t.Fatalf("expected extra offer states purged, got %+v", states)
	}
	if keys, _ := rt.repo.listVaultKeys(ctx); len(keys) != 0 {
		t.Fatalf("expected vaultKeys cleared on replace, got %+v", keys)
	}
	if proxies, _ := rt.repo.listProxies(ctx); len(proxies) != 0 {
		t.Fatalf("expected proxies cleared on replace, got %+v", proxies)
	}
}

func TestPortableSyncZeroTimestampParityAndDanglingProxyCleanup(t *testing.T) {
	ctx := context.Background()
	rt := newTestRuntime(t, nil)

	// 1. [R2-BUG-2] merge 模式下导入缺失时间戳 (UpdatedAt=0) 不得覆写本地已有记录；新记录正常 added 并补齐时间戳
	localKey := VaultKeyRecord{
		ID: "k-exist", Name: "LocalOriginal", Provider: "P", APIStyle: "openai",
		BaseURL: "https://keep.example/v1", FreeModels: []string{}, Status: "unknown", CreatedAt: 123456, UpdatedAt: 123456,
	}
	if _, err := rt.repo.db.ExecContext(ctx, `
		INSERT INTO freebies_vault_keys (id, name, provider, api_style, base_url, key_sealed, key_mask, free_models_json, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, '', '', '[]', 'unknown', ?, ?)`,
		localKey.ID, localKey.Name, localKey.Provider, localKey.APIStyle, localKey.BaseURL, localKey.CreatedAt, localKey.UpdatedAt,
	); err != nil {
		t.Fatalf("seed local key: %v", err)
	}
	mergeIn := PortableBundle{
		Policy: rt.repo.getPolicy(ctx),
		VaultKeys: []PortableVaultKey{
			{ID: "k-exist", Name: "StaleZeroTS", APIStyle: "openai", BaseURL: "https://stale.example/v1", UpdatedAt: 0},
			{ID: "k-brand-new", Name: "BrandNew", APIStyle: "openai", BaseURL: "https://new.example/v1", UpdatedAt: 0},
		},
	}
	a, u, k, r := rt.DiffPortableBundle(ctx, mergeIn, "merge")
	// policy kept(1) + k-exist kept(1) + k-brand-new added(1)
	if a != 1 || u != 0 || k != 2 || r != 0 {
		t.Fatalf("unexpected zero-TS merge diff: a=%d u=%d k=%d r=%d", a, u, k, r)
	}
	if err := rt.ApplyPortableBundle(ctx, mergeIn, "merge"); err != nil {
		t.Fatalf("ApplyPortableBundle(merge) failed: %v", err)
	}
	gotExist, ok, err := rt.repo.getVaultKey(ctx, "k-exist")
	if err != nil || !ok || gotExist.Name != "LocalOriginal" || gotExist.UpdatedAt != 123456 {
		t.Fatalf("zero-TS incoming key must not overwrite local record: ok=%v rec=%+v err=%v", ok, gotExist, err)
	}
	gotNew, ok, err := rt.repo.getVaultKey(ctx, "k-brand-new")
	if err != nil || !ok || gotNew.UpdatedAt <= 0 {
		t.Fatalf("new zero-TS key must be inserted with non-zero UpdatedAt: ok=%v rec=%+v err=%v", ok, gotNew, err)
	}

	// 2. [R2-BUG-3] replace 同步清理悬空 proxy_id，保留有效 proxy_id 与 "direct"
	replaceIn := PortableBundle{
		Policy: PolicyConfig{AutoRefreshFeedHours: 6},
		Proxies: []PortableProxy{
			{ID: "px_valid", Name: "ValidProxy", Scheme: "http", Host: "127.0.0.1", Port: 7890, Enabled: true, UpdatedAt: 500},
		},
		VaultKeys: []PortableVaultKey{
			{ID: "k_dangling", Name: "Dangling", APIStyle: "openai", BaseURL: "https://a.example/v1", ProxyID: "px_missing", UpdatedAt: 500},
			{ID: "k_valid", Name: "Valid", APIStyle: "openai", BaseURL: "https://b.example/v1", ProxyID: "px_valid", UpdatedAt: 500},
			{ID: "k_direct", Name: "Direct", APIStyle: "openai", BaseURL: "https://c.example/v1", ProxyID: "direct", UpdatedAt: 500},
		},
	}
	if err := rt.ApplyPortableBundle(ctx, replaceIn, "replace"); err != nil {
		t.Fatalf("ApplyPortableBundle(replace) failed: %v", err)
	}
	for id, want := range map[string]string{"k_dangling": "", "k_valid": "px_valid", "k_direct": "direct"} {
		rec, exists, gErr := rt.repo.getVaultKey(ctx, id)
		if gErr != nil || !exists || rec.ProxyID != want {
			t.Fatalf("key %s proxy_id mismatch: got %q want %q (exists=%v err=%v)", id, rec.ProxyID, want, exists, gErr)
		}
	}
}
