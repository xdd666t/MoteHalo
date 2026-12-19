package proto

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"motehalo/backend/internal/core/persistence"
)

const (
	DefaultModelProviderID = "openai"
	MoteHaloCustomProviderID   = "motehalo_custom"
	MoteHaloCustomProviderName = "MoteHalo Custom API"
)

type tomlSection struct {
	header string
	path   string
	lines  []string
}

type tomlDoc struct {
	crlf     bool
	sections []tomlSection
}

func parseTOMLDoc(text string) *tomlDoc {
	crlf := strings.Contains(text, "\r\n")
	rawLines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}
	doc := &tomlDoc{crlf: crlf, sections: []tomlSection{{}}}
	cur, inMultiline := 0, ""
	for _, line := range rawLines {
		if inMultiline != "" {
			doc.sections[cur].lines = append(doc.sections[cur].lines, line)
			inMultiline = advanceTOMLMultilineState(line, inMultiline)
			continue
		}
		if path, ok := parseTOMLTableHeader(line); ok {
			doc.sections = append(doc.sections, tomlSection{header: line, path: path})
			cur = len(doc.sections) - 1
			continue
		}
		doc.sections[cur].lines = append(doc.sections[cur].lines, line)
		inMultiline = advanceTOMLMultilineState(line, "")
	}
	return doc
}

func (d *tomlDoc) render() string {
	out := trimTrailingBlankLines(d.sections[0].lines)
	for i := 1; i < len(d.sections); i++ {
		if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
			out = append(out, "")
		}
		out = append(out, d.sections[i].header)
		out = append(out, trimTrailingBlankLines(d.sections[i].lines)...)
	}
	if len(out) == 0 {
		return ""
	}
	sep := "\n"
	if d.crlf {
		sep = "\r\n"
	}
	return strings.Join(out, sep) + sep
}

func trimTrailingBlankLines(lines []string) []string {
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return append([]string(nil), lines[:end]...)
}

func indexTOMLUnquoted(s string, target byte) int {
	inSingle, inDouble, escaped := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inDouble {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if c == '\'' {
				inSingle = false
			}
			continue
		}
		if c == target {
			return i
		}
		switch c {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		}
	}
	return -1
}

func stripTOMLComment(line string) string {
	if idx := indexTOMLUnquoted(line, '#'); idx >= 0 {
		return strings.TrimSpace(line[:idx])
	}
	return strings.TrimSpace(line)
}

func advanceTOMLMultilineState(line, current string) string {
	for i := 0; i < len(line); {
		if current != "" {
			if current == `"""` && line[i] == '\\' && i+1 < len(line) {
				i += 2
				continue
			}
			if strings.HasPrefix(line[i:], current) {
				current = ""
				i += 3
				continue
			}
			i++
			continue
		}
		c := line[i]
		if c == '#' {
			break
		}
		if strings.HasPrefix(line[i:], `"""`) || strings.HasPrefix(line[i:], `'''`) {
			current = line[i : i+3]
			i += 3
			continue
		}
		if c == '"' {
			i = skipTOMLDoubleQuoted(line, i+1)
			continue
		}
		if c == '\'' {
			i = skipTOMLSingleQuoted(line, i+1)
			continue
		}
		i++
	}
	return current
}

func skipTOMLDoubleQuoted(line string, i int) int {
	for i < len(line) {
		if line[i] == '\\' && i+1 < len(line) {
			i += 2
			continue
		}
		if line[i] == '"' {
			return i + 1
		}
		i++
	}
	return i
}

func skipTOMLSingleQuoted(line string, i int) int {
	for i < len(line) && line[i] != '\'' {
		i++
	}
	if i < len(line) {
		i++
	}
	return i
}

func parseTOMLTableHeader(line string) (string, bool) {
	clean := stripTOMLComment(line)
	if len(clean) < 3 || clean[0] != '[' || clean[len(clean)-1] != ']' {
		return "", false
	}
	if strings.HasPrefix(clean, "[[") && strings.HasSuffix(clean, "]]") {
		if inner := strings.TrimSpace(clean[2 : len(clean)-2]); inner != "" {
			return "[[" + inner + "]]", true
		}
		return "", false
	}
	inner := strings.TrimSpace(clean[1 : len(clean)-1])
	return inner, inner != ""
}

