package zcode

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

func zcodeAccountID(provider, userID, email string) string {
	provider = NormalizeProvider(provider)
	seed := spi.NonEmptyOr(strings.TrimSpace(userID), strings.TrimSpace(email))
	if seed == "" {
		seed = spi.RandomHex(8)
	}
	sum := md5.Sum([]byte(provider + ":" + seed))
	return "zcode_" + hex.EncodeToString(sum[:])
}

func zcodeAPIKeyAccountID(provider, apiKey string) string {
	provider = NormalizeProvider(provider)
	sum := md5.Sum([]byte(provider + ":" + strings.TrimSpace(apiKey)))
	return "zcode_apikey_" + hex.EncodeToString(sum[:])
}

func extractJWTSubject(jwt string) string {
	parts := strings.Split(strings.TrimSpace(jwt), ".")
	if len(parts) < 2 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return ""
	}
	return hostenv.FirstString(claims, "sub", "user_id", "userId")
}

func jsonFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		return 0, false
	}
}

func jsonUnixSec(v any) int64 {
	f, ok := jsonFloat(v)
	if !ok || f <= 0 {
		return 0
	}
	sec := int64(f)
	if sec > 100_000_000_000 {
		return sec / 1000
	}
	return sec
}

func zcodeArchName() string {
	switch runtime.GOARCH {
	case "arm64":
		return "arm64"
	case "amd64":
		return "x64"
	case "386":
		return "ia32"
	default:
		return runtime.GOARCH
	}
}

func zcodeOSCategory() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	default:
		return "linux"
	}
}

type zcodeHTTPErr struct {
	status int
	msg    string
}

func (e *zcodeHTTPErr) Error() string { return e.msg }

func zcodeLocalTimezone() string {
	if tz := strings.TrimSpace(os.Getenv("TZ")); tz != "" {
		return tz
	}
	if loc := time.Local.String(); strings.Contains(loc, "/") {
		return loc
	}
	_, offset := time.Now().Zone()
	switch offset {
	case 8 * 3600:
		return "Asia/Shanghai"
	case 9 * 3600:
		return "Asia/Tokyo"
	case 0:
		return "UTC"
	case -5 * 3600:
		return "America/New_York"
	case -8 * 3600:
		return "America/Los_Angeles"
	default:
		return "UTC"
	}
}

func (p *Plugin) resolveDeviceMid() string {
	if p.svc.Host != nil {
		telemetryPath := filepath.Join(p.defaultV2Dir(), "telemetry-state.json")
		if raw, err := readJSONMapFile(telemetryPath); err == nil {
			if mid := strings.TrimSpace(hostenv.FirstString(raw, "deviceMid", "device_mid")); mid != "" {
				return mid
			}
		}
		if dataDir := strings.TrimSpace(p.svc.Host.Paths().DataDir); dataDir != "" {
			fallbackPath := filepath.Join(dataDir, "zcode_device_mid")
			if b, err := os.ReadFile(fallbackPath); err == nil {
				if mid := strings.TrimSpace(string(b)); mid != "" {
					return mid
				}
			}
			h := spi.RandomHex(16)
			if len(h) == 32 {
				uuid := fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
				_ = persistence.AtomicWriteFile(fallbackPath, []byte(uuid), 0o600)
				return uuid
			}
		}
	}
	return ""
}

func (p *Plugin) detectAppVersion() string {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(context.Background()).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	if exe.ExePath != "" {
		pkgPath := filepath.Join(filepath.Dir(exe.ExePath), "resources", "app", "package.json")
		if raw, err := readJSONMapFile(pkgPath); err == nil {
			if v := strings.TrimSpace(hostenv.FirstString(raw, "version")); v != "" {
				return v
			}
		}
	}
	return defaultAppVersion
}

func applyZCodeSourceHeaders(req *http.Request, appVer, deviceMid string) {
	if strings.TrimSpace(appVer) == "" {
		appVer = defaultAppVersion
	}
	req.Header.Set("User-Agent", "ZCode/"+appVer)
	req.Header.Set("HTTP-Referer", "https://zcode.z.ai")
	req.Header.Set("X-Zcode-App-Version", appVer)
	req.Header.Set("X-Title", "Z Code@electron")
	req.Header.Set("X-Platform", zcodePlatformName()+"-"+zcodeArchName())
	req.Header.Set("X-Release-Channel", "production")
	req.Header.Set("X-Client-Language", "zh-CN")
	req.Header.Set("X-Client-Timezone", zcodeLocalTimezone())
	req.Header.Set("X-OS-Category", zcodeOSCategory())
	if strings.TrimSpace(deviceMid) != "" {
		req.Header.Set("X-Device-Mid", strings.TrimSpace(deviceMid))
	}
	req.Header.Set("X-Request-Id", spi.RandomHex(16))
}

