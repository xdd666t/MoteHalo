package proto

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"filippo.io/age"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/platform"
)

const codexAuthSecretKey = "global/CODEX_AUTH"

type CredStoreMode string

const (
	CredModeFile      CredStoreMode = "file"
	CredModeKeyring   CredStoreMode = "keyring"
	CredModeAuto      CredStoreMode = "auto"
	CredModeEphemeral CredStoreMode = "ephemeral"
)

var (
	reCredStoreLine   = regexp.MustCompile(`(?i)^\s*cli_auth_credentials_store\s*=\s*"([^"]+)"`)
	reSecretAuthFalse = regexp.MustCompile(`(?m)^\s*secret_auth_storage\s*=\s*false\b`)
)

func ProcessNames() []string {
	if runtime.GOOS == "windows" {
		return []string{"Codex.exe", "ChatGPT.exe", "codex.exe"}
	}
	return []string{"Codex", "ChatGPT", "codex"}
}

func MacAppPathFilters() []string {
	return []string{"Codex.app/", "ChatGPT.app/"}
}

// ResetCreditSummary 解析 rate_limit_reset_credits 接口片段。
type ResetCreditSummary struct {
	AvailableCount *int            `json:"available_count"`
	Credits        json.RawMessage `json:"credits"`
}

func (s ResetCreditSummary) Available() (int, []ResetCreditTime) {
	var records []map[string]any
	var times []ResetCreditTime
	if json.Unmarshal(s.Credits, &records) == nil {
		for _, r := range records {
			if !strings.EqualFold(hostenv.FirstString(r, "status"), "available") {
				continue
			}
			times = append(times, ResetCreditTime{
				GrantedAt: hostenv.ParseTimestampMs(r["granted_at"]),
				ExpiresAt: hostenv.ParseTimestampMs(r["expires_at"]),
			})
		}
	}
	count := len(times)
	if s.AvailableCount != nil {
		count = max(0, *s.AvailableCount)
	}
	if len(times) > count {
		return count, nil
	}
	slices.SortStableFunc(times, func(a, b ResetCreditTime) int {
		if a.ExpiresAt == b.ExpiresAt {
			return 0
		}
		if b.ExpiresAt == 0 || (a.ExpiresAt > 0 && a.ExpiresAt < b.ExpiresAt) {
			return -1
		}
		return 1
	})
	return count, times
}

func ParseCredStoreMode(baseDir string) CredStoreMode {
	raw, err := os.ReadFile(filepath.Join(baseDir, "config.toml"))
	if err != nil {
		return CredModeFile
	}
	inRoot := true
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := stripCredTOMLComment(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inRoot = false
			continue
		}
		if !inRoot {
			continue
		}
		if mode, ok := matchCredStoreModeLine(trimmed); ok {
			return mode
		}
	}
	if IsDirectKeyringStore(baseDir) {
		return CredModeKeyring
	}
	return CredModeFile
}

func stripCredTOMLComment(line string) string {
	trimmed := strings.TrimSpace(line)
	if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
		trimmed = strings.TrimSpace(trimmed[:idx])
	}
	return trimmed
}

func matchCredStoreModeLine(trimmed string) (CredStoreMode, bool) {
	m := reCredStoreLine.FindStringSubmatch(trimmed)
	if len(m) <= 1 {
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(m[1])) {
	case "file":
		return CredModeFile, true
	case "keyring":
		return CredModeKeyring, true
	case "auto":
		return CredModeAuto, true
	case "ephemeral":
		return CredModeEphemeral, true
	default:
		return "", false
	}
}

func IsDirectKeyringStore(baseDir string) bool {
	raw, err := os.ReadFile(filepath.Join(baseDir, "config.toml"))
	if err != nil {
		return false
	}
	inFeatures := false
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := stripCredTOMLComment(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inFeatures = strings.TrimSpace(trimmed[1:len(trimmed)-1]) == "features"
			continue
		}
		if inFeatures && reSecretAuthFalse.MatchString(trimmed) {
			return true
		}
	}
	return false
}

func credSpecForPath(resolvedPath, service, prefix string) platform.CredentialSpec {
	sum := sha256.Sum256([]byte(resolvedPath))
	user := fmt.Sprintf("%s|%s", prefix, hex.EncodeToString(sum[:])[:16])
	return platform.CredentialSpec{
		Service:       service,
		Account:       user,
		WindowsTarget: user + "." + service,
	}
}

