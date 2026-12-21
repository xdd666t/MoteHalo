package risk

import (
	"encoding/json"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

// Signal 描述一次评估后得到的账号当前风控/异常判定结果（零平台硬编码）。
type Signal struct {
	AtRisk     bool
	Kind       string
	ReasonCode string
	Summary    string
	RawDetail  string
}

type payloadProbe struct {
	IsForbidden    bool
	ValidationURL  string
	ErrorReason    string
	DisabledReason string
	Diagnostic     string
	QuotaErrorCode int
}

var transientNoiseTokens = []string{
	"context deadline exceeded",
	"context canceled",
	"i/o timeout",
	"client.timeout",
	"connection refused",
	"connection reset",
	"unexpected eof",
	"no such host",
	"tls handshake timeout",
	"dial tcp",
	"dial udp",
	"proxyconnect",
	"socks connect",
	"network is unreachable",
	"temporary failure in name resolution",
	"bad gateway",
	"service unavailable",
	"gateway timeout",
	"executable file not found",
	"file does not exist",
	"cli not found",
	// @i18n-ignore: 匹配上游错误关键字
	"未安装",
	// @i18n-ignore: 匹配上游错误关键字
	"未找到客户端",
	// @i18n-ignore: 匹配上游错误关键字
	"网络超时",
	// @i18n-ignore: 匹配上游错误关键字
	"连接超时",
	// @i18n-ignore: 匹配上游错误关键字
	"请求超时",
	// @i18n-ignore: 匹配上游错误关键字
	"代理连接失败",
}

var localSafetyNoiseTokens = []string{
	"isolation_mismatch",
	"isolation mismatch",
	"quota_cli_io",
	"quota_cli_outdated",
	"quota_cli_required",
	"quota_cli_timeout",
	"quota_cli_invalid_response",
	"quota_proxy_missing",
	"quota_proxy_bridge",
	// @i18n-ignore: 匹配上游/本机保护提示关键字
	"未确认使用隔离文件存储",
	// @i18n-ignore: 匹配上游/本机保护提示关键字
	"运行身份与目标账号不一致",
	// @i18n-ignore: 匹配上游/本机保护提示关键字
	"已拒绝写入以防串号",
	// @i18n-ignore: 匹配上游/本机保护提示关键字
	"以防串号",
}

var bannedTokens = []string{
	"account_disabled",
	"account disabled",
	"banned",
	"suspended",
	"deactivated",
	"terminated",
	"account has been disabled",
	// @i18n-ignore: 匹配上游错误关键字
	"封禁",
	// @i18n-ignore: 匹配上游错误关键字
	"已封",
	// @i18n-ignore: 匹配上游错误关键字
	"停用",
	// @i18n-ignore: 匹配上游错误关键字
	"已禁用",
	// @i18n-ignore: 匹配上游错误关键字
	"账号被禁用",
}

var restrictionTokens = []string{
	"validation_required",
	"eligibility check failed",
	"subscription_required",
	"payment_required",
	"forbidden",
	"restricted",
	"verify your account",
	"verification required",
	"captcha",
	"abuse",
	"risk",
	"403",
	"402",
	// @i18n-ignore: 匹配上游错误关键字
	"风控",
	// @i18n-ignore: 匹配上游错误关键字
	"验证",
	// @i18n-ignore: 匹配上游错误关键字
	"受限",
	// @i18n-ignore: 匹配上游错误关键字
	"暂不可用",
	// @i18n-ignore: 匹配上游错误关键字
	"地区不支持",
	// @i18n-ignore: 匹配上游错误关键字
	"资格校验",
}

var reauthTokens = []string{
	"invalid_grant",
	"unauthorized",
	"auth_required",
	"token_expired",
	"session_expired",
	"refresh token",
	"401",
	// @i18n-ignore: 匹配上游错误关键字
	"重新授权",
	// @i18n-ignore: 匹配上游错误关键字
	"重登",
	// @i18n-ignore: 匹配上游错误关键字
	"登录失效",
	// @i18n-ignore: 匹配上游错误关键字
	"授权失效",
	// @i18n-ignore: 匹配上游错误关键字
	"凭据失效",
}

// IsTransientNetworkNoise 判断错误文本是否属于纯网络/代理/本机环境临时噪音。
func IsTransientNetworkNoise(text string) bool {
	low := strings.ToLower(strings.TrimSpace(text))
	if low == "" {
		return false
	}
	if containsAny(low, bannedTokens) || containsAny(low, restrictionTokens) || containsAny(low, reauthTokens) {
		return false
	}
	return containsAny(low, transientNoiseTokens)
}

// IsLocalEnvironmentNoise 判断错误码或文本是否属于本机 CLI 环境/隔离防串号保护（非上游账号风控）。
func IsLocalEnvironmentNoise(parts ...string) bool {
	low := strings.ToLower(strings.Join(parts, " "))
	if strings.TrimSpace(low) == "" {
		return false
	}
	return containsAny(low, localSafetyNoiseTokens)
}

// ClassifyAccount 综合账号持久化字段与标准投影，判定其当前是否处于真实账号侧风控/封禁/需重登状态。
func ClassifyAccount(acc spi.StoredAccount, proj spi.AccountProjection) Signal {
	probe := inspectRawFields(acc.Payload, acc.Quota)
	status := strings.ToLower(strings.TrimSpace(acc.Status))
	rawDetail := joinUniqueDiagnostic(probe.Diagnostic, acc.QuotaError, probe.DisabledReason, acc.ReauthReason, proj.StatusWarning)
	combined := strings.ToLower(strings.Join([]string{
		status,
		probe.ErrorReason,
		acc.ReauthReason,
		probe.DisabledReason,
		acc.QuotaError,
		proj.StatusWarning,
		probe.Diagnostic,
	}, " "))

	hardFlag := status == "banned" || status == "disabled" || probe.IsForbidden || probe.ValidationURL != "" || acc.RequiresReauth
	if !hardFlag && proj.Health != "abnormal" {
		return Signal{}
	}
	if !hardFlag && (IsTransientNetworkNoise(rawDetail) || IsLocalEnvironmentNoise(probe.ErrorReason, rawDetail)) {
		return Signal{}
	}

	kind := classifyKind(status, acc.RequiresReauth, probe, combined)
	reasonCode := extractReasonCode(status, probe, acc.ReauthReason, combined)
	summary := buildSummary(kind, reasonCode, probe.DisabledReason, proj.StatusWarning, acc.QuotaError, acc.ReauthReason, rawDetail)
	return Signal{
		AtRisk:     true,
		Kind:       kind,
		ReasonCode: reasonCode,
		Summary:    summary,
		RawDetail:  strings.TrimSpace(rawDetail),
	}
}

func classifyKind(status string, reqReauth bool, probe payloadProbe, combined string) string {
	if status == "banned" || status == "disabled" || containsAny(combined, bannedTokens) {
		return spi.RiskKindBanned
	}
	if probe.IsForbidden || probe.ValidationURL != "" || probe.QuotaErrorCode == 403 || probe.QuotaErrorCode == 402 || containsAny(combined, restrictionTokens) {
		return spi.RiskKindTriggered
	}
	if reqReauth || probe.QuotaErrorCode == 401 || containsAny(combined, reauthTokens) {
		return spi.RiskKindReauthRequired
	}
	return spi.RiskKindTriggered
}

func extractReasonCode(status string, probe payloadProbe, reauthReason, combined string) string {
	for _, cand := range []string{probe.ErrorReason, reauthReason} {
		code := normalizeCodeToken(cand)
		if code != "" {
			return code
		}
	}
	switch {
	case status == "banned":
		return "ACCOUNT_BANNED"
	case status == "disabled":
		return "ACCOUNT_DISABLED"
	case probe.ValidationURL != "" || strings.Contains(combined, "validation_required") || strings.Contains(combined, "eligibility check failed"):
		return "VALIDATION_REQUIRED"
	case probe.IsForbidden || probe.QuotaErrorCode == 403 || strings.Contains(combined, "403"):
		return "HTTP_403_FORBIDDEN"
	case probe.QuotaErrorCode == 402 || strings.Contains(combined, "402"):
		return "PAYMENT_REQUIRED"
	case probe.QuotaErrorCode == 401 || strings.Contains(combined, "401") || strings.Contains(combined, "invalid_grant"):
		return "AUTH_REQUIRED"
	default:
		return "ACCOUNT_ABNORMAL"
	}
}

func normalizeCodeToken(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" || len(t) > 48 {
		return ""
	}
	for _, r := range t {
		isUpper := r >= 'A' && r <= 'Z'
		isDigit := r >= '0' && r <= '9'
		if !isUpper && !isDigit && r != '_' {
			return ""
		}
	}
	return t
}