func (p *Plugin) fetchQuota(ctx context.Context, pl Payload, creds Credentials) (*Quota, error) {
	if pl.AuthMode == AuthModeAPIKey {
		return &Quota{
			Plan:      "API Key",
			HasUsage:  false,
			UpdatedAt: time.Now().UnixMilli(),
		}, nil
	}
	if strings.TrimSpace(creds.ZCodeJWTToken) == "" {
		return nil, errors.New(i18n.T("zcode.missingJWTReauth"))
	}
	var req *http.Request
	var err error
	if pl.TeamPlan != nil && pl.TeamPlan.OrganizationID != "" && pl.TeamPlan.ProjectID != "" {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, p.zcodeBase()+"/api/v1/mcp/usage", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Bigmodel-Organization", pl.TeamPlan.OrganizationID)
		req.Header.Set("Bigmodel-Project", pl.TeamPlan.ProjectID)
		req.Header.Set("Bigmodel-Target-Type", "TEAM")
		if creds.AccessToken != "" {
			req.Header.Set("X-Bigmodel-Authorization", "Bearer "+creds.AccessToken)
		}
	} else {
		appVer := p.detectAppVersion()
		q := url.Values{}
		q.Set("app_version", appVer)
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, p.zcodeBase()+"/api/v1/zcode-plan/billing/balance?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		applyZCodeSourceHeaders(req, appVer, p.resolveDeviceMid())
	}
	req.Header.Set("Authorization", "Bearer "+creds.ZCodeJWTToken)

	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("zcode.reqQuotaFailed"), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, &zcodeHTTPErr{status: resp.StatusCode, msg: i18n.T("zcode.quotaExpired401")}
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, &zcodeHTTPErr{status: resp.StatusCode, msg: i18n.T("zcode.quotaForbidden403")}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &zcodeHTTPErr{status: resp.StatusCode, msg: i18n.T("zcode.reqQuotaHTTP", resp.StatusCode)}
	}

	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("zcode.parseQuotaRespFailed"), err)
	}
	if codeVal, ok := hostenv.JSONInt64Field(root, "code"); !ok || codeVal != 0 {
		msg := spi.NonEmptyOr(hostenv.FirstString(root, "msg", "message"), i18n.T("zcode.quotaAPIFailed"))
		return nil, errors.New(msg)
	}
	data, _ := root["data"].(map[string]any)
	if data == nil {
		data = map[string]any{}
	}
	if pl.TeamPlan != nil {
		return parseTeamQuota(data)
	}
	return parsePersonalQuota(data), nil
}

func parseTeamQuota(data map[string]any) (*Quota, error) {
	usage, _ := data["total_usage"].(map[string]any)
	if usage == nil {
		return nil, errors.New(i18n.T("zcode.teamQuotaIncomplete"))
	}
	total, ok1 := jsonFloat(usage["limit"])
	used, ok2 := jsonFloat(usage["used"])
	rem, ok3 := jsonFloat(usage["remaining"])
	if !ok1 || !ok2 || !ok3 {
		return nil, errors.New(i18n.T("zcode.teamQuotaIncomplete"))
	}
	pct := computeRemainPct(total, rem)
	resetAt := jsonUnixSec(data["next_refresh_at"])
	plan := spi.NonEmptyOr(hostenv.FirstString(data, "level"), "Team")
	return &Quota{
		Plan:             plan,
		IsTeam:           true,
		HasUsage:         total > 0 || used > 0 || rem > 0,
		Total:            total,
		Used:             used,
		Remaining:        rem,
		RemainingPercent: pct,
		ResetAt:          resetAt,
		Items: []QuotaItem{{
			ID:         "zcode-team",
			Name:       "ZCode Team",
			Total:      total,
			Used:       used,
			Remaining:  rem,
			ResetAt:    resetAt,
			RemainingP: pct,
		}},
		UpdatedAt: time.Now().UnixMilli(),
	}, nil
}

