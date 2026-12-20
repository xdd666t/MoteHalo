package i18n

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	namedPlaceholderRe = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)
	printfVerbRe       = regexp.MustCompile(`%(?:%|[-+#0]*\d*(?:\.\d+)?[bcdeEfFgGopqsStTvVxXw])`)
)

// ParityIssue 描述单个中英词典一致性问题。
type ParityIssue struct {
	Namespace string
	Key       string
	Kind      string // "missing_en" | "missing_zh" | "empty_zh" | "empty_en" | "placeholder_mismatch"
	Detail    string
}

func (p ParityIssue) String() string {
	if p.Detail == "" {
		return fmt.Sprintf("[%s] %s (%s)", p.Kind, p.Key, p.Namespace)
	}
	return fmt.Sprintf("[%s] %s (%s): %s", p.Kind, p.Key, p.Namespace, p.Detail)
}

func flattenJSONCatalog(data []byte) (map[string]string, error) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(root))
	if err := walkJSONObject("", root, out); err != nil {
		return nil, err
	}
	return out, nil
}

func walkJSONObject(prefix string, obj map[string]any, out map[string]string) error {
	for k, v := range obj {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch val := v.(type) {
		case string:
			out[key] = val
		case map[string]any:
			if err := walkJSONObject(key, val, out); err != nil {
				return err
			}
		default:
			return fmt.Errorf("key %q must be string or object, got %T", key, v)
		}
	}
	return nil
}

// AuditParity 检查注册表内所有已注册键在中英双语间的完整性与占位符一致性。
func (r *Registry) AuditParity() []ParityIssue {
	r.mu.RLock()
	zhCopy := make(map[string]string, len(r.catalogs[LocaleZhCN]))
	enCopy := make(map[string]string, len(r.catalogs[LocaleEnUS]))
	for k, v := range r.catalogs[LocaleZhCN] {
		zhCopy[k] = v
	}
	for k, v := range r.catalogs[LocaleEnUS] {
		enCopy[k] = v
	}
	keyToNS := make(map[string]string)
	for ns, keys := range r.nsKeys {
		for k := range keys {
			keyToNS[k] = ns
		}
	}
	r.mu.RUnlock()

	allKeys := collectUnionSortedKeys(zhCopy, enCopy)
	var issues []ParityIssue
	for _, k := range allKeys {
		ns := keyToNS[k]
		zhVal, hasZh := zhCopy[k]
		enVal, hasEn := enCopy[k]
		issues = append(issues, compareEntryParity(ns, k, zhVal, hasZh, enVal, hasEn)...)
	}
	return issues
}

// AuditNamespaceJSON 校验单个命名空间的中英 JSON 字节流一致性。
func AuditNamespaceJSON(ns string, zhData, enData []byte) ([]ParityIssue, error) {
	reg := NewRegistry()
	if err := reg.RegisterJSON(ns, LocaleZhCN, zhData); err != nil {
		return nil, err
	}
	if err := reg.RegisterJSON(ns, LocaleEnUS, enData); err != nil {
		return nil, err
	}
	return reg.AuditParity(), nil
}

func collectUnionSortedKeys(a, b map[string]string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	for k := range a {
		seen[k] = true
	}
	for k := range b {
		seen[k] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func compareEntryParity(ns, key, zhVal string, hasZh bool, enVal string, hasEn bool) []ParityIssue {
	if !hasZh {
		return []ParityIssue{{Namespace: ns, Key: key, Kind: "missing_zh"}}
	}
	if !hasEn {
		return []ParityIssue{{Namespace: ns, Key: key, Kind: "missing_en"}}
	}
	var issues []ParityIssue
	if strings.TrimSpace(zhVal) == "" {
		issues = append(issues, ParityIssue{Namespace: ns, Key: key, Kind: "empty_zh"})
	}
	if strings.TrimSpace(enVal) == "" {
		issues = append(issues, ParityIssue{Namespace: ns, Key: key, Kind: "empty_en"})
	}
	zhNamed := extractNamedPlaceholders(zhVal)
	enNamed := extractNamedPlaceholders(enVal)
	if strings.Join(zhNamed, ",") != strings.Join(enNamed, ",") {
		issues = append(issues, ParityIssue{
			Namespace: ns,
			Key:       key,
			Kind:      "placeholder_mismatch",
			Detail:    fmt.Sprintf("zh={%s} vs en={%s}", strings.Join(zhNamed, ","), strings.Join(enNamed, ",")),
		})
	}
	if len(zhNamed) == 0 && len(enNamed) == 0 {
		zhVerbs := extractPrintfVerbs(zhVal)
		enVerbs := extractPrintfVerbs(enVal)
		if strings.Join(zhVerbs, ",") != strings.Join(enVerbs, ",") {
			issues = append(issues, ParityIssue{
				Namespace: ns,
				Key:       key,
				Kind:      "placeholder_mismatch",
				Detail:    fmt.Sprintf("zh=%v vs en=%v", zhVerbs, enVerbs),
			})
		}
	}
	return issues
}

func extractNamedPlaceholders(tpl string) []string {
	matches := namedPlaceholderRe.FindAllStringSubmatch(tpl, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		name := m[1]
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func extractPrintfVerbs(tpl string) []string {
	raw := printfVerbRe.FindAllString(tpl, -1)
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, tok := range raw {
		if tok == "%%" {
			continue
		}
		out = append(out, tok)
	}
	sort.Strings(out)
	return out
}
