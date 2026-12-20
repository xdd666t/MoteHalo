package i18n

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

// Locale 表示应用支持的界面与输出语言标识。
type Locale string

const (
	LocaleZhCN    Locale = "zh-CN"
	LocaleEnUS    Locale = "en-US"
	DefaultLocale Locale = LocaleZhCN
)

// Vars 为命名占位符参数表（对应模板中的 {name}）。
type Vars map[string]any

// Registry 存储按语言隔离的键值词典，支持并发读写与测试隔离。
type Registry struct {
	mu       sync.RWMutex
	catalogs map[Locale]map[string]string
	nsKeys   map[string]map[string]bool
}

// NewRegistry 创建一个独立的空词典注册表。
func NewRegistry() *Registry {
	return &Registry{
		catalogs: map[Locale]map[string]string{
			LocaleZhCN: {},
			LocaleEnUS: {},
		},
		nsKeys: map[string]map[string]bool{},
	}
}

var (
	defaultRegistry   = NewRegistry()
	currentLocale     atomic.Value
	listenerMu        sync.RWMutex
	nextListenerID    uint64
	localeListeners   = map[uint64]func(Locale){}
)

func init() {
	currentLocale.Store(DefaultLocale)
}

// NormalizeLocale 将任意输入语言标识归一化为 zh-CN 或 en-US（默认回退 zh-CN）。
func NormalizeLocale(raw string) Locale {
	if loc, ok := ParseLocale(raw); ok {
		return loc
	}
	return DefaultLocale
}

// ParseLocale 严格解析语言标识，无法识别时返回 ok=false。
func ParseLocale(raw string) (Locale, bool) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	clean = strings.ReplaceAll(clean, "_", "-")
	if clean == "" {
		return DefaultLocale, false
	}
	if clean == "en" || strings.HasPrefix(clean, "en-") {
		return LocaleEnUS, true
	}
	if clean == "zh" || strings.HasPrefix(clean, "zh-") {
		return LocaleZhCN, true
	}
	return DefaultLocale, false
}

// SupportedLocales 返回当前支持的语言列表（固定顺序）。
func SupportedLocales() []Locale {
	return []Locale{LocaleZhCN, LocaleEnUS}
}

// CurrentLocale 返回当前进程全局激活语言（并发安全）。
func CurrentLocale() Locale {
	if v := currentLocale.Load(); v != nil {
		if loc, ok := v.(Locale); ok && (loc == LocaleZhCN || loc == LocaleEnUS) {
			return loc
		}
	}
	return DefaultLocale
}

// SetLocale 更新全局激活语言；若语言实际发生变化则在锁外广播所有监听器并返回 true。
func SetLocale(loc Locale) bool {
	next := NormalizeLocale(string(loc))
	prev := CurrentLocale()
	if prev == next {
		return false
	}
	currentLocale.Store(next)

	listenerMu.RLock()
	fns := make([]func(Locale), 0, len(localeListeners))
	for _, fn := range localeListeners {
		fns = append(fns, fn)
	}
	listenerMu.RUnlock()

	for _, fn := range fns {
		if fn != nil {
			fn(next)
		}
	}
	return true
}

// OnLocaleChanged 注册语言变更回调并返回注销函数。
func OnLocaleChanged(fn func(Locale)) func() {
	if fn == nil {
		return func() {}
	}
	listenerMu.Lock()
	nextListenerID++
	id := nextListenerID
	localeListeners[id] = fn
	listenerMu.Unlock()
	return func() {
		listenerMu.Lock()
		delete(localeListeners, id)
		listenerMu.Unlock()
	}
}

// RegisterMap 向默认全局注册表写入指定命名空间的语言条目。
func RegisterMap(ns string, loc Locale, entries map[string]string) {
	defaultRegistry.RegisterMap(ns, loc, entries)
}

// RegisterMap 写入指定命名空间的语言条目；ns 非空时自动添加 "<ns>." 前缀。
func (r *Registry) RegisterMap(ns string, loc Locale, entries map[string]string) {
	if len(entries) == 0 {
		return
	}
	target := NormalizeLocale(string(loc))
	prefix := strings.Trim(strings.TrimSpace(ns), ".")

	r.mu.Lock()
	defer r.mu.Unlock()
	cat := r.catalogs[target]
	if cat == nil {
		cat = map[string]string{}
		r.catalogs[target] = cat
	}
	nsKey := prefix
	if nsKey == "" {
		nsKey = "_root"
	}
	set := r.nsKeys[nsKey]
	if set == nil {
		set = map[string]bool{}
		r.nsKeys[nsKey] = set
	}
	for k, v := range entries {
		fullKey := k
		if prefix != "" {
			fullKey = prefix + "." + k
		}
		cat[fullKey] = v
		set[fullKey] = true
	}
}

