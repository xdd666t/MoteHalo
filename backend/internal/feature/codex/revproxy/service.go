package revproxy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"mote/backend/internal/feature/codex/revproxy/gateway"
	"mote/backend/internal/feature/codex/revproxy/meter"
)

type restoringKey struct{}

func Restoring(ctx context.Context) bool                { return ctx.Value(restoringKey{}) == true }
func (m *Manager) FlushCredentials(ctx context.Context) { m.syncBackRotatedTokens(ctx) }
func supportsAdvanced(e EngineInfo) bool                { return e.Source == "managed" && gateway.Advanced(e.Version) }
func keepService(c Config) bool {
	if c.Independent {
		return true
	}
	for _, client := range c.Clients {
		if client.Enabled {
			return true
		}
	}
	return false
}

func publicClients(c Config) []gateway.Client {
	out := []gateway.Client{{ID: "default", Name: "Codex · 默认", Enabled: true}}
	for _, v := range c.Clients {
		v.Sealed = ""
		out = append(out, v)
	}
	return out
}

func (m *Manager) clientKeys(c Config) map[string]string {
	out := map[string]string{}
	for _, v := range c.Clients {
		if v.Enabled {
			out[v.ID] = m.deps.Svc.Host.OpenSecret(v.Sealed)
		}
	}
	return out
}

func (m *Manager) startService(ctx context.Context) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	running := m.IsRunning()
	if !running {
		if err := m.startRuntimeLockedWrap(ctx); err != nil {
			m.recordLastError(err.Error())
			return m.StatusSnapshot(ctx), err
		}
	}
	_, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error { c.Independent = c.Independent || !c.ActiveMode; c.Resume = true; return nil })
	if err != nil && !running {
		_ = m.stopProcessesOnly()
	}
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), err
}

type clientPatch struct {
	Action, ID, Name string
	Enabled          bool
}

func (m *Manager) updateClient(ctx context.Context, in clientPatch) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	prev := m.store.GetConfig(m.deps.Svc.Host)
	in.Name = strings.TrimSpace(in.Name)
	if (in.Action == "create" || in.Action == "rename") && (in.Name == "" || len([]rune(in.Name)) > 40) {
		return m.StatusSnapshot(ctx), errors.New("请输入 1–40 字的客户端名称")
	}
	next, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		if in.Action == "create" {
			sealed, err := m.deps.Svc.Host.SealSecret(generateRandomSecret("sk-mote-client-", 24))
			if err != nil || sealed == "" {
				return errors.New("无法加密客户端配置")
			}
			c.Clients = append(c.Clients, gateway.Client{ID: generateRandomSecret("tool-", 8), Name: in.Name, Enabled: true, Sealed: sealed})
			return nil
		}
		for i, v := range c.Clients {
			if v.ID != in.ID {
				continue
			}
			switch in.Action {
			case "remove":
				c.Clients = append(c.Clients[:i], c.Clients[i+1:]...)
			case "toggle":
				c.Clients[i].Enabled = in.Enabled
			case "rename":
				c.Clients[i].Name = in.Name
			default:
				return errors.New("未知操作")
			}
			return nil
		}
		return errors.New("客户端不存在")
	})
	if err == nil && m.IsRunning() && in.Action != "rename" {
		err = m.reloadClients(ctx, prev, next)
	}
	if err == nil {
		m.emitUpdated()
	}
	return m.StatusSnapshot(ctx), err
}

func (m *Manager) reloadClients(ctx context.Context, prev, next Config) error {
	m.mu.Lock()
	obs, port := m.obs, m.internalPort
	m.mu.Unlock()
	if obs == nil {
		return errors.New("网关已停止")
	}
	write := func(cfg Config) error {
		_, err := m.writeCLIProxyConfigYAML(port, m.PlainAPIKey(), openWithHost(m.deps.Svc.Host, cfg.MgmtKeySealed), cfg.RoutingStrategy, m.resolveEffectiveProxyURL(""))
		return err
	}
	if err := write(next); err != nil {
		return errors.Join(err, m.restoreConfig(prev))
	}
	keys := m.clientKeys(next)
	obs.Watch(keys, m.emitActivity)
	for id, key := range keys {
		if m.clientKeys(prev)[id] == key {
			continue
		}
		if err := gateway.AwaitModels(ctx, port, key); err != nil {
			rollback := m.restoreConfig(prev)
			obs.Watch(m.clientKeys(prev), m.emitActivity)
			return errors.Join(err, rollback, write(prev))
		}
	}
	return nil
}