func splitTOMLTablePath(path string) []string {
	var parts []string
	var cur strings.Builder
	inSingle, inDouble, escaped := false, false, false
	for i := 0; i < len(path); i++ {
		c := path[i]
		if inDouble {
			if escaped {
				cur.WriteByte(c)
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inDouble = false
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if inSingle {
			if c == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		switch c {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '.':
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		parts = append(parts, s)
	}
	return parts
}

func parseTOMLKeyValue(line string) (key, rawVal string, ok bool) {
	clean := stripTOMLComment(line)
	eqIdx := indexTOMLUnquoted(clean, '=')
	if eqIdx <= 0 {
		return "", "", false
	}
	key = strings.Trim(strings.TrimSpace(clean[:eqIdx]), `"'`)
	if key == "" {
		return "", "", false
	}
	return key, strings.TrimSpace(clean[eqIdx+1:]), true
}

func parseTOMLStringValue(rawVal string) (string, bool) {
	rawVal = strings.TrimSpace(rawVal)
	if len(rawVal) >= 2 && rawVal[0] == '"' && rawVal[len(rawVal)-1] == '"' {
		if u, err := strconv.Unquote(rawVal); err == nil {
			return u, true
		}
		return rawVal[1 : len(rawVal)-1], true
	}
	if len(rawVal) >= 2 && rawVal[0] == '\'' && rawVal[len(rawVal)-1] == '\'' {
		return rawVal[1 : len(rawVal)-1], true
	}
	return "", false
}

func (s *tomlSection) getString(targetKey string) (string, bool) {
	inMultiline := ""
	for _, line := range s.lines {
		if inMultiline != "" {
			inMultiline = advanceTOMLMultilineState(line, inMultiline)
			continue
		}
		if k, rv, ok := parseTOMLKeyValue(line); ok && strings.EqualFold(k, targetKey) {
			if val, okStr := parseTOMLStringValue(rv); okStr {
				return val, true
			}
		}
		inMultiline = advanceTOMLMultilineState(line, "")
	}
	return "", false
}

func (s *tomlSection) setString(targetKey, val string) bool {
	formatted := fmt.Sprintf("%s = %q", targetKey, val)
	inMultiline, replaced, changed := "", false, false
	out := make([]string, 0, len(s.lines)+1)
	for _, line := range s.lines {
		if inMultiline != "" {
			out = append(out, line)
			inMultiline = advanceTOMLMultilineState(line, inMultiline)
			continue
		}
		if k, _, ok := parseTOMLKeyValue(line); ok && strings.EqualFold(k, targetKey) {
			if !replaced {
				if strings.TrimSpace(line) != formatted {
					changed = true
				}
				out = append(out, formatted)
				replaced = true
			} else {
				changed = true
			}
			inMultiline = advanceTOMLMultilineState(line, "")
			continue
		}
		out = append(out, line)
		inMultiline = advanceTOMLMultilineState(line, "")
	}
	if !replaced {
		changed = true
		insertAt := len(out)
		for insertAt > 0 && strings.TrimSpace(out[insertAt-1]) == "" {
			insertAt--
		}
		next := make([]string, 0, len(out)+1)
		next = append(next, out[:insertAt]...)
		next = append(next, formatted)
		next = append(next, out[insertAt:]...)
		out = next
	}
	s.lines = out
	return changed
}

func (s *tomlSection) deleteKey(targetKey string) bool {
	inMultiline, removed := "", false
	out := make([]string, 0, len(s.lines))
	for _, line := range s.lines {
		if inMultiline != "" {
			out = append(out, line)
			inMultiline = advanceTOMLMultilineState(line, inMultiline)
			continue
		}
		if k, _, ok := parseTOMLKeyValue(line); ok && strings.EqualFold(k, targetKey) {
			removed = true
			inMultiline = advanceTOMLMultilineState(line, "")
			continue
		}
		out = append(out, line)
		inMultiline = advanceTOMLMultilineState(line, "")
	}
	s.lines = out
	return removed
}

func isAnyProviderSection(path string) bool {
	parts := splitTOMLTablePath(path)
	return len(parts) >= 1 && strings.EqualFold(parts[0], "model_providers")
}

func isExactProviderSection(path, providerID string) bool {
	parts := splitTOMLTablePath(path)
	return len(parts) == 2 && strings.EqualFold(parts[0], "model_providers") && strings.EqualFold(parts[1], providerID)
}

func isProjectsSection(path string) bool {
	parts := splitTOMLTablePath(path)
	return len(parts) >= 1 && strings.EqualFold(parts[0], "projects")
}

func isOfficialOpenAIURL(u string) bool {
	low := strings.ToLower(strings.TrimSpace(u))
	return low == "" || strings.Contains(low, "api.openai.com") || strings.Contains(low, "chatgpt.com")
}

func sectionsEqualLines(a, b []string) bool {
	ta, tb := trimTrailingBlankLines(a), trimTrailingBlankLines(b)
	if len(ta) != len(tb) {
		return false
	}
	for i := range ta {
		if strings.TrimSpace(ta[i]) != strings.TrimSpace(tb[i]) {
			return false
		}
	}
	return true
}

func (d *tomlDoc) removeAllProviderSections() bool {
	removed := false
	kept := make([]tomlSection, 0, len(d.sections))
	kept = append(kept, d.sections[0])
	for i := 1; i < len(d.sections); i++ {
		if isAnyProviderSection(d.sections[i].path) {
			removed = true
			continue
		}
		kept = append(kept, d.sections[i])
	}
	d.sections = kept
	return removed
}

func (d *tomlDoc) upsertCustomProviderSection(name, baseURL, bearerToken string, requireAccount bool) bool {
	cleanName := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(name, "\r", " "), "\n", " "))
	if cleanName == "" {
		cleanName = MoteHaloCustomProviderName
	}
	lines := []string{
		fmt.Sprintf("name = %q", cleanName),
		fmt.Sprintf("base_url = %q", baseURL),
		`wire_api = "responses"`,
	}
	if tok := strings.TrimSpace(bearerToken); tok != "" {
		lines = append(lines, fmt.Sprintf("requires_openai_auth = %t", requireAccount), fmt.Sprintf("experimental_bearer_token = %q", tok))
	} else {
		lines = append(lines, "requires_openai_auth = true")
	}
	newSec := tomlSection{
		header: fmt.Sprintf("[model_providers.%s]", MoteHaloCustomProviderID),
		path:   "model_providers." + MoteHaloCustomProviderID,
		lines:  lines,
	}
	inserted, changed := false, false
	kept := make([]tomlSection, 0, len(d.sections)+1)
	kept = append(kept, d.sections[0])
	for i := 1; i < len(d.sections); i++ {
		if !isAnyProviderSection(d.sections[i].path) {
			kept = append(kept, d.sections[i])
			continue
		}
		if !inserted && isExactProviderSection(d.sections[i].path, MoteHaloCustomProviderID) {
			if strings.TrimSpace(d.sections[i].header) != newSec.header || !sectionsEqualLines(d.sections[i].lines, newSec.lines) {
				changed = true
			}
			kept = append(kept, newSec)
			inserted = true
		} else {
			changed = true
		}
	}
	if !inserted {
		kept = append(kept, newSec)
		changed = true
	}
	d.sections = kept
	return changed
}

func (d *tomlDoc) cleanLegacyBrokenBaseURLs() bool {
	changed := d.sections[0].deleteKey("base_url")
	for i := 1; i < len(d.sections); i++ {
		if isProjectsSection(d.sections[i].path) && d.sections[i].deleteKey("base_url") {
			changed = true
		}
	}
	return changed
}

// ReadActiveModelProvider 读取 config.toml 顶层生效的 model_provider；未配置或文件不存在时返回内置 "openai"。
func ReadActiveModelProvider(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return DefaultModelProviderID
	}
	doc := parseTOMLDoc(string(raw))
	if provider, ok := doc.sections[0].getString("model_provider"); ok {
		if trimmed := strings.TrimSpace(provider); trimmed != "" {
			return trimmed
		}
	}
	return DefaultModelProviderID
}

// ParseConfigTOML 按 TOML 节区准确读取当前激活的自定义 Base URL 与顶层默认模型。
func ParseConfigTOML(path string) (baseURL, model string) {
	baseURL, model, _ = ParseConfigTOMLProvider(path)
	return baseURL, model
}

// ParseConfigTOMLProvider 读取当前激活自定义 Provider 的 Base URL、默认模型及内联 Bearer Token。
func ParseConfigTOMLProvider(path string) (baseURL, model, bearerToken string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", ""
	}
	doc := parseTOMLDoc(string(raw))
	root := &doc.sections[0]
	if m, ok := root.getString("model"); ok {
		model = strings.TrimSpace(m)
	}
	provider, _ := root.getString("model_provider")
	if u, tok := resolveProviderEndpoint(doc, strings.TrimSpace(provider)); u != "" {
		return u, model, tok
	}
	if u, ok := root.getString("openai_base_url"); ok && strings.TrimSpace(u) != "" {
		return strings.TrimSpace(u), model, ""
	}
	if u, ok := root.getString("base_url"); ok && strings.TrimSpace(u) != "" {
		baseURL = strings.TrimSpace(u)
	}
	return baseURL, model, ""
}

