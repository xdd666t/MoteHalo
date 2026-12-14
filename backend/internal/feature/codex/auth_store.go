package codex

import (
	"bytes"
	"context"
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
	"strings"
	"time"

	"filippo.io/age"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/platform"
)

const codexAuthSecretKey = "global/CODEX_AUTH"

type credStoreMode string

const (
	credModeFile      credStoreMode = "file"
	credModeKeyring   credStoreMode = "keyring"
	credModeAuto      credStoreMode = "auto"
	credModeEphemeral credStoreMode = "ephemeral"
)

var (
	reCredStoreLine   = regexp.MustCompile(`(?i)^\s*cli_auth_credentials_store\s*=\s*"([^"]+)"`)
	reSecretAuthFalse = regexp.MustCompile(`(?m)^\s*secret_auth_storage\s*=\s*false\b`)
)

func parseCredStoreMode(baseDir string) credStoreMode {
	raw, err := os.ReadFile(filepath.Join(baseDir, "config.toml"))
	if err != nil {
		return credModeFile
	}
	inRoot := true
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[:idx])
		}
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
		if m := reCredStoreLine.FindStringSubmatch(trimmed); len(m) > 1 {
			switch strings.ToLower(strings.TrimSpace(m[1])) {
			case "file":
				return credModeFile
			case "keyring":
				return credModeKeyring
			case "auto":
				return credModeAuto
			case "ephemeral":
				return credModeEphemeral
			}
		}
	}
	if isDirectKeyringStore(baseDir) {
		return credModeKeyring
	}
	return credModeFile
}

func isDirectKeyringStore(baseDir string) bool {
	raw, err := os.ReadFile(filepath.Join(baseDir, "config.toml"))
	if err != nil {
		return false
	}
	inFeatures := false
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[:idx])
		}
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

func codexCredSpecForPath(resolvedPath, service, prefix string) platform.CredentialSpec {
	sum := sha256.Sum256([]byte(resolvedPath))
	user := fmt.Sprintf("%s|%s", prefix, hex.EncodeToString(sum[:])[:16])
	return platform.CredentialSpec{
		Service:       service,
		Account:       user,
		WindowsTarget: user + "." + service,
	}
}