func buildSummary(kind, code string, candidates ...string) string {
	for _, c := range candidates {
		line := firstLineTrimmed(c)
		if line != "" && normalizeCodeToken(line) == "" {
			return TruncateRunes(line, spi.MaxSyncRiskSummaryRunes)
		}
	}
	switch kind {
	case spi.RiskKindBanned:
		return i18n.T("ai.spi.riskBanned")
	case spi.RiskKindReauthRequired:
		return i18n.T("ai.spi.riskReauth")
	default:
		if code == "VALIDATION_REQUIRED" {
			return i18n.T("ai.spi.riskValidationRequired")
		}
		return i18n.T("ai.spi.riskRestricted")
	}
}

func inspectRawFields(payloadRaw, quotaRaw json.RawMessage) payloadProbe {
	var out payloadProbe
	apply := func(raw json.RawMessage) {
		if len(raw) == 0 || string(raw) == "null" {
			return
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return
		}
		if v, ok := readBool(m, "isForbidden", "is_forbidden", "disabled", "banned"); ok && v {
			out.IsForbidden = true
		}
		if out.ValidationURL == "" {
			out.ValidationURL = readString(m, "validationUrl", "validation_url")
		}
		if out.ErrorReason == "" {
			out.ErrorReason = readString(m, "errorReason", "error_reason", "statusReason")
		}
		if out.DisabledReason == "" {
			out.DisabledReason = readString(m, "disabledReason", "disabled_reason")
		}
		if out.Diagnostic == "" {
			out.Diagnostic = readString(m, "diagnostic", "lastError", "cliError", "agyError")
		}
		if out.QuotaErrorCode == 0 {
			out.QuotaErrorCode = readInt(m, "quotaErrorCode", "quota_error_code", "errorCode")
		}
	}
	apply(payloadRaw)
	apply(quotaRaw)
	return out
}

func readBool(m map[string]any, keys ...string) (bool, bool) {
	for _, k := range keys {
		if v, ok := m[k].(bool); ok {
			return v, true
		}
	}
	return false, false
}

func readString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func readInt(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if v, ok := m[k].(float64); ok && v > 0 {
			return int(v)
		}
	}
	return 0
}

func joinUniqueDiagnostic(parts ...string) string {
	seen := make(map[string]bool, len(parts))
	var kept []string
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		kept = append(kept, t)
	}
	return strings.Join(kept, "\n")
}

func firstLineTrimmed(s string) string {
	clean := strings.TrimSpace(s)
	if idx := strings.IndexAny(clean, "\r\n"); idx >= 0 {
		clean = strings.TrimSpace(clean[:idx])
	}
	return clean
}

func containsAny(haystack string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}
