package hostenv

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func FirstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func ExtractStringSlice(m map[string]any, keys ...string) []string {
	if m == nil {
		return nil
	}
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || raw == nil {
			continue
		}
		var out []string
		seen := make(map[string]struct{})
		appendClean := func(s string) {
			t := strings.TrimSpace(s)
			if t == "" {
				return
			}
			low := strings.ToLower(t)
			if _, dup := seen[low]; dup {
				return
			}
			seen[low] = struct{}{}
			out = append(out, t)
		}
		switch arr := raw.(type) {
		case []any:
			for _, el := range arr {
				if s, ok := el.(string); ok {
					appendClean(s)
				}
			}
		case []string:
			for _, s := range arr {
				appendClean(s)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func FirstNonNil(vals ...any) any {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

func AnyFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func ClampFloat(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func ClampQuotaInt(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func DecodeJWTPayload(tok string) map[string]any {
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) < 2 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		raw, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return nil
		}
	}
	var claims map[string]any
	if json.Unmarshal(raw, &claims) != nil {
		return nil
	}
	return claims
}

func JWTExpUnix(tok string) int64 {
	claims := DecodeJWTPayload(tok)
	if claims == nil {
		return 0
	}
	if f, ok := AnyFloat(claims["exp"]); ok && f > 0 {
		return int64(f)
	}
	return 0
}

func JSONInt64Field(m map[string]any, keys ...string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	for _, k := range keys {
		raw, exists := m[k]
		if !exists || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case float64:
			return int64(v), true
		case int64:
			return v, true
		case int:
			return int64(v), true
		case string:
			var n int64
			if _, err := fmt.Sscanf(strings.TrimSpace(v), "%d", &n); err == nil {
				return n, true
			}
		}
	}
	return 0, false
}

func ParseJSONBool(m map[string]any, keys ...string) (bool, bool) {
	for _, k := range keys {
		raw, exists := m[k]
		if !exists || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case bool:
			return v, true
		case float64:
			return v != 0, true
		case int:
			return v != 0, true
		case string:
			low := strings.ToLower(strings.TrimSpace(v))
			if low == "true" || low == "1" {
				return true, true
			}
			if low == "false" || low == "0" {
				return false, true
			}
		}
	}
	return false, false
}

func ParseTimestampMs(v any) int64 {
	switch x := v.(type) {
	case float64:
		n := int64(x)
		if n <= 0 {
			return 0
		}
		if n > 10_000_000_000 {
			return n
		}
		return n * 1000
	case int64:
		if x <= 0 {
			return 0
		}
		if x > 10_000_000_000 {
			return x
		}
		return x * 1000
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z", "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UnixMilli()
			}
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
			if n > 10_000_000_000 {
				return n
			}
			return n * 1000
		}
	}
	return 0
}

func UnsealJSONMap(host spi.HostServices, sealed string) map[string]any {
	if host == nil || strings.TrimSpace(sealed) == "" {
		return nil
	}
	raw := strings.TrimSpace(host.OpenSecret(sealed))
	if raw == "" {
		return nil
	}
	var out map[string]any
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

func SealJSONMap(host spi.HostServices, m map[string]any) string {
	if host == nil || len(m) == 0 {
		return ""
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	sealed, err := host.SealSecret(string(raw))
	if err != nil {
		return ""
	}
	return sealed
}

func UnmarshalJSON[T any](raw json.RawMessage) (T, bool) {
	var out T
	if len(raw) == 0 || string(raw) == "null" {
		return out, false
	}
	if json.Unmarshal(raw, &out) != nil {
		return out, false
	}
	return out, true
}

func MustMarshalJSON(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func IsAccountStatusBanned(status, reason string) bool {
	s := strings.ToLower(strings.TrimSpace(status))
	r := strings.ToLower(strings.TrimSpace(reason))
	for _, kw := range []string{"banned", "suspended", "disabled", "restricted", "terminated"} {
		if strings.Contains(s, kw) || strings.Contains(r, kw) {
			return true
		}
	}
	return false
}

func ParseRetryAfterSeconds(h http.Header) int {
	if h == nil {
		return 0
	}
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if sec, err := strconv.Atoi(v); err == nil && sec > 0 {
		return sec
	}
	if t, err := http.ParseTime(v); err == nil {
		if diff := int(time.Until(t).Seconds()); diff > 0 {
			return diff
		}
	}
	return 0
}

func PostJSONSimple(ctx context.Context, client *http.Client, endpoint string, body []byte, headers map[string]string) (map[string]any, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, resp.StatusCode, err
	}
	return out, resp.StatusCode, nil
}

func ExtractNestedString(root map[string]any, paths ...[]string) string {
	if root == nil {
		return ""
	}
	for _, p := range paths {
		var cur any = root
		for _, seg := range p {
			m, ok := cur.(map[string]any)
			if !ok || m == nil {
				cur = nil
				break
			}
			cur = m[seg]
		}
		switch v := cur.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		case float64:
			return fmt.Sprintf("%.0f", v)
		}
	}
	return ""
}

func ExtractNestedTimestampMs(root map[string]any, paths ...[]string) int64 {
	if root == nil {
		return 0
	}
	for _, p := range paths {
		var cur any = root
		for _, seg := range p {
			m, ok := cur.(map[string]any)
			if !ok || m == nil {
				cur = nil
				break
			}
			cur = m[seg]
		}
		if ms := ParseTimestampMs(cur); ms > 0 {
			return ms
		}
	}
	return 0
}

func PKCS7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - (len(data) % blockSize)
	out := make([]byte, len(data)+pad)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func PKCS7Unpad(data []byte, blockSize int) ([]byte, bool) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, false
	}
	pad := int(data[len(data)-1])
	if pad <= 0 || pad > blockSize || pad > len(data) {
		return nil, false
	}
	for i := len(data) - pad; i < len(data); i++ {
		if int(data[i]) != pad {
			return nil, false
		}
	}
	return data[:len(data)-pad], true
}

