package reset

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
	"mote/backend/internal/feature/codex/proto"
)

const (
	ResetCreditsURL = "https://chatgpt.com/backend-api/wham/rate-limit-reset-credits"
	resetCreditsURL = ResetCreditsURL
	resetCreditTTL  = 15 * time.Minute
)

var errResetUnknown = errors.New("重置结果未确认，请先在 Codex 核对，勿重复操作")

type Deps struct {
	Svc              spi.RuntimeServices
	OpenCredentials  func(acc spi.StoredAccount) proto.Credentials
	ApplyAuthHeaders func(ctx context.Context, req *http.Request)
}

type ResetCreditResult struct {
	AvailableCount int                     `json:"availableCount"`
	Credits        []proto.ResetCreditTime `json:"credits"`
	CheckedAt      int64                   `json:"checkedAt"`
	Confirmation   string                  `json:"confirmation,omitempty"`
	creditID       string
}

type resetCreditEntry struct {
	result              ResetCreditResult
	err                 error
	until               time.Time
	recordedAt          int64
	refreshedAt         int64
	quotaUpdatedAt      int64
	creds               string
	consumedPendingSync bool
	unknownReset        bool
	prevAvailableCount  int
}

type Engine struct {
	deps         Deps
	mu           sync.Mutex
	entries      map[[3]string]resetCreditEntry
	backoffUntil time.Time
}

func NewEngine(deps Deps) *Engine {
	return &Engine{deps: deps}
}

func (e *Engine) UpdateDeps(deps Deps) {
	e.mu.Lock()
	e.deps = deps
	e.mu.Unlock()
}

func (e *Engine) BackoffUntil() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.backoffUntil
}

func (e *Engine) ClearEntries() {
	e.mu.Lock()
	e.entries = nil
	e.mu.Unlock()
}

func (e *Engine) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("codex.consumeResetCredit", e.ConsumeResetCredit)
	reg.Register("codex.cachedResetTimes", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			AccountID string `json:"accountId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return e.CachedResetTimes(ctx, strings.TrimSpace(in.AccountID))
	})
	reg.Register("codex.getResetCreditTimes", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			AccountID string `json:"accountId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return e.GetResetCreditTimes(ctx, strings.TrimSpace(in.AccountID))
	})
}

func creditDocKey(key [3]string) string {
	data, _ := json.Marshal(key)
	return fmt.Sprintf("reset-times:%x", sha256.Sum256(data))
}

func quotaUpdatedAtMs(acc spi.StoredAccount) int64 {
	if q := proto.DecodeQuota(acc); q != nil {
		return q.UpdatedAt
	}
	return 0
}

func newResetCreditErrorEntry(acc spi.StoredAccount, err error, until time.Time, now time.Time) resetCreditEntry {
	return resetCreditEntry{
		err:            err,
		until:          until,
		recordedAt:     now.UnixMilli(),
		refreshedAt:    acc.LastRefreshedAt,
		quotaUpdatedAt: quotaUpdatedAtMs(acc),
		creds:          acc.CredentialsSealed,
	}
}

func (r ResetCreditResult) matches(acc spi.StoredAccount, now time.Time) bool {
	if r.CheckedAt <= 0 || r.CheckedAt > now.UnixMilli() || r.AvailableCount < 0 || len(r.Credits) > r.AvailableCount {
		return false
	}
	for _, credit := range r.Credits {
		if credit.ExpiresAt > 0 && credit.ExpiresAt <= now.UnixMilli() {
			return false
		}
	}
	q := proto.DecodeQuota(acc)
	if q == nil || q.UpdatedAt <= r.CheckedAt {
		return true
	}
	if q.ResetCreditsAvailable != r.AvailableCount {
		return false
	}
	for i, v := range q.ResetCredits {
		if i >= len(r.Credits) {
			return false
		}
		c := r.Credits[i]
		if (v.ExpiresAt > 0 && v.ExpiresAt != c.ExpiresAt) || (v.GrantedAt > 0 && v.GrantedAt != c.GrantedAt) {
			return false
		}
	}
	return true
}