func resolveProviderEndpoint(doc *tomlDoc, provider string) (string, string) {
	if provider != "" && !strings.EqualFold(provider, "openai") {
		for i := 1; i < len(doc.sections); i++ {
			if isExactProviderSection(doc.sections[i].path, provider) {
				if u, ok := doc.sections[i].getString("base_url"); ok && strings.TrimSpace(u) != "" {
					tok, _ := doc.sections[i].getString("experimental_bearer_token")
					return strings.TrimSpace(u), strings.TrimSpace(tok)
				}
			}
		}
		return "", ""
	}
	for i := 1; i < len(doc.sections); i++ {
		if isExactProviderSection(doc.sections[i].path, "openai") {
			if u, ok := doc.sections[i].getString("base_url"); ok && !isOfficialOpenAIURL(u) {
				tok, _ := doc.sections[i].getString("experimental_bearer_token")
				return strings.TrimSpace(u), strings.TrimSpace(tok)
			}
		}
	}
	return "", ""
}

// SyncConfigTOMLForSwitch 在切号时按目标账号类型自动增删自定义 API 配置。
func SyncConfigTOMLForSwitch(path string, pl Payload, accountLabel string) (bool, error) {
	return SyncConfigTOMLForSwitchWithBearer(path, pl, accountLabel, "")
}