func BuildIsolatedDesktopBaseEnv(profileDir string) []string {
	env := []string{
		"HOME=" + profileDir,
		"USERPROFILE=" + profileDir,
	}
	switch runtime.GOOS {
	case "windows":
		env = append(env,
			"APPDATA="+filepath.Join(profileDir, "appdata"),
			"LOCALAPPDATA="+filepath.Join(profileDir, "localappdata"),
		)
	case "linux":
		env = append(env,
			"XDG_CONFIG_HOME="+filepath.Join(profileDir, ".config"),
			"XDG_DATA_HOME="+filepath.Join(profileDir, ".local", "share"),
		)
	}
	return env
}

// ReadSQLiteItemTable 只读查询 VS Code / Electron 类桌面端 state.vscdb 的 ItemTable 键值。
func ReadSQLiteItemTable(dbPath string, keys []string) (map[string]string, error) {
	if !FileExistsRegular(dbPath) || len(keys) == 0 {
		return nil, os.ErrNotExist
	}
	dsn := fmt.Sprintf("file:%s?mode=ro&_busy_timeout=2000", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	out := make(map[string]string, len(keys))
	for _, k := range keys {
		var val sql.NullString
		if qErr := db.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, k).Scan(&val); qErr == nil && val.Valid {
			out[k] = val.String
		}
	}
	return out, nil
}

// WriteSQLiteItemTable 事务写入或删除 VS Code / Electron 类桌面端 state.vscdb 的 ItemTable 键值。
func WriteSQLiteItemTable(dbPath string, updates map[string]*string) error {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return err
	}
	dsn := fmt.Sprintf("file:%s?_busy_timeout=5000", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer db.Close()

	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)`); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for k, v := range updates {
		if v == nil {
			if _, err = tx.Exec(`DELETE FROM ItemTable WHERE key = ?`, k); err != nil {
				return err
			}
		} else {
			if _, err = tx.Exec(`INSERT OR REPLACE INTO ItemTable (key, value) VALUES (?, ?)`, k, *v); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// FormatShortResetDuration 格式化剩余重置倒计时（如 "2h15m" / "3d" / "45m"）。
func FormatShortResetDuration(deltaMs int64) string {
	if deltaMs <= 0 {
		return i18n.T("ai.hostenv.resetDone")
	}
	mins := deltaMs / 60_000
	if mins < 60 {
		if mins < 1 {
			mins = 1
		}
		return fmt.Sprintf("%dm", mins)
	}
	hrs := mins / 60
	if hrs < 48 {
		rem := mins % 60
		if rem > 0 && hrs < 10 {
			return fmt.Sprintf("%dh%dm", hrs, rem)
		}
		return fmt.Sprintf("%dh", hrs)
	}
	days := int(math.Round(float64(hrs) / 24.0))
	return fmt.Sprintf("%dd", days)
}

// FormatCompactCredits 格式化紧凑积分数字（如 "1.2k" / "850" / "12.5"）。
func FormatCompactCredits(v float64) string {
	if v >= 10000 {
		return fmt.Sprintf("%.1fk", v/1000.0)
	}
	if v >= 1000 {
		return fmt.Sprintf("%.2fk", v/1000.0)
	}
	if math.Abs(v-math.Round(v)) < 0.05 {
		return fmt.Sprintf("%.0f", math.Round(v))
	}
	return fmt.Sprintf("%.1f", v)
}

// BuildStandardSummary 基于单账号投影函数聚合通用 PlatformSummary（含健康统计、签到统计与推荐候选）。
func BuildStandardSummary(platformID string, accs []spi.StoredAccount, activeID string, project func(spi.StoredAccount) spi.AccountProjection) spi.PlatformSummary {
	sum := spi.PlatformSummary{
		Platform: platformID,
		Total:    len(accs),
	}
	var bestRec *spi.AccountProjection
	for _, a := range accs {
		p := project(a)
		switch p.Health {
		case "healthy":
			sum.Healthy++
		case "abnormal":
			sum.Abnormal++
		}
		if p.CanCheckin {
			sum.CheckinCapable++
			if p.CheckedInToday {
				sum.CheckedIn++
			}
		}
		if a.ID == activeID {
			cp := p
			sum.ActiveAccount = &cp
		} else if p.CanSwitch && p.EligibleForAuto && p.Health != "abnormal" {
			if bestRec == nil || p.Score > bestRec.Score {
				cp := p
				bestRec = &cp
			}
		}
	}
	sum.Recommended = bestRec
	return sum
}

func StrPtr(s string) *string { return &s }
func BoolPtr(b bool) *bool    { return &b }
func IntPtr(i int) *int       { return &i }

func DeepCloneJSONMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	b, err := json.Marshal(in)
	if err != nil {
		return nil
	}
	var out map[string]any
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	return out
}
