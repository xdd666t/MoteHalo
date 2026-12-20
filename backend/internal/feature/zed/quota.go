package zed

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

func (p *Plugin) httpClient() *http.Client {
	if p.svc.Host != nil && p.svc.Host.HTTPClient() != nil {
		return p.svc.Host.HTTPClient()
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func zedSanitizedBodyPreview(body []byte) string {
	s := strings.Join(strings.Fields(strings.TrimSpace(string(body))), " ")
	if s == "" {
		return ""
	}
	if len(s) > 240 {
		s = s[:240] + "..."
	}
	return ": " + s
}

func (p *Plugin) fetchUserMe(ctx context.Context, userID, accessToken string) (map[string]any, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cloudBase()+"/client/users/me", nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", strings.TrimSpace(userID)+" "+strings.TrimSpace(accessToken))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", i18n.T("zed.reqMeFailed"), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, resp.StatusCode, fmt.Errorf("%s", i18n.T("zed.authExpired401", zedSanitizedBodyPreview(body)))
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, resp.StatusCode, fmt.Errorf("%s", i18n.T("zed.forbidden403", zedSanitizedBodyPreview(body)))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("%s", i18n.T("zed.meHTTP", resp.StatusCode, zedSanitizedBodyPreview(body)))
	}
	var obj map[string]any
	if err = json.Unmarshal(body, &obj); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("%s: %w", i18n.T("zed.parseUserFailed"), err)
	}
	return obj, resp.StatusCode, nil
}

func nestedValue(root map[string]any, path ...string) any {
	var cur any = root
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = m[k]
		if !ok {
			return nil
		}
	}
	return cur
}

func anyToString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		if math.Trunc(x) == x {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return strings.TrimSpace(x.String())
	case map[string]any:
		if lim, ok := x["limited"]; ok {
			return anyToString(lim)
		}
	}
	return ""
}

func anyToInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return int64(math.Round(x)), true
	case int64:
		return x, true
	case int:
		return int64(x), true
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return n, true
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return int64(math.Round(f)), true
		}
	case map[string]any:
		if lim, ok := x["limited"]; ok {
			return anyToInt64(lim)
		}
	}
	return 0, false
}

func anyToTimestampMs(v any) int64 {
	if n, ok := anyToInt64(v); ok && n > 0 {
		if n < 10_000_000_000 {
			return n * 1000
		}
		return n
	}
	s := anyToString(v)
	if s == "" {
		return 0
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UnixMilli()
	}
	return 0
}

func firstNestedStr(root map[string]any, paths ...[]string) string {
	for _, path := range paths {
		if s := anyToString(nestedValue(root, path...)); s != "" {
			return s
		}
	}
	return ""
}

func firstNestedInt64(root map[string]any, paths ...[]string) (int64, bool) {
	for _, path := range paths {
		if v, ok := anyToInt64(nestedValue(root, path...)); ok {
			return v, true
		}
	}
	return 0, false
}

func parseUserMePayloadAndQuota(requestedUserID string, raw map[string]any) (Payload, Quota) {
	planRaw := firstNestedStr(raw,
		[]string{"plan", "plan_v3"},
		[]string{"plan", "plan"},
		[]string{"plan", "name"},
		[]string{"plan"},
	)
	overdue, _ := nestedValue(raw, "plan", "has_overdue_invoices").(bool)
	pl := Payload{
		UserID: spi.NonEmptyOr(
			firstNestedStr(raw, []string{"user", "id"}, []string{"id"}),
			strings.TrimSpace(requestedUserID),
		),
		GitHubLogin: firstNestedStr(raw,
			[]string{"user", "github_login"},
			[]string{"user", "githubLogin"},
			[]string{"github_login"},
			[]string{"githubLogin"},
		),
		DisplayName:        firstNestedStr(raw, []string{"user", "name"}, []string{"name"}),
		AvatarURL:          firstNestedStr(raw, []string{"user", "avatar_url"}, []string{"user", "avatarUrl"}, []string{"avatar_url"}),
		PlanRaw:            planRaw,
		HasOverdueInvoices: overdue,
	}

	q := Quota{
		Plan:                 normalizePlanLabel(planRaw),
		UpdatedAt:            time.Now().UnixMilli(),
		BillingPeriodStartMs: anyToTimestampMs(nestedValue(raw, "plan", "subscription_period", "started_at")),
		BillingPeriodEndMs:   anyToTimestampMs(nestedValue(raw, "plan", "subscription_period", "ended_at")),
	}
	applyZedTokenSpendQuota(raw, &q)
	applyZedEditPredictionsQuota(raw, &q)
	finalizeZedRemainingQuota(&q)
	return pl, q
}