// SyncConfigTOMLForSwitchWithBearer 支持双轨模式（OAuth 身份 + 自定义 Provider 内联 Bearer Token）。
func SyncConfigTOMLForSwitchWithBearer(path string, pl Payload, accountLabel, bearerToken string) (bool, error) {
	raw, readErr := os.ReadFile(path)
	existed := readErr == nil
	if readErr != nil && !os.IsNotExist(readErr) {
		return false, readErr
	}
	isAPIKey := strings.EqualFold(pl.AuthMode, "apikey")
	baseURL := strings.TrimSpace(pl.APIBaseURL)
	model := strings.TrimSpace(pl.APIModel)
	if !existed && (!isAPIKey || (baseURL == "" && model == "")) {
		return false, nil
	}

	origText := string(raw)
	doc := parseTOMLDoc(origText)
	root := &doc.sections[0]
	mutated := !existed

	if isAPIKey && baseURL != "" {
		mutated = root.setString("model_provider", MoteHaloCustomProviderID) || mutated
		if model != "" {
			mutated = root.setString("model", model) || mutated
		}
		mutated = root.deleteKey("openai_base_url") || mutated
		mutated = root.deleteKey("preferred_auth_method") || mutated
		mutated = doc.cleanLegacyBrokenBaseURLs() || mutated
		mutated = doc.upsertCustomProviderSection(accountLabel, baseURL, bearerToken, pl.PlanType == "PROXY") || mutated
	} else {
		mutated = clearNonCustomProviderConfig(doc, root, isAPIKey, model) || mutated
	}
	if !mutated {
		return false, nil
	}
	nextText := doc.render()
	if existed && nextText == origText {
		return false, nil
	}
	if err := persistence.AtomicWriteFile(path, []byte(nextText), 0o600); err != nil {
		return false, err
	}
	return true, nil
}

func clearNonCustomProviderConfig(doc *tomlDoc, root *tomlSection, isAPIKey bool, model string) bool {
	mutated := root.deleteKey("model_provider")
	mutated = root.deleteKey("openai_base_url") || mutated
	if pref, hasPref := root.getString("preferred_auth_method"); hasPref {
		prefLow := strings.ToLower(strings.TrimSpace(pref))
		if (!isAPIKey && prefLow == "apikey") || (isAPIKey && prefLow == "chatgpt") {
			mutated = root.deleteKey("preferred_auth_method") || mutated
		}
	}
	if isAPIKey && model != "" {
		mutated = root.setString("model", model) || mutated
	}
	mutated = doc.cleanLegacyBrokenBaseURLs() || mutated
	mutated = doc.removeAllProviderSections() || mutated
	return mutated
}
