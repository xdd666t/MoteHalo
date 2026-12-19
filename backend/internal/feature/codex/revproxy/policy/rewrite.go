package policy

import (
	"encoding/json"
	"strings"

	"motehalo/backend/internal/feature/codex/revproxy/gateway"
)

const MaxRewriteBodyBytes = 2 * 1024 * 1024

// RewriteResult 描述一次无侵入请求体改写的元数据结果。
type RewriteResult struct {
	Body           []byte
	OriginalModel  string
	EffectiveModel string
	Stream         bool
	Changed        bool
}

func (g *Guard) NeedsRewrite(clientID string) bool {
	if g == nil {
		return false
	}
	g.mu.RLock()
	opts := g.options
	client := g.clients[clientID]
	g.mu.RUnlock()
	return len(opts.ModelAliases) > 0 ||
		len(client.ModelAliases) > 0 ||
		strings.TrimSpace(opts.DefaultReasoning) != "" ||
		strings.TrimSpace(client.DefaultReasoning) != "" ||
		strings.TrimSpace(opts.DefaultServiceTier) != "" ||
		strings.TrimSpace(client.DefaultServiceTier) != ""
}

// RewriteBody 按「客户端覆写 > 全局规则」对 JSON 请求体执行模型别名、推理强度与服务层级改写。
func (g *Guard) RewriteBody(clientID, path string, raw []byte) RewriteResult {
	res := RewriteResult{Body: raw}
	if g == nil || len(raw) == 0 || len(raw) > MaxRewriteBodyBytes {
		return res
	}
	g.mu.RLock()
	opts := g.options
	client := g.clients[clientID]
	g.mu.RUnlock()

	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return res
	}
	if orig, ok := doc["model"].(string); ok {
		res.OriginalModel = strings.TrimSpace(orig)
		res.EffectiveModel = res.OriginalModel
	}
	if stream, ok := doc["stream"].(bool); ok {
		res.Stream = stream
	}
	if mapped, ok := resolveAlias(res.OriginalModel, client.ModelAliases, opts.ModelAliases); ok && mapped != res.OriginalModel {
		doc["model"] = mapped
		res.EffectiveModel = mapped
		res.Changed = true
	}
	if applyReasoning(doc, path, client, opts) {
		res.Changed = true
	}
	if applyServiceTier(doc, client, opts) {
		res.Changed = true
	}
	if !res.Changed {
		return res
	}
	enc, err := json.Marshal(doc)
	if err != nil {
		return RewriteResult{Body: raw, OriginalModel: res.OriginalModel, EffectiveModel: res.OriginalModel, Stream: res.Stream}
	}
	res.Body = enc
	return res
}

func resolveAlias(model string, layers ...map[string]string) (string, bool) {
	if model == "" {
		return "", false
	}
	low := strings.ToLower(model)
	for _, table := range layers {
		if len(table) == 0 {
			continue
		}
		if exact, ok := findExactAlias(low, table); ok {
			return exact, true
		}
		if prefix, ok := findPrefixAlias(low, table); ok {
			return prefix, true
		}
	}
	return "", false
}

func findExactAlias(low string, table map[string]string) (string, bool) {
	for k, v := range table {
		if strings.ToLower(strings.TrimSpace(k)) == low {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

func findPrefixAlias(low string, table map[string]string) (string, bool) {
	bestLen := -1
	bestTarget := ""
	for k, v := range table {
		pat := strings.ToLower(strings.TrimSpace(k))
		if !strings.HasSuffix(pat, "*") {
			continue
		}
		prefix := strings.TrimSuffix(pat, "*")
		if strings.HasPrefix(low, prefix) && len(prefix) > bestLen {
			bestLen = len(prefix)
			bestTarget = strings.TrimSpace(v)
		}
	}
	return bestTarget, bestLen >= 0
}

func applyReasoning(doc map[string]any, path string, client gateway.Client, opts gateway.Options) bool {
	effort := strings.ToLower(strings.TrimSpace(client.DefaultReasoning))
	force := effort != ""
	if effort == "" {
		effort = strings.ToLower(strings.TrimSpace(opts.DefaultReasoning))
		force = opts.ForceReasoning
	}
	if effort == "" {
		return false
	}
	lowPath := strings.ToLower(path)
	if strings.Contains(lowPath, "/responses") {
		existing, _ := doc["reasoning"].(map[string]any)
		if existing != nil {
			if cur, _ := existing["effort"].(string); strings.TrimSpace(cur) != "" && !force {
				return false
			}
			existing["effort"] = effort
			doc["reasoning"] = existing
			return true
		}
		doc["reasoning"] = map[string]any{"effort": effort}
		return true
	}
	if cur, _ := doc["reasoning_effort"].(string); strings.TrimSpace(cur) != "" && !force {
		return false
	}
	doc["reasoning_effort"] = effort
	return true
}

func applyServiceTier(doc map[string]any, client gateway.Client, opts gateway.Options) bool {
	tier := strings.ToLower(strings.TrimSpace(client.DefaultServiceTier))
	force := tier != ""
	if tier == "" {
		tier = strings.ToLower(strings.TrimSpace(opts.DefaultServiceTier))
		force = opts.ForceServiceTier
	}
	if tier == "" {
		return false
	}
	if cur, _ := doc["service_tier"].(string); strings.TrimSpace(cur) != "" && !force {
		return false
	}
	doc["service_tier"] = tier
	return true
}
