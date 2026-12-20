package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type ghUserResp struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type ghEmailItem struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

type copilotTokenResp struct {
	Token                string         `json:"token"`
	ExpiresAt            int64          `json:"expires_at"`
	RefreshIn            int64          `json:"refresh_in"`
	SKU                  string         `json:"sku"`
	ChatEnabled          *bool          `json:"chat_enabled"`
	LimitedUserQuotas    map[string]any `json:"limited_user_quotas"`
	LimitedUserResetDate int64          `json:"limited_user_reset_date"`
	Message              string         `json:"message"`
}

type copilotUserInfoResp struct {
	CopilotPlan       string         `json:"copilot_plan"`
	TokenBasedBilling *bool          `json:"token_based_billing"`
	QuotaSnapshots    map[string]any `json:"quota_snapshots"`
	QuotaResetDate    string         `json:"quota_reset_date"`
}

func (p *Plugin) httpClient(ctx context.Context) *http.Client {
	if p.svc.Host != nil && p.svc.Host.HTTPClient() != nil {
		return p.svc.Host.HTTPClient()
	}
	return &http.Client{Timeout: 25 * time.Second}
}

type copilotHTTPErr struct {
	status int
	msg    string
}

func (e *copilotHTTPErr) Error() string { return e.msg }