func parsePersonalQuota(data map[string]any) *Quota {
	q := &Quota{UpdatedAt: time.Now().UnixMilli()}
	if plans, ok := data["plans"].([]any); ok {
		var fallbackPlan string
		for _, item := range plans {
			pm, _ := item.(map[string]any)
			if pm == nil {
				continue
			}
			name := hostenv.FirstString(pm, "name", "plan_id")
			if fallbackPlan == "" && name != "" {
				fallbackPlan = name
			}
			if strings.EqualFold(hostenv.FirstString(pm, "status"), "active") && name != "" {
				q.Plan = name
				break
			}
		}
		if q.Plan == "" {
			q.Plan = fallbackPlan
		}
	}
	if balances, ok := data["balances"].([]any); ok {
		for _, item := range balances {
			bm, _ := item.(map[string]any)
			if bm == nil {
				continue
			}
			tot, _ := jsonFloat(bm["total_units"])
			used, _ := jsonFloat(bm["used_units"])
			rem, hasRem := jsonFloat(bm["remaining_units"])
			if !hasRem {
				rem, _ = jsonFloat(bm["available_units"])
			}
			reset := jsonUnixSec(bm["period_end"])
			if reset == 0 {
				reset = jsonUnixSec(bm["expires_at"])
			}
			q.Total += tot
			q.Used += used
			q.Remaining += rem
			if reset > 0 && (q.ResetAt == 0 || reset < q.ResetAt) {
				q.ResetAt = reset
			}
			q.Items = append(q.Items, QuotaItem{
				ID:         hostenv.FirstString(bm, "entitlement_id", "id"),
				Name:       spi.NonEmptyOr(hostenv.FirstString(bm, "show_name", "name"), i18n.T("zcode.labelQuotaPack")),
				Total:      tot,
				Used:       used,
				Remaining:  rem,
				ResetAt:    reset,
				RemainingP: computeRemainPct(tot, rem),
			})
		}
	}
	if q.Total > 0 || len(q.Items) > 0 {
		q.HasUsage = true
		q.RemainingPercent = computeRemainPct(q.Total, q.Remaining)
	}
	return q
}

func computeRemainPct(total, remaining float64) int {
	if total <= 0 {
		if remaining > 0 {
			return 100
		}
		return 0
	}
	return hostenv.ClampQuotaInt(int(math.Round((remaining / total) * 100)))
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if pl.AuthMode == AuthModeAPIKey {
		q := Quota{Plan: "API Key", HasUsage: false, UpdatedAt: time.Now().UnixMilli()}
		pl.PlanType = "API Key"
		clearErr := ""
		reauth := false
		return spi.AccountMutation{
			Payload:          hostenv.MustMarshalJSON(pl),
			Quota:            hostenv.MustMarshalJSON(q),
			QuotaError:       &clearErr,
			RequiresReauth:   &reauth,
			TouchedRefreshed: true,
		}, nil
	}

	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	q, err := p.fetchQuota(ctx, pl, creds)
	if err != nil {
		errMsg := err.Error()
		mut := spi.AccountMutation{
			QuotaError:       &errMsg,
			TouchedRefreshed: true,
		}
		var httpErr *zcodeHTTPErr
		if errors.As(err, &httpErr) {
			if httpErr.status == http.StatusTooManyRequests && p.svc.Host != nil {
				p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "zcode_429", false)
			}
			if httpErr.status == http.StatusUnauthorized {
				reauth := true
				mut.RequiresReauth = &reauth
				mut.ReauthReason = &errMsg
			}
		} else if strings.Contains(errMsg, "HTTP 401") {
			reauth := true
			mut.RequiresReauth = &reauth
			mut.ReauthReason = &errMsg
		}
		return mut, err
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}
	if q.Plan != "" {
		pl.PlanType = q.Plan
	}
	clearErr := ""
	reauth := false
	return spi.AccountMutation{
		Payload:          hostenv.MustMarshalJSON(pl),
		Quota:            hostenv.MustMarshalJSON(q),
		QuotaError:       &clearErr,
		RequiresReauth:   &reauth,
		ReauthReason:     &clearErr,
		TouchedRefreshed: true,
	}, nil
}