func (m *Manager) restoreConfig(prev Config) error {
	_, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error { *c = prev; return nil })
	return err
}

func (m *Manager) waitForIdle(ctx context.Context) error {
	m.mu.Lock()
	obs := m.obs
	m.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for len(obs.Active()) > 0 {
		if time.Now().After(deadline) {
			return errors.New("仍有请求或长连接，已保留原配置。请等待结束或确认重启")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	return nil
}

func (m *Manager) applyRestart(ctx context.Context, prev, next Config, force bool) error {
	if !force {
		if err := m.waitForIdle(ctx); err != nil {
			return errors.Join(err, m.restoreConfig(prev))
		}
	}
	err := m.startRuntimeLockedWrap(ctx)
	changed := prev.Port != next.Port || prev.APIKeySealed != next.APIKeySealed
	rewrite := func(c Config) error {
		pl, creds, label, e := m.resolveBoundOAuthForApply(ctx, c.BoundOAuthAccountID)
		if e != nil {
			return e
		}
		return m.hotApplyBoundOAuth(ctx, c, pl, creds, label, "")
	}
	applied := err == nil && next.ActiveMode && changed
	if applied {
		err = rewrite(next)
	}
	if err == nil {
		return nil
	}
	rollback := m.restoreConfig(prev)
	if rollback == nil {
		rollback = m.startRuntimeLockedWrap(context.WithoutCancel(ctx))
	}
	if rollback == nil && applied {
		rollback = rewrite(prev)
	}
	if rollback != nil {
		err = fmt.Errorf("%w，回退失败: %v", err, rollback)
		m.recordLastError(err.Error())
	}
	m.emitUpdated()
	return err
}

func (m *Manager) emitActivity() {
	if b, ok := m.deps.Svc.Host.(interface{ Broadcast(string, any) }); ok {
		m.mu.Lock()
		obs := m.obs
		m.mu.Unlock()
		b.Broadcast("codex.revproxy.activity", map[string]any{"active": obs.Active()})
	}
}

func (m *Manager) pollUsage(ctx context.Context, port int, key string) {
	for range 8 {
		items, err := meter.PopUsage(ctx, port, key)
		if ctx.Err() != nil {
			return
		}
		m.mu.Lock()
		before := m.meterError
		m.meterError = ""
		if err != nil {
			m.meterError = err.Error()
		}
		changed := before != m.meterError
		m.mu.Unlock()
		if changed {
			m.emitUpdated()
		}
		if err != nil || len(items) == 0 {
			return
		}
		keys := m.clientKeys(m.store.GetConfig(m.deps.Svc.Host))
		keys["default"] = m.PlainAPIKey()
		quotaChanged := false
		records := make([]RequestLogRecord, 0, len(items))
		for _, item := range items {
			rec, ok := item.Record(m.deps.EstimateModelCost)
			if !ok {
				continue
			}
			m.attribute(&rec, item.AuthID, item.AuthIndex, item.Source)
			if changed, err := meter.ApplyEngineQuota(ctx, m.deps.Svc, rec.AccountID, item); err != nil {
				m.appendProcessLogLine("保存引擎额度失败: " + err.Error())
			} else if changed {
				quotaChanged = true
			}
			rec.ClientID = clientForKey(keys, item.ClientKey)
			records = append(records, rec)
		}
		if len(records) > 0 {
			m.commitUsage(records, true)
		}
		if quotaChanged {
			m.notifyAllChanged()
		}
		if len(items) < 64 {
			return
		}
	}
}

func clientForKey(keys map[string]string, key string) string {
	if key != "" {
		for id, k := range keys {
			if k == key {
				return id
			}
		}
	}
	return ""
}

func (m *Manager) undoSwitch(ctx context.Context, applied ApplyProxyResult, keep bool, cause error) error {
	if safety := m.deps.Svc.SwitchSafety; safety != nil && applied.SnapshotID != "" {
		if _, err := safety.RollbackSnapshot(context.WithoutCancel(ctx), applied.SnapshotID); err != nil {
			return errors.Join(cause, fmt.Errorf("恢复直连快照失败，已保留服务: %w", err))
		}
	}
	if !keep {
		return errors.Join(cause, m.stopProcessesOnly())
	}
	return cause
}