func codexCredSpecs(baseDir, service, prefix string) []platform.CredentialSpec {
	resolved, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		if abs, aErr := filepath.Abs(baseDir); aErr == nil {
			resolved = abs
		} else {
			resolved = baseDir
		}
	}
	primary := codexCredSpecForPath(resolved, service, prefix)
	if runtime.GOOS == "windows" && len(resolved) >= 2 && resolved[1] == ':' && !strings.HasPrefix(resolved, `\\?\`) {
		// 兼容官方 Rust Codex CLI 在 Windows 下 fs::canonicalize 附带 \\?\ 前缀派生的哈希键
		return []platform.CredentialSpec{
			codexCredSpecForPath(`\\?\`+resolved, service, prefix),
			primary,
		}
	}
	return []platform.CredentialSpec{primary}
}

func codexPrimaryCredSpec(baseDir, service, prefix string) platform.CredentialSpec {
	specs := codexCredSpecs(baseDir, service, prefix)
	return specs[0]
}

func (p *Plugin) readCodexCredSpecs(baseDir, service, prefix string) ([]byte, platform.CredentialSpec, bool, error) {
	if p.svc.Host == nil || p.svc.Host.Creds() == nil {
		return nil, platform.CredentialSpec{}, false, errors.New("no cred store")
	}
	specs := codexCredSpecs(baseDir, service, prefix)
	for _, spec := range specs {
		raw, found, err := p.svc.Host.Creds().Read(spec)
		if err == nil && found && len(bytes.TrimSpace(raw)) > 0 {
			return bytes.TrimSpace(raw), spec, true, nil
		}
	}
	return nil, specs[0], false, nil
}

func (p *Plugin) readWindowsDirectAuth(baseDir string) ([]byte, error) {
	raw, _, found, err := p.readCodexCredSpecs(baseDir, "Codex Auth", "cli")
	if err != nil || !found {
		return nil, errors.New("not found")
	}
	return raw, nil
}

func (p *Plugin) writeWindowsDirectAuth(baseDir string, payload map[string]any) error {
	_, spec, found, _ := p.readCodexCredSpecs(baseDir, "Codex Auth", "cli")
	if !found {
		spec = codexPrimaryCredSpec(baseDir, "Codex Auth", "cli")
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return p.svc.Host.Creds().Write(spec, b)
}

func (p *Plugin) readWindowsAgeAuth(baseDir, agePath string) ([]byte, error) {
	cipherBytes, err := os.ReadFile(agePath)
	if err != nil {
		return nil, err
	}
	passBytes, _, found, err := p.readCodexCredSpecs(baseDir, "codex", "secrets")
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

func (p *Plugin) writeWindowsAgeAuth(baseDir, agePath string, payload map[string]any) error {
	passBytes, spec, found, err := p.readCodexCredSpecs(baseDir, "codex", "secrets")
	if err != nil {
		return err
	}
	passphrase := strings.TrimSpace(string(passBytes))
	if !found || passphrase == "" {
		buf := make([]byte, 32)
		_, _ = rand.Read(buf)
		passphrase = base64.StdEncoding.EncodeToString(buf)
		if wErr := p.svc.Host.Creds().Write(spec, []byte(passphrase)); wErr != nil {
			return wErr
		}
	}
	doc := map[string]any{"version": 1, "secrets": map[string]any{}}
	if existing, rErr := os.ReadFile(agePath); rErr == nil {
		if ident, iErr := age.NewScryptIdentity(passphrase); iErr == nil {
			if rdr, dErr := age.Decrypt(bytes.NewReader(existing), ident); dErr == nil {
				if plain, pErr := io.ReadAll(io.LimitReader(rdr, 8<<20)); pErr == nil {
					_ = json.Unmarshal(plain, &doc)
				}
			}
		}
	}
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

func (p *Plugin) writeCredStoreForSwitch(home, authPath, agePath string, merged map[string]any) ([]string, error) {
	mode := parseCredStoreMode(home)
	if mode == credModeEphemeral {
		return nil, errors.New("当前 Codex config.toml 配置为 ephemeral 内存模式，不支持磁盘切号")
	}
	enc, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return nil, err
	}
	enc = append(enc, '\n')
	written := make([]string, 0, 3)
	direct := mode == credModeKeyring || isDirectKeyringStore(home)
	hasAge := hostenv.FileExistsRegular(agePath)

	if mode == credModeKeyring {
		if hasAge && !isDirectKeyringStore(home) {
			if err = p.writeWindowsAgeAuth(home, agePath, merged); err != nil {
				return nil, err
			}
			written = append(written, agePath)
		} else {
			if err = p.writeWindowsDirectAuth(home, merged); err != nil {
				return nil, err
			}
			written = append(written, "CredManager:Codex Auth")
		}
		if hostenv.FileExistsRegular(authPath) && persistence.AtomicWriteFile(authPath, enc, 0o600) == nil {
			written = append(written, authPath)
		}
		return written, nil
	}
	if err = persistence.AtomicWriteFile(authPath, enc, 0o600); err != nil {
		return nil, err
	}
	written = append(written, authPath)
	if mode == credModeAuto || direct {
		if hasAge && !isDirectKeyringStore(home) {
			if p.writeWindowsAgeAuth(home, agePath, merged) == nil {
				written = append(written, agePath)
			}
		} else if _, err := p.readWindowsDirectAuth(home); direct || err == nil {
			if p.writeWindowsDirectAuth(home, merged) == nil {
				written = append(written, "CredManager:Codex Auth")
			}
		}
	} else if hasAge && p.writeWindowsAgeAuth(home, agePath, merged) == nil {
		written = append(written, agePath)
	}
	return written, nil
}

func mergeAuthJSONFromRaw(raw []byte, next map[string]any) map[string]any {
	merged := make(map[string]any)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &merged)
	}
	for k := range merged {
		switch strings.ToLower(k) {
		case "auth_mode", "openai_api_key", "tokens", "personal_access_token", "agent_identity", "last_refresh", "access_token", "refresh_token", "id_token", "base_url", "api_base_url":
			delete(merged, k)
		}
	}
	for k, v := range next {
		merged[k] = v
	}
	return merged
}

func mergeAuthJSON(authPath string, next map[string]any) map[string]any {
	raw, _ := os.ReadFile(authPath)
	return mergeAuthJSONFromRaw(raw, next)
}

func (p *Plugin) mergeActiveAuthJSON(authPath string, next map[string]any) map[string]any {
	if raw, err := p.readLocalAuthRaw(); err == nil && len(raw) > 0 {
		return mergeAuthJSONFromRaw(raw, next)
	}
	return mergeAuthJSON(authPath, next)
}

func (p *Plugin) discoverClientIDFromInstalledBinaries(ctx context.Context) string {
	var cands []string
	if runtime.GOOS == "windows" && p.svc.Host != nil && p.svc.Host.AppDataDir() != "" {
		cands = append(cands,
			filepath.Join(p.svc.Host.AppDataDir(), "npm", "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "bin", "codex.exe"),
			filepath.Join(p.svc.Host.AppDataDir(), "npm", "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-arm64", "vendor", "aarch64-pc-windows-msvc", "bin", "codex.exe"),
		)
	}
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		var customPaths map[string]string
		if p.svc.Store != nil {
			customPaths = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
		}
		if tgt := p.ResolveExecutable(customPaths); tgt.ExePath != "" {
			cands = append(cands, tgt.ExePath)
			dir := filepath.Dir(tgt.ExePath)
			cands = append(cands,
				filepath.Join(dir, "resources", "app.asar"),
				filepath.Join(dir, "resources", "codex.exe"),
				filepath.Join(dir, "resources", "codex"),
			)
			if strings.HasSuffix(strings.ToLower(tgt.ExePath), ".app") {
				cands = append(cands,
					filepath.Join(tgt.ExePath, "Contents", "Resources", "codex"),
					filepath.Join(tgt.ExePath, "Contents", "Resources", "app.asar"),
				)
			}
		}
		if runtime.GOOS != "windows" {
			cands = append(cands, "/opt/homebrew/bin/codex", "/usr/local/bin/codex", "/usr/bin/codex")
		}
	}
	for _, bp := range cands {
		if hostenv.FileExistsRegular(bp) {
			if cid := scanClientIDInBinary(bp); cid != "" {
				return cid
			}
		}
	}
	return ""
}

func rawMatchesAccount(raw []byte, acc spi.StoredAccount, pl Payload, creds Credentials) bool {
	var af authFile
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
	if pl.AccountID != "" && localAccID != "" && strings.EqualFold(pl.AccountID, localAccID) {
		return true
	}
	return acc.Identity != "" && ident.Email != "" && strings.EqualFold(acc.Identity, ident.Email)
}

func (p *Plugin) syncActiveLocalBeforeSwitch(ctx context.Context) {
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return
	}
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return
	}
	for _, a := range accs {
		pl := decodePayload(a)
		if pl.AuthMode == "apikey" {
			continue
		}
		if rawMatchesAccount(raw, a, pl, p.openCredentials(a)) {
			_, _ = p.syncAccountFromLocalAuthority(ctx, a)
			return
		}
	}
}

func (p *Plugin) syncAccountFromLocalAuthority(ctx context.Context, acc spi.StoredAccount) (spi.StoredAccount, bool) {
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return acc, false
	}
	var af authFile
	if json.Unmarshal(raw, &af) != nil || af.Tokens == nil || strings.TrimSpace(af.Tokens.AccessToken) == "" {
		return acc, false
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if !rawMatchesAccount(raw, acc, pl, creds) {
		return acc, false
	}
	localAcc := strings.TrimSpace(af.Tokens.AccessToken)
	localRef := strings.TrimSpace(af.Tokens.RefreshToken)
	localID := strings.TrimSpace(af.Tokens.IDToken)
	if !shouldAdoptLocalSnapshot(localAcc, localRef, hostenv.ParseTimestampMs(af.LastRefresh)/1000, creds.AccessToken, creds.RefreshToken, pl.TokenUpdatedAt) {
		return acc, false
	}
	creds.AccessToken = localAcc
	if localRef != "" {
		creds.RefreshToken = localRef
	}
	if localID != "" {
		creds.IDToken = localID
	}
	pl.TokenGeneration++
	pl.TokenUpdatedAt = time.Now().Unix()
	sealed := p.sealCredentials(creds)
	updated, err := p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
		RequiresReauth: hostenv.BoolPtr(false), ReauthReason: hostenv.StrPtr(""),
	})
	if err != nil {
		return acc, false
	}
	return updated, true
}

func shouldAdoptLocalSnapshot(localAcc, localRef string, localLastRef int64, curAcc, curRef string, curUpd int64) bool {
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
	if isJWTExpired(localAcc) && !isJWTExpired(curAcc) {
		return false
	}
	if localLastRef > 0 && curUpd > 0 {
		return localLastRef > curUpd
	}
	return localLastRef > 0 && curUpd == 0
}