// RegisterJSON 解析嵌套或扁平 JSON 词典并注册到全局默认注册表。
func RegisterJSON(ns string, loc Locale, data []byte) error {
	return defaultRegistry.RegisterJSON(ns, loc, data)
}

// RegisterJSON 解析嵌套或扁平 JSON 词典并注册到当前注册表。
func (r *Registry) RegisterJSON(ns string, loc Locale, data []byte) error {
	entries, err := flattenJSONCatalog(data)
	if err != nil {
		return fmt.Errorf("i18n register %s (%s): %w", ns, loc, err)
	}
	r.RegisterMap(ns, loc, entries)
	return nil
}

// MustRegisterJSON 在包 init 阶段注册内嵌 JSON 词典，解析失败立即 panic 暴露构建期错误。
func MustRegisterJSON(ns string, loc Locale, data []byte) {
	if err := RegisterJSON(ns, loc, data); err != nil {
		panic(err)
	}
}

// T 使用当前全局激活语言翻译指定键。
func T(key string, args ...any) string {
	return defaultRegistry.TF(CurrentLocale(), key, args...)
}

// TF 使用显式指定语言翻译指定键（适用于 CLI 参数、离线 HTML 导出与单元测试）。
func TF(loc Locale, key string, args ...any) string {
	return defaultRegistry.TF(loc, key, args...)
}

// TF 查询指定语言条目；缺失时自动回退 zh-CN，仍缺失时返回原 key。
func (r *Registry) TF(loc Locale, key string, args ...any) string {
	target := NormalizeLocale(string(loc))
	r.mu.RLock()
	tpl, ok := r.catalogs[target][key]
	if !ok && target != DefaultLocale {
		tpl, ok = r.catalogs[DefaultLocale][key]
	}
	r.mu.RUnlock()
	if !ok {
		return key
	}
	return formatTemplate(tpl, args...)
}

// HasKey 判断默认注册表中指定语言是否精确存在该键（不回退）。
func HasKey(loc Locale, key string) bool {
	return defaultRegistry.HasKey(loc, key)
}

// HasKey 判断当前注册表中指定语言是否精确存在该键（不回退）。
func (r *Registry) HasKey(loc Locale, key string) bool {
	target := NormalizeLocale(string(loc))
	r.mu.RLock()
	_, ok := r.catalogs[target][key]
	r.mu.RUnlock()
	return ok
}

// AuditParity 检查默认注册表所有命名空间的中英 key 集合与占位符一致性。
func AuditParity() []ParityIssue {
	return defaultRegistry.AuditParity()
}

// JoinSemi 按当前语言使用分号分隔连接文本列表（zh-CN: "；"，en-US: "; "）。
func JoinSemi(items []string) string {
	if CurrentLocale() == LocaleEnUS {
		return strings.Join(items, "; ")
	}
	return strings.Join(items, "；") // @i18n-ignore: core/i18n localized separator definition
}

// JoinList 按当前语言使用列举分隔符连接文本列表（zh-CN: "、"，en-US: ", "）。
func JoinList(items []string) string {
	if CurrentLocale() == LocaleEnUS {
		return strings.Join(items, ", ")
	}
	return strings.Join(items, "、") // @i18n-ignore: core/i18n localized separator definition
}

// WrapParens 按当前语言为补充说明文本加上括号（zh-CN: "（...）"，en-US: " (...)"）。
func WrapParens(s string) string {
	if CurrentLocale() == LocaleEnUS {
		return " (" + s + ")"
	}
	return "（" + s + "）" // @i18n-ignore: core/i18n localized parenthesis wrapper
}

func formatTemplate(tpl string, args ...any) string {
	if len(args) == 0 {
		return tpl
	}
	if len(args) == 1 {
		if vars, ok := args[0].(Vars); ok {
			return substituteVars(tpl, vars)
		}
		if vars, ok := args[0].(map[string]any); ok {
			return substituteVars(tpl, Vars(vars))
		}
		if vars, ok := args[0].(map[string]string); ok {
			conv := make(Vars, len(vars))
			for k, v := range vars {
				conv[k] = v
			}
			return substituteVars(tpl, conv)
		}
	}
	return fmt.Sprintf(tpl, args...)
}

func substituteVars(tpl string, vars Vars) string {
	if len(vars) == 0 || !strings.Contains(tpl, "{") {
		return tpl
	}
	out := tpl
	for k, v := range vars {
		token := "{" + k + "}"
		if strings.Contains(out, token) {
			out = strings.ReplaceAll(out, token, fmt.Sprint(v))
		}
	}
	return out
}