func CredSpecs(baseDir, service, prefix string) []platform.CredentialSpec {
	resolved, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		if abs, aErr := filepath.Abs(baseDir); aErr == nil {
			resolved = abs
		} else {
			resolved = baseDir
		}
	}
	primary := credSpecForPath(resolved, service, prefix)
	if runtime.GOOS == "windows" && len(resolved) >= 2 && resolved[1] == ':' && !strings.HasPrefix(resolved, `\\?\`) {
		return []platform.CredentialSpec{
			credSpecForPath(`\\?\`+resolved, service, prefix),
			primary,
		}
	}
	return []platform.CredentialSpec{primary}
}

func PrimaryCredSpec(baseDir, service, prefix string) platform.CredentialSpec {
	return CredSpecs(baseDir, service, prefix)[0]
}

func ReadCredSpecs(host spi.HostServices, baseDir, service, prefix string) ([]byte, platform.CredentialSpec, bool, error) {
	if host == nil || host.Creds() == nil {
		return nil, platform.CredentialSpec{}, false, errors.New("no cred store")
	}
	specs := CredSpecs(baseDir, service, prefix)
	for _, spec := range specs {
		raw, found, err := host.Creds().Read(spec)
		if err == nil && found && len(bytes.TrimSpace(raw)) > 0 {
			return bytes.TrimSpace(raw), spec, true, nil
		}
	}
	return nil, specs[0], false, nil
}

func ReadWindowsDirectAuth(host spi.HostServices, baseDir string) ([]byte, error) {
	raw, _, found, err := ReadCredSpecs(host, baseDir, "Codex Auth", "cli")
	if err != nil || !found {
		return nil, errors.New("not found")
	}
	return raw, nil
}

func WriteWindowsDirectAuth(host spi.HostServices, baseDir string, payload map[string]any) error {
	_, spec, found, _ := ReadCredSpecs(host, baseDir, "Codex Auth", "cli")
	if !found {
		spec = PrimaryCredSpec(baseDir, "Codex Auth", "cli")
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return host.Creds().Write(spec, b)
}

func ReadWindowsAgeAuth(host spi.HostServices, baseDir, agePath string) ([]byte, error) {
	cipherBytes, err := os.ReadFile(agePath)
	if err != nil {
		return nil, err
	}
	passBytes, _, found, err := ReadCredSpecs(host, baseDir, "codex", "secrets")
	if err != nil || !found {
		return nil, errors.New("no age key")
	}
	ident, err := age.NewScryptIdentity(strings.TrimSpace(string(passBytes)))
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(bytes.NewReader(cipherBytes), ident)
	if err != nil {
		return nil, err
	}
	plain, err := io.ReadAll(io.LimitReader(r, 8<<20))
	if err != nil {
		return nil, err
	}
	var doc struct {
		Secrets map[string]string `json:"secrets"`
	}
	if err = json.Unmarshal(plain, &doc); err != nil {
		return nil, err
	}
	if s := strings.TrimSpace(doc.Secrets[codexAuthSecretKey]); s != "" {
		return []byte(s), nil
	}
	return nil, errors.New("missing secret key")
}

func WriteWindowsAgeAuth(host spi.HostServices, baseDir, agePath string, payload map[string]any) error {
	passBytes, spec, found, err := ReadCredSpecs(host, baseDir, "codex", "secrets")
	if err != nil {
		return err
	}
	passphrase := strings.TrimSpace(string(passBytes))
	if !found || passphrase == "" {
		buf := make([]byte, 32)
		_, _ = rand.Read(buf)
		passphrase = base64.StdEncoding.EncodeToString(buf)
		if wErr := host.Creds().Write(spec, []byte(passphrase)); wErr != nil {
			return wErr
		}
	}
	doc := loadExistingAgeDoc(agePath, passphrase)
	serialized, _ := json.Marshal(payload)
	secMap, _ := doc["secrets"].(map[string]any)
	if secMap == nil {
		secMap = map[string]any{}
	}
	secMap[codexAuthSecretKey] = string(serialized)
	doc["secrets"] = secMap
	docBytes, _ := json.Marshal(doc)
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	w, err := age.Encrypt(&out, recipient)
	if err != nil {
		return err
	}
	_, _ = w.Write(docBytes)
	_ = w.Close()
	return persistence.AtomicWriteFile(agePath, out.Bytes(), 0o600)
}

func loadExistingAgeDoc(agePath, passphrase string) map[string]any {
	doc := map[string]any{"version": 1, "secrets": map[string]any{}}
	existing, err := os.ReadFile(agePath)
	if err != nil {
		return doc
	}
	ident, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return doc
	}
	rdr, err := age.Decrypt(bytes.NewReader(existing), ident)
	if err != nil {
		return doc
	}
	if plain, err := io.ReadAll(io.LimitReader(rdr, 8<<20)); err == nil {
		_ = json.Unmarshal(plain, &doc)
	}
	return doc
}

func WriteCredStoreForSwitch(host spi.HostServices, home, authPath, agePath string, merged map[string]any) ([]string, error) {
	mode := ParseCredStoreMode(home)
	if mode == CredModeEphemeral {
		return nil, errors.New("当前 Codex config.toml 配置为 ephemeral 内存模式，不支持磁盘切号")
	}
	enc, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return nil, err
	}
	enc = append(enc, '\n')
	written := make([]string, 0, 3)
	direct := mode == CredModeKeyring || IsDirectKeyringStore(home)
	hasAge := hostenv.FileExistsRegular(agePath)

	if mode == CredModeKeyring {
		return writeKeyringPrimary(host, home, authPath, agePath, enc, merged, hasAge)
	}
	if err = persistence.AtomicWriteFile(authPath, enc, 0o600); err != nil {
		return nil, err
	}
	written = append(written, authPath)
	if mode == CredModeAuto || direct {
		if hasAge && !IsDirectKeyringStore(home) {
			if WriteWindowsAgeAuth(host, home, agePath, merged) == nil {
				written = append(written, agePath)
			}
		} else if _, err := ReadWindowsDirectAuth(host, home); direct || err == nil {
			if WriteWindowsDirectAuth(host, home, merged) == nil {
				written = append(written, "CredManager:Codex Auth")
			}
		}
	} else if hasAge && WriteWindowsAgeAuth(host, home, agePath, merged) == nil {
		written = append(written, agePath)
	}
	return written, nil
}

func writeKeyringPrimary(host spi.HostServices, home, authPath, agePath string, enc []byte, merged map[string]any, hasAge bool) ([]string, error) {
	written := make([]string, 0, 2)
	if hasAge && !IsDirectKeyringStore(home) {
		if err := WriteWindowsAgeAuth(host, home, agePath, merged); err != nil {
			return nil, err
		}
		written = append(written, agePath)
	} else {
		if err := WriteWindowsDirectAuth(host, home, merged); err != nil {
			return nil, err
		}
		written = append(written, "CredManager:Codex Auth")
	}
	if hostenv.FileExistsRegular(authPath) && persistence.AtomicWriteFile(authPath, enc, 0o600) == nil {
		written = append(written, authPath)
	}
	return written, nil
}

func RawMatchesAccount(raw []byte, acc spi.StoredAccount, pl Payload, creds Credentials) bool {
	var af AuthFile
	if json.Unmarshal(raw, &af) != nil {
		return false
	}
	if pl.AuthMode == "apikey" {
		if af.AuthMode != "" && !strings.EqualFold(af.AuthMode, "apikey") {
			return false
		}
		k, _ := af.OpenAIAPIKey.(string)
		return creds.APIKey != "" && strings.TrimSpace(k) == creds.APIKey
	}
	if strings.EqualFold(af.AuthMode, "apikey") || af.Tokens == nil {
		return false
	}
	if creds.RefreshToken != "" && strings.TrimSpace(af.Tokens.RefreshToken) == creds.RefreshToken {
		return true
	}
	ident := ExtractIdentity(af.Tokens.IDToken, af.Tokens.AccessToken)
	localAccID := spi.NonEmptyOr(strings.TrimSpace(af.Tokens.AccountID), ident.AccountID)
	if pl.AccountID != "" && localAccID != "" {
		if !strings.EqualFold(pl.AccountID, localAccID) {
			return false
		}
		if pl.OrganizationID != "" && ident.OrganizationID != "" && !strings.EqualFold(pl.OrganizationID, ident.OrganizationID) {
			return false
		}
		return true
	}
	if pl.OrganizationID != "" && ident.OrganizationID != "" && !strings.EqualFold(pl.OrganizationID, ident.OrganizationID) {
		return false
	}
	return acc.Identity != "" && ident.Email != "" && strings.EqualFold(acc.Identity, ident.Email)
}

func ShouldAdoptLocalSnapshot(localAcc, localRef string, localLastRef int64, curAcc, curRef string, curUpd int64) bool {
	if localAcc == "" || (localAcc == curAcc && (localRef == "" || localRef == curRef)) {
		return false
	}
	if curAcc == "" {
		return true
	}
	lExp, cExp := hostenv.JWTExpUnix(localAcc), hostenv.JWTExpUnix(curAcc)
	if lExp > 0 && cExp > 0 {
		if lExp < cExp {
			return false
		}
		if lExp > cExp {
			return true
		}
	}
	if IsJWTExpired(localAcc) && !IsJWTExpired(curAcc) {
		return false
	}
	if localLastRef > 0 && curUpd > 0 {
		return localLastRef > curUpd
	}
	return localLastRef > 0 && curUpd == 0
}
