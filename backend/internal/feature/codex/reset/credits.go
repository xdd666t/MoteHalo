package reset

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/proto"
)

const resetCreditTTL = 15 * time.Minute

var errResetUnknown = proto.LocalizedErr("codex.resetUnknown")

type Deps struct {
	Svc             spi.RuntimeServices
	AppServer       *appserver.Manager
	OpenCredentials func(acc spi.StoredAccount) proto.Credentials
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
		return i18n.T("codex.durationSec", secs)
	}
	if secs < 3600 {
		mins := secs / 60
		rem := secs % 60
		if rem == 0 {
			return i18n.T("codex.durationMin", mins)
		}
		return i18n.T("codex.durationMinSec", mins, rem)
	}
	hours := secs / 3600
	mins := (secs % 3600) / 60
	if mins == 0 {
		return i18n.T("codex.durationHour", hours)
	}
	return i18n.T("codex.durationHourMin", hours, mins)
}

func (e *Engine) checkRateLimit(host spi.HostServices, id string, now time.Time) error {
	if now.Before(e.backoffUntil) {
		return errors.New(i18n.T("codex.resetRateLimitedWait", formatResetWait(e.backoffUntil.Sub(now))))
	}
	if env, ok := host.(*hostenv.Env); ok && env != nil && env.RiskGuard != nil {
		if rem, _ := env.RiskGuard.AccountBackoffRemaining(proto.PlatformID, id, now); rem > 0 {
			return errors.New(i18n.T("codex.resetAccountRateLimitedWait", formatResetWait(rem)))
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

func (e *Engine) resetIdentity(acc spi.StoredAccount, pl proto.Payload) (proto.Identity, error) {
	creds := e.deps.OpenCredentials(acc)
	if creds.AccessToken == "" || proto.IsJWTExpired(creds.AccessToken) {
		return proto.Identity{}, errors.New(i18n.T("codex.resetCredExpiredSync"))
	}
	ident := proto.ExtractIdentity(creds.IDToken, creds.AccessToken)
	accountID := spi.NonEmptyOr(pl.AccountID, ident.AccountID)
	if accountID == "" || identityMismatch(ident.AccountID, pl.AccountID) || proto.UserIDsConflict(ident.UserID, pl.UserID) || proto.CheckCredentialIdentityMismatch(acc, pl, creds) != "" {
		return proto.Identity{}, errors.New(i18n.T("codex.resetIdentityUnconfirmed"))
	}
	return proto.Identity{AccountID: accountID, UserID: spi.NonEmptyOr(pl.UserID, ident.UserID)}, nil
}

func (r *ResetCreditResult) prepareResetFromRecords(records []appserver.ResetCreditRecord) {
	if len(r.Credits) == 0 || len(r.Credits) != r.AvailableCount {
		return
	}
	first := r.Credits[0]
	if first.ExpiresAt <= r.CheckedAt {
		return
	}
	for _, item := range records {
		if !strings.EqualFold(item.Status, "available") || item.ExpiresAtMs != first.ExpiresAt || item.GrantedAtMs != first.GrantedAt {
			continue
		}
		rt := strings.ToLower(strings.TrimSpace(item.ResetType))
		if item.ID == "" || strings.TrimSpace(item.ID) != item.ID || (rt != "" && rt != "codexratelimits" && rt != "codex_rate_limits") || first.GrantedAt > r.CheckedAt {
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
		return empty, errors.New(i18n.T("codex.resetCannotReadAccount"))
	}
	acc, found, err := e.deps.Svc.Store.GetAccount(ctx, id)
	if err != nil || !found || acc.Platform != proto.PlatformID || acc.ID != id {
		return empty, errors.New(i18n.T("codex.accountNotFound"))
	}
	pl := proto.DecodePayload(acc)
	if !resetAllowed(acc, pl) {
		return empty, errors.New(i18n.T("codex.resetAccountAbnormal"))
	}
	if !e.mu.TryLock() {
		return empty, errors.New(i18n.T("codex.resetQueryInProgress"))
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
		return empty, errors.New(i18n.T("codex.resetTooManyQueries"))
	}
	result, wait, err := e.requestResetCreditTimesViaCLI(ctx, acc, pl)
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

func (e *Engine) requestResetCreditTimesViaCLI(ctx context.Context, acc spi.StoredAccount, pl proto.Payload) (ResetCreditResult, time.Duration, error) {
	var empty ResetCreditResult
	if e.deps.AppServer == nil {
		return empty, 0, errors.New(i18n.T("codex.appServerNotReady"))
	}
	ident, err := e.resetIdentity(acc, pl)
	if err != nil {
		return empty, 0, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	opened, err := e.deps.AppServer.OpenAccountSession(reqCtx, acc, appserver.AccountSessionOptions{})
	if err != nil {
		return empty, 0, err
	}
	defer opened.Close(ctx)

	rl, err := opened.Session.ReadRateLimits(reqCtx)
	if err != nil {
		e.deps.AppServer.MarkIncompatibleIfMethodNotFound(opened.CLI.BinaryPath, err)
		var rpcErr *appserver.RPCError
		if errors.As(err, &rpcErr) && rpcErr.IsRateLimited {
			cooldown := e.deps.Svc.Host.RecordRateLimit(proto.PlatformID, acc.ID, 0, "codex_reset_credits_429", true)
			return empty, max(cooldown, resetCreditTTL), errors.New(i18n.T("codex.resetRateLimitedPaused"))
		}
		return empty, 0, errors.New(i18n.T("codex.resetNoExpiryReturned"))
	}
	if identityMismatch(rl.AccountID, ident.AccountID) {
		return empty, 0, errors.New(i18n.T("codex.resetCannotVerifyDetails"))
	}
	credits := make([]proto.ResetCreditTime, 0, len(rl.ResetCredits))
	for _, c := range rl.ResetCredits {
		credits = append(credits, proto.ResetCreditTime{GrantedAt: c.GrantedAtMs, ExpiresAt: c.ExpiresAtMs})
	}
	if len(credits) > rl.ResetCreditsAvailable {
		credits = []proto.ResetCreditTime{}
	}
	result := ResetCreditResult{AvailableCount: rl.ResetCreditsAvailable, Credits: credits, CheckedAt: time.Now().UnixMilli()}
	result.prepareResetFromRecords(rl.ResetCredits)
	return result, 0, nil
}

func (e *Engine) ConsumeResetCredit(ctx context.Context, raw json.RawMessage) (any, error) {
	in, err := contract.DecodeParams[struct {
		AccountID    string `json:"accountId"`
		Confirmation string `json:"confirmation"`
	}](raw)
	if err != nil || in.AccountID == "" || in.Confirmation == "" {
		return nil, errors.New(i18n.T("codex.resetConfirmFirst"))
	}
	id := in.AccountID
	if !e.mu.TryLock() {
		return nil, errors.New(i18n.T("codex.resetOpInProgress"))
	}
	defer e.mu.Unlock()
	lock := e.deps.Svc.Host.LockForAccount(proto.PlatformID, id)
	if !lock.TryLock() {
		return nil, errors.New(i18n.T("codex.resetAccountSyncing"))
	}
	defer lock.Unlock()
	acc, ok, err := e.deps.Svc.Store.GetAccount(ctx, id)
	pl := proto.DecodePayload(acc)
	if err != nil || !ok || acc.ID != id || acc.Platform != proto.PlatformID || !resetAllowed(acc, pl) {
		return nil, errors.New(i18n.T("codex.resetAccountAbnormalCannot"))
	}
	key := [3]string{id, pl.AccountID, pl.UserID}
	entry := e.entries[key]
	r := entry.result
	now := time.Now()
	if r.Confirmation != in.Confirmation || r.creditID == "" || !now.Before(entry.until) || r.Credits[0].ExpiresAt <= now.UnixMilli() {
		return nil, errors.New(i18n.T("codex.resetDetailsExpired"))
	}
	if !r.matches(acc, now) {
		return nil, errors.New(i18n.T("codex.resetCountChanged"))
	}
	if err := e.checkRateLimit(e.deps.Svc.Host, id, now); err != nil {
		return nil, err
	}
	return e.executeConsumeResetViaCLI(ctx, acc, pl, key, r, now)
}

func (e *Engine) executeConsumeResetViaCLI(
	ctx context.Context,
	acc spi.StoredAccount,
	pl proto.Payload,
	key [3]string,
	r ResetCreditResult,
	now time.Time,
) (any, error) {
	if e.deps.AppServer == nil {
		return nil, errors.New(i18n.T("codex.appServerNotReady"))
	}
	if _, err := e.resetIdentity(acc, pl); err != nil {
		return nil, err
	}
	if err := e.deps.Svc.Store.PutRawDocument(ctx, creditDocKey(key), "null"); err != nil {
		return nil, err
	}
	pendingEntry := newResetCreditErrorEntry(acc, errResetUnknown, now.Add(resetCreditTTL), now)
	pendingEntry.unknownReset = true
	pendingEntry.prevAvailableCount = r.AvailableCount
	e.entries[key] = pendingEntry

	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// 已经持有当前账号的 LockForAccount，跳过重复加锁避免死锁。
	opened, openErr := e.deps.AppServer.OpenAccountSession(reqCtx, acc, appserver.AccountSessionOptions{SkipAccountLock: true})
	var callErr error
	if openErr != nil {
		callErr = errResetUnknown
	} else {
		res, err := opened.Session.ConsumeResetCredit(reqCtx, r.creditID, r.Confirmation)
		opened.Close(ctx)
		callErr = e.interpretConsumeOutcome(acc.ID, opened.CLI.BinaryPath, res, err)
	}
	doneNow := time.Now()
	if callErr != nil {
		failedEntry := newResetCreditErrorEntry(acc, callErr, doneNow.Add(resetCreditTTL), doneNow)
		failedEntry.unknownReset = errors.Is(callErr, errResetUnknown)
		failedEntry.prevAvailableCount = r.AvailableCount
		e.entries[key] = failedEntry
		return nil, callErr
	}
	okEntry := newResetCreditErrorEntry(acc, errors.New(i18n.T("codex.resetDoneWaitSync")), doneNow.Add(resetCreditTTL), doneNow)
	okEntry.consumedPendingSync = true
	e.entries[key] = okEntry
	return map[string]bool{"reset": true}, nil
}

func (e *Engine) interpretConsumeOutcome(accID, binaryPath string, res appserver.ConsumeResetResult, err error) error {
	if err != nil {
		e.deps.AppServer.MarkIncompatibleIfMethodNotFound(binaryPath, err)
		var rpcErr *appserver.RPCError
		if errors.As(err, &rpcErr) && rpcErr.IsRateLimited {
			cooldown := e.deps.Svc.Host.RecordRateLimit(proto.PlatformID, accID, 0, "codex_reset_429", true)
			e.backoffUntil = time.Now().Add(max(cooldown, resetCreditTTL))
			return errors.New(i18n.T("codex.resetRateLimitedStop"))
		}
		return errResetUnknown
	}
	switch res.Outcome {
	case "reset":
		return nil
	case "nothingToReset":
		return errors.New(i18n.T("codex.resetNothingToReset"))
	case "noCredit":
		return errors.New(i18n.T("codex.resetNoCredit"))
	case "alreadyRedeemed":
		return errors.New(i18n.T("codex.resetAlreadyRedeemed"))
	default:
		return errResetUnknown
	}
}