func applyZedTokenSpendQuota(raw map[string]any, q *Quota) {
	spendUsed, hasSpendUsed := firstNestedInt64(raw,
		[]string{"current_usage", "token_spend", "used"},
		[]string{"token_spend", "used"},
		[]string{"plan", "usage", "token_spend", "used"},
	)
	spendLimit, hasSpendLimit := firstNestedInt64(raw,
		[]string{"current_usage", "token_spend", "limit"},
		[]string{"token_spend", "limit"},
		[]string{"plan", "usage", "token_spend", "limit"},
	)
	spendRem, hasSpendRem := firstNestedInt64(raw,
		[]string{"current_usage", "token_spend", "remaining"},
		[]string{"token_spend", "remaining"},
	)
	if !hasSpendLimit || spendLimit <= 0 {
		return
	}
	q.HasTokenSpend = true
	q.TokenSpendUsedCents = spendUsed
	q.TokenSpendLimitCents = spendLimit
	if hasSpendRem {
		q.TokenSpendRemainingCents = spendRem
	} else if hasSpendUsed {
		q.TokenSpendRemainingCents = max(0, spendLimit-spendUsed)
	} else {
		q.TokenSpendRemainingCents = spendLimit
	}
	q.TokenSpendPercent = hostenv.ClampQuotaInt(int(math.Round(float64(q.TokenSpendRemainingCents) / float64(spendLimit) * 100.0)))
}

func applyZedEditPredictionsQuota(raw map[string]any, q *Quota) {
	editUsed, hasEditUsed := firstNestedInt64(raw,
		[]string{"plan", "usage", "edit_predictions", "used"},
		[]string{"current_usage", "edit_predictions", "used"},
		[]string{"edit_predictions", "used"},
	)
	editLimitRaw := firstNestedStr(raw,
		[]string{"plan", "usage", "edit_predictions", "limit"},
		[]string{"current_usage", "edit_predictions", "limit"},
		[]string{"edit_predictions", "limit"},
	)
	editRemRaw := firstNestedStr(raw,
		[]string{"current_usage", "edit_predictions", "remaining"},
		[]string{"edit_predictions", "remaining"},
	)
	if !hasEditUsed && editLimitRaw == "" {
		return
	}
	q.HasEditPredictions = true
	q.EditPredictionsUsed = editUsed
	q.EditPredictionsLimitRaw = editLimitRaw
	q.EditPredictionsRemainingRaw = editRemRaw
	if strings.EqualFold(editLimitRaw, "unlimited") {
		q.EditPredictionsUnlimited = true
		q.EditPredictionsPercent = 100
		return
	}
	limF, err := strconv.ParseFloat(editLimitRaw, 64)
	if err != nil || limF <= 0 {
		return
	}
	rem := limF - float64(editUsed)
	if editRemRaw != "" {
		if r, rErr := strconv.ParseFloat(editRemRaw, 64); rErr == nil {
			rem = r
		}
	}
	if rem < 0 {
		rem = 0
	}
	q.EditPredictionsPercent = hostenv.ClampQuotaInt(int(math.Round(rem / limF * 100.0)))
}

