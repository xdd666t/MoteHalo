package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CodexAuthFileInput 描述构造单个 CLIProxyAPI Codex 鉴权文件所需的字段。
type CodexAuthFileInput struct {
	Weight         int
	Priority       int
	WebSockets     bool
	IDToken        string
	AccessToken    string
	RefreshToken   string
	AccountID      string
	Email          string
	ExpUnix        int64
	TokenUpdatedAt int64
	PlanType       string
	ProxyURL       string
}

func MarshalCodexAuthFile(in CodexAuthFileInput) ([]byte, error) {
	expStr := ""
	if in.ExpUnix > 0 {
		expStr = time.Unix(in.ExpUnix, 0).UTC().Format(time.RFC3339)
	}
	lastRef := time.Now().UTC().Format(time.RFC3339)
	if in.TokenUpdatedAt > 0 {
		lastRef = time.Unix(in.TokenUpdatedAt, 0).UTC().Format(time.RFC3339)
	}
	return json.MarshalIndent(CodexAuthFile{
		Weight:       in.Weight,
		Priority:     in.Priority,
		WebSockets:   in.WebSockets,
		Type:         "codex",
		IDToken:      strings.TrimSpace(in.IDToken),
		AccessToken:  strings.TrimSpace(in.AccessToken),
		RefreshToken: strings.TrimSpace(in.RefreshToken),
		AccountID:    strings.TrimSpace(in.AccountID),
		Email:        strings.TrimSpace(in.Email),
		Expired:      expStr,
		LastRefresh:  lastRef,
		PlanType:     strings.ToLower(strings.TrimSpace(in.PlanType)),
		ProxyURL:     in.ProxyURL,
	}, "", "  ")
}

// CodexAuthFile 定义写入 CLIProxyAPI auth-dir 的单账号 JSON 协议结构。
type CodexAuthFile struct {
	Weight       int    `json:"weight,omitempty"`
	Priority     int    `json:"priority,omitempty"`
	WebSockets   bool   `json:"websockets,omitempty"`
	Type         string `json:"type"`
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id"`
	Email        string `json:"email"`
	Expired      string `json:"expired"`
	LastRefresh  string `json:"last_refresh"`
	PlanType     string `json:"plan_type,omitempty"`
	ProxyURL     string `json:"proxy_url,omitempty"`
}

func SanitizeAuthFileToken(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == '@' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._-")
	if out == "" {
		return "account"
	}
	if len(out) > 48 {
		return out[:48]
	}
	return out
}

func AuthFileNameForAccount(accountID, identityLabel, planType string) string {
	sum := sha256.Sum256([]byte(accountID))
	shortHash := hex.EncodeToString(sum[:4])
	email := SanitizeAuthFileToken(identityLabel)
	plan := SanitizeAuthFileToken(planType)
	if plan != "" && plan != "account" {
		return fmt.Sprintf("codex-%s-%s-%s.json", shortHash, email, plan)
	}
	return fmt.Sprintf("codex-%s-%s.json", shortHash, email)
}

func HashAccessToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:8])
}

func PruneRemovedAuthFiles(authDir string, keptFiles map[string]bool) error {
	entries, err := os.ReadDir(authDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		if !keptFiles[entry.Name()] {
			if err := os.Remove(filepath.Join(authDir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
