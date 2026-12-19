package proto

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

var (
	agValidationURLFieldRe  = regexp.MustCompile(`(?i)"validation_?url"\s*:\s*"((?:\\.|[^"\\])+)"`)
	agGoogleVerifyURLTextRe = regexp.MustCompile(`https://(?:accounts|myaccount|support)\.google\.com/[^\s"'<>\\\x60]+`)
)

func FormatGoogleValidationURL(rawURL, email string) string {
	trimmedURL, trimmedEmail := strings.TrimSpace(rawURL), strings.TrimSpace(email)
	if trimmedURL == "" || trimmedEmail == "" || strings.HasSuffix(strings.ToLower(trimmedEmail), "@pending.local") {
		return trimmedURL
	}
	parsed, err := url.Parse(trimmedURL)
	if err != nil {
		return trimmedURL
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "accounts.google.com" && host != "google.com" && !strings.HasSuffix(host, ".google.com") {
		return trimmedURL
	}
	q := parsed.Query()
	if cur := strings.TrimSpace(q.Get("authuser")); cur == "" || strings.Trim(cur, "0123456789") == "" {
		q.Set("authuser", trimmedEmail)
	}
	if strings.TrimSpace(q.Get("login_hint")) == "" {
		q.Set("login_hint", trimmedEmail)
	}
	if strings.TrimSpace(q.Get("Email")) == "" {
		q.Set("Email", trimmedEmail)
	}
	parsed.RawQuery = q.Encode()
	return parsed.String()
}

func ExtractGoogleValidationURL(email string, sources ...[]byte) string {
	for _, src := range sources {
		if m := agValidationURLFieldRe.FindSubmatch(src); len(m) == 2 {
			var decoded string
			if json.Unmarshal([]byte(`"`+string(m[1])+`"`), &decoded) == nil {
				if u := SanitizeValidationURL(decoded); u != "" {
					return FormatGoogleValidationURL(u, email)
				}
			}
		}
	}
	for _, src := range sources {
		for _, raw := range agGoogleVerifyURLTextRe.FindAllString(string(src), 8) {
			u := SanitizeValidationURL(raw)
			if u != "" && !strings.Contains(strings.ToLower(u), "/oauth2/") {
				return FormatGoogleValidationURL(u, email)
			}
		}
	}
	return ""
}

func SanitizeValidationURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), `.,;)]}"'`)
	parsed, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "accounts.google.com" && host != "myaccount.google.com" && host != "support.google.com" && !strings.HasSuffix(host, ".google.com") {
		return ""
	}
	return parsed.String()
}

func HasPriorDenialState(acc spi.StoredAccount, pl Payload, q *Quota) bool {
	return acc.RequiresReauth || strings.TrimSpace(pl.ValidationURL) != "" || (q != nil && q.IsForbidden) ||
		pl.ErrorReason == "VALIDATION_REQUIRED" || pl.ErrorReason == "ACCOUNT_DISABLED" || pl.ErrorReason == "SUBSCRIPTION_REQUIRED"
}

func PreservePreviousQuota(q, prev *Quota, summaryStale bool) {
	if q == nil || prev == nil {
		return
	}
	if (q.ProjectID != "" && prev.ProjectID != "" && q.ProjectID != prev.ProjectID) ||
		(q.SubscriptionTier != "" && prev.SubscriptionTier != "" && q.SubscriptionTier != prev.SubscriptionTier) {
		return
	}
	q.SubscriptionTier = spi.NonEmptyOr(q.SubscriptionTier, prev.SubscriptionTier)
	q.TierID = spi.NonEmptyOr(q.TierID, prev.TierID)
	q.ProjectID = spi.NonEmptyOr(q.ProjectID, prev.ProjectID)
	q.IsGCPTos = q.IsGCPTos || prev.IsGCPTos
	if len(q.Credits) == 0 && len(prev.Credits) > 0 {
		q.Credits = append([]Credit(nil), prev.Credits...)
	}
	if summaryStale || q.IsForbidden {
		if len(q.Buckets) == 0 && len(prev.Buckets) > 0 {
			q.Buckets = append([]QuotaBucket(nil), prev.Buckets...)
			q.Stale = true
			if prev.UpdatedAt > 0 {
				q.UpdatedAt = prev.UpdatedAt
			}
		}
		if len(q.Models) == 0 && len(prev.Models) > 0 {
			q.Models = append([]ModelQuota(nil), prev.Models...)
			q.Stale = true
		}
	}
}

func IsRetiredArgonBucket(id string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	return low == "argon:weekly" || low == "argon:5h" || (strings.HasPrefix(low, "gemini-argon-") && (strings.HasSuffix(low, "-weekly") || strings.HasSuffix(low, "-5h")))
}

func NormalizeBucketGroupKey(id, period string) string {
	key := strings.TrimSpace(id)
	if period != "" && strings.HasSuffix(key, period) {
		key = strings.TrimRight(strings.TrimSuffix(key, period), ":-")
	}
	switch strings.ToLower(key) {
	case "3p":
		return "claude"
	case "gemini-carbon-wtu", "gemini-carbon":
		return "carbon"
	default:
		return strings.ToLower(key)
	}
}

func FormatBucketLabel(group, period string) string {
	gName := strings.ToUpper(group[:1]) + group[1:]
	if group == "claude" {
		gName = "Claude"
	} else if group == "gemini" {
		gName = "Gemini"
	}
	pName := period
	if period == "weekly" {
		pName = "Weekly"
	}
	if pName == "" {
		return gName
	}
	return gName + " · " + pName
}

func BucketOrder(key string) int {
	orders := map[string]int{"gemini:5h": 1, "gemini:weekly": 2, "claude:5h": 3, "claude:weekly": 4}
	if n, ok := orders[key]; ok {
		return n
	}
	return 99
}