func finalizeZedRemainingQuota(q *Quota) {
	var pcts []int
	if q.HasTokenSpend {
		pcts = append(pcts, q.TokenSpendPercent)
	}
	if q.HasEditPredictions && !q.EditPredictionsUnlimited && q.EditPredictionsLimitRaw != "" {
		pcts = append(pcts, q.EditPredictionsPercent)
	}
	if len(pcts) > 0 {
		minPct := pcts[0]
		for _, v := range pcts[1:] {
			if v < minPct {
				minPct = v
			}
		}
		q.RemainingPercent = minPct
		q.HasUsage = true
		return
	}
	if q.EditPredictionsUnlimited {
		q.IsUnlimited = true
		q.RemainingPercent = 100
		q.HasUsage = true
	}
}

func (p *Plugin) buildUpsertFromCredentials(ctx context.Context, userID, accessToken, existingID string) (spi.UpsertAccountCmd, error) {
	userID = strings.TrimSpace(userID)
	accessToken = strings.TrimSpace(accessToken)
	if userID == "" || accessToken == "" {
		return spi.UpsertAccountCmd{}, errors.New(i18n.T("zed.emptyUserOrToken"))
	}
	raw, _, err := p.fetchUserMe(ctx, userID, accessToken)
	if err != nil {
		return spi.UpsertAccountCmd{}, err
	}
	pl, q := parseUserMePayloadAndQuota(userID, raw)
	identity := spi.NonEmptyOr(pl.GitHubLogin, pl.UserID)
	display := spi.NonEmptyOr(pl.DisplayName, identity)
	return spi.UpsertAccountCmd{
		ID:          existingID,
		Platform:    PlatformID,
		Identity:    identity,
		DisplayName: display,
		CredentialsSealed: p.sealCredentials(Credentials{
			UserID:      pl.UserID,
			AccessToken: accessToken,
		}),
		Payload:         hostenv.MustMarshalJSON(pl),
		Quota:           hostenv.MustMarshalJSON(q),
		LastRefreshedAt: q.UpdatedAt,
	}, nil
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	creds := p.openCredentials(acc)
	pl := decodePayload(acc)
	userID := spi.NonEmptyOr(creds.UserID, pl.UserID)
	if userID == "" || creds.AccessToken == "" {
		reauth := true
		reason := i18n.T("zed.missingUserOrTokenRelogin")
		return spi.AccountMutation{
			RequiresReauth:   &reauth,
			ReauthReason:     &reason,
			QuotaError:       &reason,
			TouchedRefreshed: true,
		}, nil
	}
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	raw, status, err := p.fetchUserMe(ctx, userID, creds.AccessToken)
	if err != nil {
		if status == http.StatusTooManyRequests && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "zed_429", false)
		}
		if status == http.StatusUnauthorized {
			reauth := true
			reason := i18n.T("zed.sessionExpiredReauth")
			return spi.AccountMutation{
				RequiresReauth:   &reauth,
				ReauthReason:     &reason,
				QuotaError:       &reason,
				TouchedRefreshed: true,
			}, nil
		}
		errMsg := err.Error()
		return spi.AccountMutation{QuotaError: &errMsg, TouchedRefreshed: true}, err
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}
	nextPl, q := parseUserMePayloadAndQuota(userID, raw)
	if nextPl.DisplayName == "" {
		nextPl.DisplayName = pl.DisplayName
	}
	identity := spi.NonEmptyOr(nextPl.GitHubLogin, nextPl.UserID)
	display := spi.NonEmptyOr(nextPl.DisplayName, identity)
	reauthFalse := false
	empty := ""
	return spi.AccountMutation{
		Identity:         &identity,
		DisplayName:      &display,
		Payload:          hostenv.MustMarshalJSON(nextPl),
		Quota:            hostenv.MustMarshalJSON(q),
		QuotaError:       &empty,
		RequiresReauth:   &reauthFalse,
		ReauthReason:     &empty,
		TouchedRefreshed: true,
	}, nil
}
