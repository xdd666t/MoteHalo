package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	ExtSecretKey             = "Tencent-Cloud.coding-copilot.new.accessToken"
	ExtPayloadID             = "Tencent-Cloud.coding-copilot"
	JetBrainsPluginDirPrefix = "coding-copilot"
	JetBrainsSecretRelPath   = "options/secret-storage.xml"
)

var jetbrainsProductPrefixes = []string{"IntelliJIdea", "IdeaIC", "PyCharm", "PyCharmCE"}

type JetBrainsTarget struct {
	Name            string `json:"name"`
	ConfigDir       string `json:"configDir"`
	PluginInstalled bool   `json:"pluginInstalled"`
}

type LinkageStatus struct {
	CLIAvailable     bool              `json:"cliAvailable"`
	CLIBinaryPath    string            `json:"cliBinaryPath,omitempty"`
	CLIAuthPath      string            `json:"cliAuthPath"`
	CLIAuthExists    bool              `json:"cliAuthExists"`
	VSCodeDetected   bool              `json:"vscodeDetected"`
	VSCodeDBPath     string            `json:"vscodeDbPath,omitempty"`
	JetBrainsTargets []JetBrainsTarget `json:"jetbrainsTargets"`
}

type XMLSecretEntry struct {
	Key   string
	Value string
}

// BuildExtSessionJSON 构造 VS Code 与 JetBrains CodeBuddy 扩展共用会话 JSON（merge 保留扩展私有键）。
func BuildExtSessionJSON(in AccountAuthInput, existingRaw string) string {
	root := map[string]any{}
	if strings.TrimSpace(existingRaw) != "" {
		var parsed map[string]any
		if json.Unmarshal([]byte(existingRaw), &parsed) == nil && parsed != nil {
			root = parsed
		}
	}
	authMap := map[string]any{}
	if prevAuth, ok := root["auth"].(map[string]any); ok && prevAuth != nil {
		for k, v := range prevAuth {
			authMap[k] = v
		}
	}
	domain := spi.NonEmptyOr(strings.TrimSpace(in.Domain), DefaultDomainForPartition(in.Partition))
	tokenType := spi.NonEmptyOr(strings.TrimSpace(in.TokenType), "Bearer")
	nowMs := time.Now().UnixMilli()
	combined := in.AccessToken
	if in.UID != "" {
		combined = in.UID + "+" + in.AccessToken
	}
	accountObj := BuildUnifiedAccountObj(in)
	authMap["accessToken"] = in.AccessToken
	authMap["refreshToken"] = in.RefreshToken
	authMap["tokenType"] = tokenType
	authMap["domain"] = domain
	authMap["expiresAt"] = in.ExpiresAt
	authMap["expiresIn"] = RemainingSecs(in.ExpiresAt, nowMs)
	authMap["refreshExpiresIn"] = int64(0)
	setDefaultField(authMap, "refreshExpiresAt", int64(0))
	authMap["lastRefreshTime"] = nowMs

	root["id"] = ExtPayloadID
	root["token"] = in.AccessToken
	root["refreshToken"] = in.RefreshToken
	root["expiresAt"] = in.ExpiresAt
	root["domain"] = domain
	root["accessToken"] = combined
	root["converted"] = true
	root["account"] = accountObj
	root["auth"] = authMap
	root["accounts"] = []any{accountObj}

	b, _ := json.Marshal(root)
	return string(b)
}

func IsSupportedJetBrainsConfigDirName(name string) bool {
	for _, prefix := range jetbrainsProductPrefixes {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		suffix := strings.TrimPrefix(name, prefix)
		if suffix != "" && isVersionSuffix(suffix) {
			return true
		}
	}
	return false
}

func isVersionSuffix(suffix string) bool {
	for i := 0; i < len(suffix); i++ {
		ch := suffix[i]
		if !((ch >= '0' && ch <= '9') || ch == '.') {
			return false
		}
	}
	return true
}