func (e resetCreditEntry) isValidFor(acc spi.StoredAccount, now time.Time) bool {
	if !now.Before(e.until) {
		return false
	}
	if e.err == nil {
		return e.result.matches(acc, now)
	}
	if e.consumedPendingSync {
		return quotaUpdatedAtMs(acc) <= e.recordedAt
	}
	if e.unknownReset {
		if q := proto.DecodeQuota(acc); q != nil && q.UpdatedAt > e.recordedAt && q.ResetCreditsAvailable < e.prevAvailableCount {
			return false
		}
		return true
	}
	return acc.LastRefreshedAt == e.refreshedAt &&
		quotaUpdatedAtMs(acc) == e.quotaUpdatedAt &&
		acc.CredentialsSealed == e.creds
}

func formatResetWait(d time.Duration) string {
	secs := max(1, int(math.Ceil(d.Seconds())))
	if secs < 60 {
		return fmt.Sprintf("%d秒", secs)
	}
	if secs < 3600 {
		mins := secs / 60
		rem := secs % 60
		if rem == 0 {
			return fmt.Sprintf("%d分钟", mins)
		}
		return fmt.Sprintf("%d分%d秒", mins, rem)
	}
	hours := secs / 3600
	mins := (secs % 3600) / 60
	if mins == 0 {
		return fmt.Sprintf("%d小时", hours)
	}
	return fmt.Sprintf("%d小时%d分钟", hours, mins)
}

func (e *Engine) checkRateLimit(host spi.HostServices, id string, now time.Time) error {
	if now.Before(e.backoffUntil) {
		return fmt.Errorf("Codex 正在限流，请约 %s 后再试", formatResetWait(e.backoffUntil.Sub(now)))
	}
	if env, ok := host.(*hostenv.Env); ok && env != nil && env.RiskGuard != nil {
		if rem, _ := env.RiskGuard.AccountBackoffRemaining(proto.PlatformID, id, now); rem > 0 {
			return fmt.Errorf("该账号刚触发限流，请约 %s 后再试", formatResetWait(rem))
		}
	}
	return nil
}

func (e *Engine) reserveSpace(now time.Time) bool {
	if e.entries == nil {
		e.entries = make(map[[3]string]resetCreditEntry)
	}
	for k, entry := range e.entries {
		if !now.Before(entry.until) {
			delete(e.entries, k)
		}
	}
	return len(e.entries) < 128
}

func resetAllowed(acc spi.StoredAccount, pl proto.Payload) bool {
	return pl.AuthMode == "oauth" && !acc.RequiresReauth && !pl.DeviceRestricted && !pl.TokenRevoked &&
		acc.Status != "disabled" && acc.Status != "banned" && acc.QuotaError == ""
}

func identityMismatch(a, b string) bool {
	return a != "" && b != "" && !strings.EqualFold(a, b)
}

func (e *Engine) resetIdentity(acc spi.StoredAccount, pl proto.Payload) (proto.Identity, string, error) {
	creds := e.deps.OpenCredentials(acc)
	if creds.AccessToken == "" || proto.IsJWTExpired(creds.AccessToken) {
		return proto.Identity{}, "", errors.New("登录凭据已过期，请等待账号同步")
	}
	ident := proto.ExtractIdentity(creds.IDToken, creds.AccessToken)
	accountID := spi.NonEmptyOr(pl.AccountID, ident.AccountID)
	if accountID == "" || identityMismatch(ident.AccountID, pl.AccountID) || proto.UserIDsConflict(ident.UserID, pl.UserID) || proto.CheckCredentialIdentityMismatch(acc, pl, creds) != "" {
		return proto.Identity{}, "", errors.New("无法确认账号身份，已停止操作")
	}
	return proto.Identity{AccountID: accountID, UserID: spi.NonEmptyOr(pl.UserID, ident.UserID)}, creds.AccessToken, nil
}