func (p *Plugin) doJSONGet(ctx context.Context, endpoint, authHeader, accept string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", copilotUserAgent)
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	req.Header.Set("Authorization", authHeader)
	if strings.Contains(endpoint, "/copilot_internal/") {
		req.Header.Set("Editor-Version", "vscode/1.99.0")
		req.Header.Set("Editor-Plugin-Version", "copilot-chat/0.26.0")
	}
	resp, err := p.httpClient(ctx).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

func (p *Plugin) fetchGitHubProfile(ctx context.Context, ghToken string) (ghUserResp, string, error) {
	status, body, err := p.doJSONGet(ctx, p.apiBase()+"/user", "Bearer "+ghToken, "application/vnd.github+json")
	if err != nil {
		return ghUserResp{}, "", fmt.Errorf("%s: %w", i18n.T("copilot.reqProfileFailed"), err)
	}
	if status == http.StatusUnauthorized {
		return ghUserResp{}, "", &copilotHTTPErr{status: status, msg: i18n.T("copilot.reauthTokenExpired401")}
	}
	if status < 200 || status >= 300 {
		return ghUserResp{}, "", &copilotHTTPErr{status: status, msg: i18n.T("copilot.reqProfileHTTP", status)}
	}
	var user ghUserResp
	if err = json.Unmarshal(body, &user); err != nil || strings.TrimSpace(user.Login) == "" {
		return ghUserResp{}, "", errors.New(i18n.T("copilot.parseProfileFailed"))
	}
	email := strings.TrimSpace(user.Email)
	if email == "" {
		email = p.fetchPrimaryGitHubEmail(ctx, ghToken)
	}
	return user, email, nil
}

func (p *Plugin) fetchPrimaryGitHubEmail(ctx context.Context, ghToken string) string {
	eStatus, eBody, eErr := p.doJSONGet(ctx, p.apiBase()+"/user/emails", "Bearer "+ghToken, "application/vnd.github+json")
	if eErr != nil || eStatus < 200 || eStatus >= 300 {
		return ""
	}
	var list []ghEmailItem
	if json.Unmarshal(eBody, &list) != nil {
		return ""
	}
	var fallback string
	for _, item := range list {
		em := strings.TrimSpace(item.Email)
		if em == "" || !item.Verified {
			continue
		}
		if item.Primary {
			return em
		}
		if fallback == "" {
			fallback = em
		}
	}
	return fallback
}

func (p *Plugin) fetchCopilotData(ctx context.Context, ghToken string) (copilotTokenResp, copilotUserInfoResp, error) {
	status, body, err := p.doJSONGet(ctx, p.apiBase()+"/copilot_internal/v2/token", "token "+ghToken, "application/json")
	if err != nil {
		return copilotTokenResp{}, copilotUserInfoResp{}, fmt.Errorf("%s: %w", i18n.T("copilot.reqCopilotTokenFailed"), err)
	}
	if status == http.StatusUnauthorized {
		return copilotTokenResp{}, copilotUserInfoResp{}, &copilotHTTPErr{status: status, msg: i18n.T("copilot.reauthAuthExpired")}
	}
	if status == http.StatusForbidden {
		return copilotTokenResp{}, copilotUserInfoResp{}, &copilotHTTPErr{status: status, msg: i18n.T("copilot.copilotUnavailable403")}
	}
	if status < 200 || status >= 300 {
		return copilotTokenResp{}, copilotUserInfoResp{}, &copilotHTTPErr{status: status, msg: i18n.T("copilot.reqCopilotTokenHTTP", status)}
	}
	var tok copilotTokenResp
	if err = json.Unmarshal(body, &tok); err != nil {
		return copilotTokenResp{}, copilotUserInfoResp{}, fmt.Errorf("%s: %w", i18n.T("copilot.parseCopilotTokenFailed"), err)
	}

	var uInfo copilotUserInfoResp
	uStatus, uBody, uErr := p.doJSONGet(ctx, p.apiBase()+"/copilot_internal/user", "token "+ghToken, "application/json")
	if uErr == nil && uStatus >= 200 && uStatus < 300 {
		_ = json.Unmarshal(uBody, &uInfo)
	}
	return tok, uInfo, nil
}

func parseTokenKVMap(tok string) map[string]string {
	out := map[string]string{}
	prefix := strings.SplitN(tok, ":", 2)[0]
	for _, seg := range strings.Split(prefix, ";") {
		k, v, ok := strings.Cut(seg, "=")
		if ok && strings.TrimSpace(k) != "" {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

func parseSnapshotMetric(raw map[string]any, key, label string) QuotaMetric {
	m := QuotaMetric{Key: key, Label: label}
	if raw == nil {
		return m
	}
	if unl, ok := hostenv.ParseJSONBool(raw, "unlimited"); ok && unl {
		m.Unlimited = true
		m.Percentage = 100
		m.HasData = true
		return m
	}
	ent, hasEnt := hostenv.AnyFloat(raw["entitlement"])
	rem, hasRem := hostenv.AnyFloat(raw["remaining"])
	pct, hasPct := hostenv.AnyFloat(raw["percent_remaining"])
	if !hasPct && hasEnt && ent > 0 && hasRem {
		pct = (math.Max(0, rem) / ent) * 100
		hasPct = true
	}
	if hasPct {
		m.Total = ent
		m.Remaining = math.Max(0, rem)
		m.Percentage = hostenv.ClampQuotaInt(int(math.Round(pct)))
		m.HasData = true
	}
	return m
}

func buildCopilotQuota(tok copilotTokenResp, uInfo copilotUserInfoResp, nowMs int64) Quota {
	q := Quota{
		Plan:         spi.NonEmptyOr(strings.TrimSpace(uInfo.CopilotPlan), strings.TrimSpace(tok.SKU)),
		ChatEnabled:  tok.ChatEnabled == nil || *tok.ChatEnabled,
		ResetDateRaw: strings.TrimSpace(uInfo.QuotaResetDate),
		UpdatedAt:    nowMs,
	}
	if uInfo.TokenBasedBilling != nil {
		q.TokenBasedBilling = *uInfo.TokenBasedBilling
	}
	if q.ResetDateRaw != "" {
		q.ResetAtMs = hostenv.ParseTimestampMs(q.ResetDateRaw)
	}
	if q.ResetAtMs <= 0 && tok.LimitedUserResetDate > 0 {
		q.ResetAtMs = hostenv.ParseTimestampMs(tok.LimitedUserResetDate)
	}

	if len(uInfo.QuotaSnapshots) > 0 {
		if pm, ok := uInfo.QuotaSnapshots["premium_interactions"].(map[string]any); ok {
			q.Premium = parseSnapshotMetric(pm, "premium", i18n.T("copilot.labelPremiumModels"))
		} else if pm, ok := uInfo.QuotaSnapshots["premium_models"].(map[string]any); ok {
			q.Premium = parseSnapshotMetric(pm, "premium", i18n.T("copilot.labelPremiumModels"))
		}
		if cm, ok := uInfo.QuotaSnapshots["chat"].(map[string]any); ok {
			q.Chat = parseSnapshotMetric(cm, "chat", "Chat")
		}
		if im, ok := uInfo.QuotaSnapshots["completions"].(map[string]any); ok {
			q.Inline = parseSnapshotMetric(im, "inline", i18n.T("copilot.labelCompletions"))
		}
	}

	if len(tok.LimitedUserQuotas) > 0 {
		kv := parseTokenKVMap(tok.Token)
		if !q.Inline.HasData {
			q.Inline = parseLimitedQuotaMetric(tok.LimitedUserQuotas["completions"], kv["cq"], "inline", i18n.T("copilot.labelCompletions"))
		}
		if !q.Chat.HasData {
			q.Chat = parseLimitedQuotaMetric(tok.LimitedUserQuotas["chat"], kv["tq"], "chat", "Chat")
		}
	}

	summarizeCopilotQuota(&q)
	return q
}

func parseLimitedQuotaMetric(rawRem any, totalStr, key, label string) QuotaMetric {
	rem, ok := hostenv.AnyFloat(rawRem)
	if !ok {
		return QuotaMetric{}
	}
	tot := rem
	if parsed, err := strconv.ParseFloat(totalStr, 64); err == nil && parsed > 0 {
		tot = parsed
	}
	if tot <= 0 {
		return QuotaMetric{}
	}
	return QuotaMetric{
		Key: key, Label: label, Remaining: math.Max(0, rem), Total: tot,
		Percentage: hostenv.ClampQuotaInt(int(math.Round(math.Max(0, rem) / tot * 100))), HasData: true,
	}
}

func summarizeCopilotQuota(q *Quota) {
	hasAny, allUnlimited, minPct := false, true, 100
	for _, m := range []QuotaMetric{q.Premium, q.Chat, q.Inline} {
		if !m.HasData {
			continue
		}
		hasAny = true
		if !m.Unlimited {
			allUnlimited = false
			minPct = min(minPct, m.Percentage)
		}
	}
	if !hasAny {
		return
	}
	q.HasUsage = true
	if allUnlimited {
		q.IsUnlimited, q.RemainingPercent = true, 100
		return
	}
	q.RemainingPercent = minPct
}

func (p *Plugin) resolveStableAccountID(ctx context.Context, githubID int64, login string) string {
	legacyID := "ghcp_" + strings.ToLower(strings.TrimSpace(login))
	if existingID := p.findExistingCopilotAccountID(ctx, githubID, legacyID); existingID != "" {
		return existingID
	}
	if githubID > 0 {
		return "ghcp_id_" + strconv.FormatInt(githubID, 10)
	}
	return legacyID
}

func (p *Plugin) findExistingCopilotAccountID(ctx context.Context, githubID int64, legacyID string) string {
	if p.svc.Store == nil {
		return ""
	}
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return ""
	}
	for _, a := range accs {
		if githubID > 0 && decodePayload(a).GitHubID == githubID {
			return a.ID
		}
		if strings.EqualFold(a.ID, legacyID) {
			return a.ID
		}
	}
	return ""
}

func (p *Plugin) buildUpsertFromGitHubToken(ctx context.Context, ghToken, tokenType, scope string) (spi.UpsertAccountCmd, error) {
	ghToken = strings.TrimSpace(ghToken)
	if ghToken == "" {
		return spi.UpsertAccountCmd{}, errors.New(i18n.T("copilot.emptyToken"))
	}
	user, email, err := p.fetchGitHubProfile(ctx, ghToken)
	if err != nil {
		return spi.UpsertAccountCmd{}, err
	}
	tokResp, uInfo, copErr := p.fetchCopilotData(ctx, ghToken)
	nowMs := time.Now().UnixMilli()

	pl := Payload{
		GitHubLogin:       user.Login,
		GitHubID:          user.ID,
		GitHubName:        strings.TrimSpace(user.Name),
		GitHubEmail:       email,
		TokenType:         spi.NonEmptyOr(strings.TrimSpace(tokenType), "bearer"),
		Scope:             strings.TrimSpace(scope),
		CopilotPlan:       spi.NonEmptyOr(strings.TrimSpace(uInfo.CopilotPlan), strings.TrimSpace(tokResp.SKU)),
		ChatEnabled:       tokResp.ChatEnabled,
		TokenBasedBilling: uInfo.TokenBasedBilling,
	}
	creds := Credentials{
		GitHubAccessToken: ghToken,
		CopilotToken:      tokResp.Token,
		CopilotExpiresAt:  tokResp.ExpiresAt,
		CopilotRefreshIn:  tokResp.RefreshIn,
		QuotaSnapshotsRaw: uInfo.QuotaSnapshots,
		LimitedQuotasRaw:  tokResp.LimitedUserQuotas,
		QuotaResetDateRaw: uInfo.QuotaResetDate,
		LimitedResetDate:  tokResp.LimitedUserResetDate,
	}
	refKeys := []string{user.Login, email}
	if user.ID > 0 {
		refKeys = append(refKeys, strconv.FormatInt(user.ID, 10))
	}
	cmd := spi.UpsertAccountCmd{
		ID:                p.resolveStableAccountID(ctx, user.ID, user.Login),
		Platform:          PlatformID,
		Identity:          spi.NonEmptyOr(email, user.Login),
		DisplayName:       user.Login,
		CredentialsSealed: p.sealCredentials(creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		ImportRefKeys:     refKeys,
		MarkRefreshed:     true,
		LastRefreshedAt:   nowMs,
	}
	if copErr != nil {
		cmd.QuotaError = copErr.Error()
	} else {
		q := buildCopilotQuota(tokResp, uInfo, nowMs)
		cmd.Quota = hostenv.MustMarshalJSON(q)
	}
	return cmd, nil
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.GitHubAccessToken) == "" {
		reauth := true
		reason := i18n.T("copilot.missingTokenReauth")
		return spi.AccountMutation{RequiresReauth: &reauth, ReauthReason: &reason}, errors.New(reason)
	}
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	handleRefreshErr := func(callErr error) (spi.AccountMutation, error) {
		var httpErr *copilotHTTPErr
		if errors.As(callErr, &httpErr) && httpErr.status == http.StatusTooManyRequests && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "copilot_429", false)
		}
		if strings.HasPrefix(callErr.Error(), "REAUTH:") || (httpErr != nil && httpErr.status == http.StatusUnauthorized) {
			reauth := true
			reason := strings.TrimSpace(strings.TrimPrefix(callErr.Error(), "REAUTH:"))
			return spi.AccountMutation{
				RequiresReauth:   &reauth,
				ReauthReason:     &reason,
				QuotaError:       &reason,
				TouchedRefreshed: true,
			}, errors.New(reason)
		}
		errMsg := callErr.Error()
		return spi.AccountMutation{
			QuotaError:       &errMsg,
			TouchedRefreshed: true,
		}, callErr
	}
	user, email, profErr := p.fetchGitHubProfile(ctx, creds.GitHubAccessToken)
	if profErr != nil {
		return handleRefreshErr(profErr)
	}
	tokResp, uInfo, err := p.fetchCopilotData(ctx, creds.GitHubAccessToken)
	if err != nil {
		return handleRefreshErr(err)
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}

	nowMs := time.Now().UnixMilli()
	pl := decodePayload(acc)
	pl.GitHubLogin = spi.NonEmptyOr(user.Login, pl.GitHubLogin)
	if user.ID > 0 {
		pl.GitHubID = user.ID
	}
	pl.GitHubName = spi.NonEmptyOr(strings.TrimSpace(user.Name), pl.GitHubName)
	pl.GitHubEmail = spi.NonEmptyOr(email, pl.GitHubEmail)
	pl.CopilotPlan = spi.NonEmptyOr(strings.TrimSpace(uInfo.CopilotPlan), spi.NonEmptyOr(strings.TrimSpace(tokResp.SKU), pl.CopilotPlan))
	pl.ChatEnabled = tokResp.ChatEnabled
	pl.TokenBasedBilling = uInfo.TokenBasedBilling

	creds.CopilotToken = tokResp.Token
	creds.CopilotExpiresAt = tokResp.ExpiresAt
	creds.CopilotRefreshIn = tokResp.RefreshIn
	creds.QuotaSnapshotsRaw = uInfo.QuotaSnapshots
	creds.LimitedQuotasRaw = tokResp.LimitedUserQuotas
	creds.QuotaResetDateRaw = uInfo.QuotaResetDate
	creds.LimitedResetDate = tokResp.LimitedUserResetDate

	q := buildCopilotQuota(tokResp, uInfo, nowMs)
	sealed := p.sealCredentials(creds)
	reauthFalse := false
	empty := ""
	ident := spi.NonEmptyOr(pl.GitHubEmail, pl.GitHubLogin)
	disp := pl.GitHubLogin
	return spi.AccountMutation{
		Identity:          &ident,
		DisplayName:       &disp,
		RequiresReauth:    &reauthFalse,
		ReauthReason:      &empty,
		QuotaError:        &empty,
		CredentialsSealed: &sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
		Quota:             hostenv.MustMarshalJSON(q),
		TouchedRefreshed:  true,
	}, nil
}

func (p *Plugin) ImportTokens(ctx context.Context, text string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New(i18n.T("copilot.pastePrompt"))
	}
	var cmds []spi.UpsertAccountCmd
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var arr []map[string]any
		if strings.HasPrefix(trimmed, "[") {
			if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
				return 0, 0, fmt.Errorf("%s: %w", i18n.T("copilot.parseJSONArrayFailed"), err)
			}
		} else {
			var obj map[string]any
			if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
				return 0, 0, fmt.Errorf("%s: %w", i18n.T("copilot.parseJSONObjectFailed"), err)
			}
			arr = []map[string]any{obj}
		}
		for _, item := range arr {
			cmd, claimed, err := p.ClaimImportItem(item, PlatformID)
			if err == nil && claimed {
				cmds = append(cmds, cmd)
			}
		}
	} else {
		for _, line := range strings.Split(trimmed, "\n") {
			tok := strings.TrimSpace(line)
			if tok == "" {
				continue
			}
			cmd, err := p.buildUpsertFromGitHubToken(ctx, tok, "bearer", "")
			if err != nil {
				return 0, 0, err
			}
			cmds = append(cmds, cmd)
		}
	}
	if len(cmds) == 0 {
		return 0, 0, errors.New(i18n.T("copilot.unrecognizedCred"))
	}
	added, updated := 0, 0
	for _, cmd := range cmds {
		_, isNew, err := p.svc.Store.UpsertAccount(ctx, cmd)
		if err != nil {
			return added, updated, err
		}
		if isNew {
			added++
		} else {
			updated++
		}
	}
	return added, updated, nil
}
