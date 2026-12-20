package freebies

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

func sealString(vault *persistence.SecretVault, plain string) (string, error) {
	if strings.TrimSpace(plain) == "" {
		return "", nil
	}
	if vault == nil {
		return "", errors.New(i18n.T("freebies.vaultNotInit"))
	}
	return vault.Seal(plain)
}

func openString(vault *persistence.SecretVault, sealed string) (string, error) {
	if strings.TrimSpace(sealed) == "" {
		return "", nil
	}
	if vault == nil {
		return "", errors.New(i18n.T("freebies.vaultNotInit"))
	}
	return vault.Open(sealed)
}

func maskSecretKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	n := len(runes)
	if n <= 8 {
		return "****"
	}
	head := 4
	if strings.HasPrefix(s, "sk-") && n >= 12 {
		head = 6
	}
	return string(runes[:head]) + "••••" + string(runes[n-4:])
}

func scrubLogMessage(msg string) string {
	clean := strings.TrimSpace(msg)
	if len(clean) > 400 {
		clean = clean[:400] + "..."
	}
	return clean
}

func readHTTPResponseBody(resp *http.Response) ([]byte, error) {
	var reader io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		reader = gz
	}
	return io.ReadAll(io.LimitReader(reader, 1024*1024))
}

func extractJSONPathValue(doc any, path string) (any, bool) {
	cur := doc
	for _, seg := range strings.Split(strings.TrimSpace(path), ".") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

func asFloat64(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func truncateSnippet(s string, maxLen int) string {
	clean := strings.TrimSpace(s)
	if len(clean) <= maxLen {
		return clean
	}
	return clean[:maxLen] + "..."
}

func extractHostLower(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(parsed.Hostname(), "www."))
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