func (e *Engine) doCreditRequest(req *http.Request, accountID, token string) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("ChatGPT-Account-Id", accountID)
	e.deps.ApplyAuthHeaders(req.Context(), req)
	client := *e.deps.Svc.Host.HTTPClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(req)
}

func (r *ResetCreditResult) prepareReset(raw json.RawMessage) {
	if len(r.Credits) == 0 || len(r.Credits) != r.AvailableCount {
		return
	}
	first := r.Credits[0]
	if first.ExpiresAt <= r.CheckedAt {
		return
	}
	var records []struct {
		ID         string `json:"id"`
		Status     string `json:"status"`
		Type       string `json:"reset_type"`
		Expires    any    `json:"expires_at"`
		Granted    any    `json:"granted_at"`
		Applicable *bool  `json:"applicable"`
	}
	if json.Unmarshal(raw, &records) != nil {
		return
	}
	for _, item := range records {
		if item.Status != "available" || hostenv.ParseTimestampMs(item.Expires) != first.ExpiresAt || hostenv.ParseTimestampMs(item.Granted) != first.GrantedAt {
			continue
		}
		if item.ID == "" || strings.TrimSpace(item.ID) != item.ID || (item.Type != "" && item.Type != "codex_rate_limits") || (item.Applicable != nil && !*item.Applicable) || first.GrantedAt > r.CheckedAt {
			return
		}
		var b [16]byte
		_, _ = rand.Read(b[:])
		b[6] = b[6]&15 | 64
		b[8] = b[8]&63 | 128
		r.Confirmation = fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
		r.creditID = item.ID
		return
	}
}

func (e *Engine) CachedResetTimes(ctx context.Context, id string) (*ResetCreditResult, error) {
	acc, ok, err := e.deps.Svc.Store.GetAccount(ctx, id)
	if err != nil || !ok || acc.ID != id || acc.Platform != proto.PlatformID {
		return nil, err
	}
	pl := proto.DecodePayload(acc)
	if !resetAllowed(acc, pl) {
		return nil, nil
	}
	key := [3]string{id, pl.AccountID, pl.UserID}
	raw, found, err := e.deps.Svc.Store.GetRawDocument(ctx, creditDocKey(key))
	if err != nil || !found {
		return nil, err
	}
	var r ResetCreditResult
	now := time.Now()
	if json.Unmarshal([]byte(raw), &r) != nil || !r.matches(acc, now) || now.Sub(time.UnixMilli(r.CheckedAt)) > 30*24*time.Hour || len(r.Credits) != r.AvailableCount {
		return nil, nil
	}
	for _, c := range r.Credits {
		if c.ExpiresAt <= 0 {
			return nil, nil
		}
	}
	r.Confirmation = ""
	return &r, nil
}

func (e *Engine) GetResetCreditTimes(ctx context.Context, id string) (ResetCreditResult, error) {
	var empty ResetCreditResult
	if id == "" || e.deps.Svc.Store == nil || e.deps.Svc.Host == nil {
		return empty, errors.New("无法读取账号")
	}
	acc, found, err := e.deps.Svc.Store.GetAccount(ctx, id)
	if err != nil || !found || acc.Platform != proto.PlatformID || acc.ID != id {
		return empty, errors.New("找不到对应的 Codex 账号")
	}
	pl := proto.DecodePayload(acc)
	if !resetAllowed(acc, pl) {
		return empty, errors.New("账号状态异常，已暂停查询有效期")
	}
	if !e.mu.TryLock() {
		return empty, errors.New("正在查询有效期，请稍后再试")
	}
	defer e.mu.Unlock()
	now := time.Now()
	key := [3]string{id, pl.AccountID, pl.UserID}
	if entry, ok := e.entries[key]; ok && entry.isValidFor(acc, now) {
		result := entry.result
		result.Credits = slices.Clone(result.Credits)
		return result, entry.err
	}
	if err := e.checkRateLimit(e.deps.Svc.Host, id, now); err != nil {
		return empty, err
	}
	delete(e.entries, key)
	if !e.reserveSpace(now) {
		return empty, errors.New("查询次数过多，请稍后再试")
	}
	result, wait, err := e.requestResetCreditTimes(ctx, acc, pl)
	now = time.Now()
	if wait > 0 {
		e.backoffUntil = now.Add(wait)
	}
	if err == nil {
		snapshot := result
		snapshot.Confirmation = ""
		raw, eErr := json.Marshal(snapshot)
		if eErr != nil {
			return empty, eErr
		}
		if eErr = e.deps.Svc.Store.PutRawDocument(ctx, creditDocKey(key), string(raw)); eErr != nil {
			return empty, eErr
		}
		e.entries[key] = resetCreditEntry{result: result, until: now.Add(resetCreditTTL)}
	} else {
		e.entries[key] = newResetCreditErrorEntry(acc, err, now.Add(5*time.Minute), now)
	}
	result.Credits = slices.Clone(result.Credits)
	return result, err
}

