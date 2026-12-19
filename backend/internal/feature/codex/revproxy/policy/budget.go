package policy

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/feature/codex/revproxy/gateway"
)

// ClientSpendSnapshot 描述单个客户端当前的日/月累计消耗。
type ClientSpendSnapshot struct {
	DayTokens int64   `json:"dayTokens"`
	DayCost   float64 `json:"dayCost"`
	MonthCost float64 `json:"monthCost"`
}

type clientCounter struct {
	dayKey    string
	monthKey  string
	dayTokens int64
	dayCost   float64
	monthCost float64
}

// DenyError 表示请求被客户端策略或预算拦截。
type DenyError struct {
	Status  int
	Type    string
	Code    string
	Message string
}

func (e *DenyError) Error() string { return e.Message }

// Guard 维护客户端预算累计、模型白名单与请求体改写规则，支持热更新与并发读写。
type Guard struct {
	mu      sync.RWMutex
	options gateway.Options
	clients map[string]gateway.Client
	spend   map[string]*clientCounter
}

func NewGuard() *Guard {
	return &Guard{
		options: gateway.Defaults(),
		clients: make(map[string]gateway.Client),
		spend:   make(map[string]*clientCounter),
	}
}

func (g *Guard) Configure(opts gateway.Options, clients []gateway.Client) {
	if g == nil {
		return
	}
	next := make(map[string]gateway.Client, len(clients))
	for _, c := range clients {
		next[c.ID] = c
	}
	g.mu.Lock()
	g.options = opts
	g.clients = next
	g.mu.Unlock()
}

func (g *Guard) SeedSpend(now time.Time, today, month map[string]ClientSpendSnapshot) {
	if g == nil {
		return
	}
	dk, mk := dayKey(now), monthKey(now)
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, v := range today {
		c := g.counterLocked(id, dk, mk)
		c.dayTokens = v.DayTokens
		c.dayCost = v.DayCost
	}
	for id, v := range month {
		c := g.counterLocked(id, dk, mk)
		c.monthCost = v.MonthCost
	}
}

func (g *Guard) RecordUsage(clientID string, tokens int64, costUSD float64, now time.Time) {
	if g == nil || clientID == "" || (tokens <= 0 && costUSD <= 0) {
		return
	}
	dk, mk := dayKey(now), monthKey(now)
	g.mu.Lock()
	c := g.counterLocked(clientID, dk, mk)
	if tokens > 0 {
		c.dayTokens += tokens
	}
	if costUSD > 0 {
		c.dayCost += costUSD
		c.monthCost += costUSD
	}
	g.mu.Unlock()
}

func (g *Guard) ResetSpend() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.spend = make(map[string]*clientCounter)
	g.mu.Unlock()
}

func (g *Guard) SpendForClient(clientID string, now time.Time) ClientSpendSnapshot {
	if g == nil || clientID == "" {
		return ClientSpendSnapshot{}
	}
	dk, mk := dayKey(now), monthKey(now)
	g.mu.RLock()
	defer g.mu.RUnlock()
	c := g.spend[clientID]
	if c == nil {
		return ClientSpendSnapshot{}
	}
	var out ClientSpendSnapshot
	if c.dayKey == dk {
		out.DayTokens = c.dayTokens
		out.DayCost = c.dayCost
	}
	if c.monthKey == mk {
		out.MonthCost = c.monthCost
	}
	return out
}

func (g *Guard) CheckRequest(clientID, model string, now time.Time) *DenyError {
	if g == nil || clientID == "" {
		return nil
	}
	dk, mk := dayKey(now), monthKey(now)
	g.mu.RLock()
	client, exists := g.clients[clientID]
	counter := g.spend[clientID]
	g.mu.RUnlock()
	if !exists {
		return nil
	}
	if model != "" && len(client.AllowedModels) > 0 && !matchesAnyPattern(model, client.AllowedModels) {
		return &DenyError{
			Status:  http.StatusForbidden,
			Type:    "permission_error",
			Code:    "model_not_allowed",
			Message: fmt.Sprintf("client %q is not allowed to access model %q", client.Name, model),
		}
	}
	return checkBudget(client, counter, dk, mk)
}

func checkBudget(client gateway.Client, c *clientCounter, dk, mk string) *DenyError {
	if c == nil {
		return nil
	}
	if client.DailyTokenLimit > 0 && c.dayKey == dk && c.dayTokens >= client.DailyTokenLimit {
		return &DenyError{
			Status:  http.StatusTooManyRequests,
			Type:    "rate_limit_error",
			Code:    "client_daily_token_limit",
			Message: fmt.Sprintf("client %q reached daily token limit (%d)", client.Name, client.DailyTokenLimit),
		}
	}
	if client.DailyCostLimitUSD > 0 && c.dayKey == dk && c.dayCost >= client.DailyCostLimitUSD {
		return &DenyError{
			Status:  http.StatusTooManyRequests,
			Type:    "rate_limit_error",
			Code:    "client_daily_cost_limit",
			Message: fmt.Sprintf("client %q reached daily budget limit ($%.2f)", client.Name, client.DailyCostLimitUSD),
		}
	}
	if client.MonthlyCostLimitUSD > 0 && c.monthKey == mk && c.monthCost >= client.MonthlyCostLimitUSD {
		return &DenyError{
			Status:  http.StatusTooManyRequests,
			Type:    "rate_limit_error",
			Code:    "client_monthly_cost_limit",
			Message: fmt.Sprintf("client %q reached monthly budget limit ($%.2f)", client.Name, client.MonthlyCostLimitUSD),
		}
	}
	return nil
}

func (g *Guard) counterLocked(id, dk, mk string) *clientCounter {
	c := g.spend[id]
	if c == nil {
		c = &clientCounter{dayKey: dk, monthKey: mk}
		g.spend[id] = c
		return c
	}
	if c.dayKey != dk {
		c.dayKey = dk
		c.dayTokens = 0
		c.dayCost = 0
	}
	if c.monthKey != mk {
		c.monthKey = mk
		c.monthCost = 0
	}
	return c
}

func matchesAnyPattern(value string, patterns []string) bool {
	target := strings.ToLower(strings.TrimSpace(value))
	for _, raw := range patterns {
		pat := strings.ToLower(strings.TrimSpace(raw))
		if pat == "" {
			continue
		}
		if pat == "*" || pat == target {
			return true
		}
		if strings.HasSuffix(pat, "*") && strings.HasPrefix(target, strings.TrimSuffix(pat, "*")) {
			return true
		}
	}
	return false
}

func dayKey(t time.Time) string   { return t.Format("2006-01-02") }
func monthKey(t time.Time) string { return t.Format("2006-01") }