func isPathWithin(baseCanon, childCanon string) bool {
	rel, err := filepath.Rel(baseCanon, childCanon)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func hasJetBrainsCodeBuddyPlugin(pluginsDir string) bool {
	pluginsCanon, err := filepath.EvalSymlinks(pluginsDir)
	if err != nil {
		return false
	}
	entries, err := os.ReadDir(pluginsCanon)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), JetBrainsPluginDirPrefix) {
			continue
		}
		full := filepath.Join(pluginsCanon, entry.Name())
		canon, cErr := filepath.EvalSymlinks(full)
		if cErr != nil || !isPathWithin(pluginsCanon, canon) {
			continue
		}
		if info, sErr := os.Stat(canon); sErr == nil && info.IsDir() {
			return true
		}
	}
	return false
}

func ListJetBrainsTargetsIn(configRoot, linuxPluginRoot string) []JetBrainsTarget {
	if strings.TrimSpace(configRoot) == "" {
		return []JetBrainsTarget{}
	}
	rootCanon, err := filepath.EvalSymlinks(configRoot)
	if err != nil {
		return []JetBrainsTarget{}
	}
	entries, err := os.ReadDir(rootCanon)
	if err != nil {
		return []JetBrainsTarget{}
	}
	targets := make([]JetBrainsTarget, 0, len(entries))
	for _, entry := range entries {
		full := filepath.Join(rootCanon, entry.Name())
		info, sErr := os.Stat(full)
		if sErr != nil || !info.IsDir() {
			continue
		}
		canon, cErr := filepath.EvalSymlinks(full)
		if cErr != nil || !isPathWithin(rootCanon, canon) {
			continue
		}
		name := filepath.Base(canon)
		if !IsSupportedJetBrainsConfigDirName(name) {
			continue
		}
		installed := hasJetBrainsCodeBuddyPlugin(filepath.Join(canon, "plugins"))
		if !installed && linuxPluginRoot != "" {
			installed = hasJetBrainsCodeBuddyPlugin(filepath.Join(linuxPluginRoot, name))
		}
		targets = append(targets, JetBrainsTarget{Name: name, ConfigDir: canon, PluginInstalled: installed})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Name < targets[j].Name })
	return targets
}