func (e *Engine) requestResetCreditTimes(ctx context.Context, acc spi.StoredAccount, pl proto.Payload) (ResetCreditResult, time.Duration, error) {
	var empty ResetCreditResult
	ident, token, err := e.resetIdentity(acc, pl)
	if err != nil {
		return empty, 0, err
	}
	id, accountID, userID := acc.ID, ident.AccountID, ident.UserID
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if e.deps.Svc.Proxy != nil {
		ctx = e.deps.Svc.Proxy.WithAccountProxy(ctx, proto.PlatformID, id)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resetCreditsURL, nil)
	if err != nil {
		return empty, 0, err
	}
	resp, err := e.doCreditRequest(req, accountID, token)
	if err != nil {
		return empty, 0, errors.New("查询有效期失败，请稍后再试")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		wait := hostenv.ParseRetryAfterDuration(resp.Header)
		cooldown := e.deps.Svc.Host.RecordRateLimit(proto.PlatformID, id, wait, "codex_reset_credits_429", true)
		return empty, max(wait, cooldown, resetCreditTTL), errors.New("Codex 正在限流，已暂停查询")
	}
	if resp.StatusCode != http.StatusOK {
		return empty, 0, errors.New("Codex 未返回有效期，请稍后再试")
	}
	const limit = 128 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	var payload struct {
		proto.ResetCreditSummary
		AccountID string `json:"account_id"`
		UserID    string `json:"user_id"`
	}
	if err != nil || len(body) > limit || json.Unmarshal(body, &payload) != nil ||
		payload.AvailableCount == nil || *payload.AvailableCount < 0 ||
		identityMismatch(payload.AccountID, accountID) || proto.UserIDsConflict(payload.UserID, userID) {
		return empty, 0, errors.New("无法核实该账号的重置明细")
	}
	count, credits := payload.Available()
	if credits == nil {
		credits = []proto.ResetCreditTime{}
	}
	result := ResetCreditResult{AvailableCount: count, Credits: credits, CheckedAt: time.Now().UnixMilli()}
	result.prepareReset(payload.Credits)
	return result, 0, nil
}

func (e *Engine) ConsumeResetCredit(ctx context.Context, raw json.RawMessage) (any, error) {
	in, err := contract.DecodeParams[struct {
		AccountID    string `json:"accountId"`
		Confirmation string `json:"confirmation"`
	}](raw)
	if err != nil || in.AccountID == "" || in.Confirmation == "" {
		return nil, errors.New("请先查询并确认重置次数")
	}
	id := in.AccountID
	if !e.mu.TryLock() {
		return nil, errors.New("已有操作进行中，请勿重复提交")
	}
	defer e.mu.Unlock()
	lock := e.deps.Svc.Host.LockForAccount(proto.PlatformID, id)
	if !lock.TryLock() {
		return nil, errors.New("账号正在同步，请稍后再试")
	}
	defer lock.Unlock()
	acc, ok, err := e.deps.Svc.Store.GetAccount(ctx, id)
	pl := proto.DecodePayload(acc)
	if err != nil || !ok || acc.ID != id || acc.Platform != proto.PlatformID || !resetAllowed(acc, pl) {
		return nil, errors.New("账号状态异常，无法重置")
	}
	key := [3]string{id, pl.AccountID, pl.UserID}
	entry := e.entries[key]
	r := entry.result
	now := time.Now()
	if r.Confirmation != in.Confirmation || r.creditID == "" || !now.Before(entry.until) || r.Credits[0].ExpiresAt <= now.UnixMilli() {
		return nil, errors.New("重置明细已失效，请重新查询")
	}
	if !r.matches(acc, now) {
		return nil, errors.New("可用次数已变化，请稍后再查")
	}
	if err := e.checkRateLimit(e.deps.Svc.Host, id, now); err != nil {
		return nil, err
	}
	return e.executeConsumeReset(ctx, acc, pl, key, r, now)
}

func (e *Engine) executeConsumeReset(
	ctx context.Context,
	acc spi.StoredAccount,
	pl proto.Payload,
	key [3]string,
	r ResetCreditResult,
	now time.Time,
) (any, error) {
	ident, token, err := e.resetIdentity(acc, pl)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if e.deps.Svc.Proxy != nil {
		ctx = e.deps.Svc.Proxy.WithAccountProxy(ctx, proto.PlatformID, acc.ID)
	}
	body, _ := json.Marshal(map[string]string{"credit_id": r.creditID, "redeem_request_id": r.Confirmation})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, resetCreditsURL+"/consume", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if err := e.deps.Svc.Store.PutRawDocument(ctx, creditDocKey(key), "null"); err != nil {
		return nil, err
	}
	pendingEntry := newResetCreditErrorEntry(acc, errResetUnknown, now.Add(resetCreditTTL), now)
	pendingEntry.unknownReset = true
	pendingEntry.prevAvailableCount = r.AvailableCount
	e.entries[key] = pendingEntry
	err = e.postReset(req, acc.ID, ident.AccountID, token, r.creditID)
	doneNow := time.Now()
	if err != nil {
		failedEntry := newResetCreditErrorEntry(acc, err, doneNow.Add(resetCreditTTL), doneNow)
		failedEntry.unknownReset = errors.Is(err, errResetUnknown)
		failedEntry.prevAvailableCount = r.AvailableCount
		e.entries[key] = failedEntry
		return nil, err
	}
	okEntry := newResetCreditErrorEntry(acc, errors.New("已重置，请等待额度同步"), doneNow.Add(resetCreditTTL), doneNow)
	okEntry.consumedPendingSync = true
	e.entries[key] = okEntry
	return map[string]bool{"reset": true}, nil
}

func (e *Engine) postReset(req *http.Request, id, accountID, token, creditID string) error {
	resp, err := e.doCreditRequest(req, accountID, token)
	if err != nil {
		return errResetUnknown
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		wait := hostenv.ParseRetryAfterDuration(resp.Header)
		cooldown := e.deps.Svc.Host.RecordRateLimit(proto.PlatformID, id, wait, "codex_reset_429", true)
		e.backoffUntil = time.Now().Add(max(wait, cooldown, resetCreditTTL))
		return errors.New("Codex 已限流，已暂停重置")
	}
	if resp.StatusCode != http.StatusOK {
		return errResetUnknown
	}
	var receipt struct {
		Code   string `json:"code"`
		Credit struct {
			ID string `json:"id"`
		} `json:"credit"`
		Windows *int `json:"windows_reset"`
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || json.Unmarshal(data, &receipt) != nil {
		return errResetUnknown
	}
	switch receipt.Code {
	case "reset":
		if receipt.Credit.ID != "" && receipt.Credit.ID != creditID || receipt.Windows != nil && *receipt.Windows <= 0 {
			return errResetUnknown
		}
		return nil
	case "nothing_to_reset":
		return errors.New("当前额度无需重置")
	case "no_credit":
		return errors.New("已无可用重置次数，请同步额度")
	case "already_redeemed":
		return errors.New("该次重置已使用，请同步额度")
	}
	return errResetUnknown
}