func xmlEscapeAttr(val string) string {
	var b strings.Builder
	b.Grow(len(val) + 16)
	for _, r := range val {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		case '\n':
			b.WriteString("&#10;")
		case '\r':
			b.WriteString("&#13;")
		case '\t':
			b.WriteString("&#9;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func xmlUnescapeAttr(val string) string {
	if !strings.ContainsRune(val, '&') {
		return val
	}
	var b strings.Builder
	b.Grow(len(val))
	for i := 0; i < len(val); {
		if val[i] != '&' {
			b.WriteByte(val[i])
			i++
			continue
		}
		limit := min(i+12, len(val))
		semi := strings.IndexByte(val[i+1:limit], ';')
		if semi < 0 {
			b.WriteByte('&')
			i++
			continue
		}
		if decoded, ok := decodeXMLEntity(val[i+1 : i+1+semi]); ok {
			b.WriteRune(decoded)
			i += semi + 2
		} else {
			b.WriteByte('&')
			i++
		}
	}
	return b.String()
}

func decodeXMLEntity(entity string) (rune, bool) {
	switch entity {
	case "amp":
		return '&', true
	case "lt":
		return '<', true
	case "gt":
		return '>', true
	case "quot":
		return '"', true
	case "apos":
		return '\'', true
	}
	if strings.HasPrefix(entity, "#x") || strings.HasPrefix(entity, "#X") {
		n, err := strconv.ParseUint(entity[2:], 16, 32)
		if err == nil && n > 0 {
			return rune(n), true
		}
		return 0, false
	}
	if strings.HasPrefix(entity, "#") {
		n, err := strconv.ParseUint(entity[1:], 10, 32)
		if err == nil && n > 0 {
			return rune(n), true
		}
	}
	return 0, false
}

func extractEntryAttr(fragment, attr string) (string, bool) {
	needle := " " + attr + `="`
	idx := strings.Index(fragment, needle)
	if idx < 0 {
		return "", false
	}
	rest := fragment[idx+len(needle):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return "", false
	}
	return xmlUnescapeAttr(rest[:end]), true
}

func ParseJetBrainsSecretEntries(content string) []XMLSecretEntry {
	var entries []XMLSecretEntry
	rest := content
	for {
		pos := strings.Index(rest, "<Entry ")
		if pos < 0 {
			break
		}
		rest = rest[pos:]
		end := strings.Index(rest, "/>")
		if end < 0 {
			break
		}
		frag := rest[:end+2]
		if k, okK := extractEntryAttr(frag, "key"); okK {
			if v, okV := extractEntryAttr(frag, "value"); okV {
				entries = append(entries, XMLSecretEntry{Key: k, Value: v})
			}
		}
		rest = rest[end+2:]
	}
	return entries
}

func SerializeJetBrainsSecretEntries(entries []XMLSecretEntry) string {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<application>\n  <component name=\"SecretStorage\">\n    <Scores>\n")
	for _, e := range entries {
		b.WriteString("      <Entry key=\"")
		b.WriteString(xmlEscapeAttr(e.Key))
		b.WriteString("\" value=\"")
		b.WriteString(xmlEscapeAttr(e.Value))
		b.WriteString("\" />\n")
	}
	b.WriteString("    </Scores>\n  </component>\n</application>\n")
	return b.String()
}

func ReadJetBrainsSecret(configDir string) (string, bool, error) {
	secretPath := filepath.Join(configDir, filepath.FromSlash(JetBrainsSecretRelPath))
	raw, err := os.ReadFile(secretPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	for _, e := range ParseJetBrainsSecretEntries(string(raw)) {
		if e.Key == ExtSecretKey {
			return e.Value, true, nil
		}
	}
	return "", false, nil
}

func WriteJetBrainsSecret(configDir, value string) (string, error) {
	configCanon, err := filepath.EvalSymlinks(configDir)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("codebuddy.resolveJetBrainsConfigFailed", configDir), err)
	}
	secretPath := filepath.Join(configCanon, filepath.FromSlash(JetBrainsSecretRelPath))
	parentDir := filepath.Dir(secretPath)
	if _, sErr := os.Stat(parentDir); sErr == nil {
		parentCanon, cErr := filepath.EvalSymlinks(parentDir)
		if cErr != nil || !isPathWithin(configCanon, parentCanon) {
			return "", errors.New(i18n.T("codebuddy.jetbrainsSymlinkEscape", parentDir))
		}
	}

	var entries []XMLSecretEntry
	if raw, rErr := os.ReadFile(secretPath); rErr == nil {
		content := string(raw)
		parsed := ParseJetBrainsSecretEntries(content)
		declared := strings.Count(content, "<Entry ")
		if len(parsed) != declared {
			return "", errors.New(i18n.T("codebuddy.jetbrainsEntryCountMismatch", declared, len(parsed)))
		}
		entries = parsed
	} else if !errors.Is(rErr, os.ErrNotExist) {
		return "", fmt.Errorf("%s: %w", i18n.T("codebuddy.readJetBrainsSecretFailed"), rErr)
	}

	replaced := false
	for i := range entries {
		if entries[i].Key == ExtSecretKey {
			entries[i].Value = value
			replaced = true
			break
		}
	}
	if !replaced {
		entries = append(entries, XMLSecretEntry{Key: ExtSecretKey, Value: value})
	}
	if err := persistence.AtomicWriteFile(secretPath, []byte(SerializeJetBrainsSecretEntries(entries)), 0o600); err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("codebuddy.writeJetBrainsSecretFailed"), err)
	}
	return secretPath, nil
}
