package feedparse

import (
	"net/url"
	"regexp"
	"strings"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/freebies/locales"
)

var (
	urlExtractRe  = regexp.MustCompile(`https?://[^\s"'` + "`" + `<>)\]}]+`)
	apiKeyTokenRe = regexp.MustCompile(`\b(?:sk-or-v1-[A-Za-z0-9_-]{16,}|sk-ant-[A-Za-z0-9_-]{16,}|sk-proj-[A-Za-z0-9_-]{16,}|sk-[A-Za-z0-9_-]{16,}|AIza[0-9A-Za-z_-]{20,}|gsk_[A-Za-z0-9_-]{16,}|csk-[A-Za-z0-9_-]{16,}|nvapi-[A-Za-z0-9_-]{16,}|hf_[A-Za-z0-9]{16,}|xai-[A-Za-z0-9_-]{16,}|fw_[A-Za-z0-9_-]{16,})\b`)
	envKeyLineRe  = regexp.MustCompile(`(?im)(?:OPENAI_API_KEY|ANTHROPIC_API_KEY|ANTHROPIC_AUTH_TOKEN|GEMINI_API_KEY|API_KEY|TOKEN)\s*[:=]\s*["']?([^\s"']+)["']?`)
	envURLlineRe  = regexp.MustCompile(`(?im)(?:OPENAI_BASE_URL|ANTHROPIC_BASE_URL|BASE_URL|API_BASE|ENDPOINT)\s*[:=]\s*["']?(https?://[^\s"']+)["']?`)
	envModelRe    = regexp.MustCompile(`(?im)(?:OPENAI_MODEL|ANTHROPIC_MODEL|MODEL)\s*[:=]\s*["']?([A-Za-z0-9._:/-]+)["']?`)
)

// VaultProviderHint 提供通用 sk- 缺少网站地址时的快捷平台胶囊选项。
type VaultProviderHint struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	BaseURL  string `json:"baseUrl"`
	APIStyle string `json:"apiStyle"`
}

// ParsedSmartVault 描述离线解析得到的免费 API Key 结构化字段。
type ParsedSmartVault struct {
	APIKey   string
	BaseURL  string
	Name     string
	Provider string
	APIStyle string
	Models   []string
}

type keyPrefixRule struct {
	Prefix   string
	Name     string
	Provider string
	BaseURL  string
	APIStyle string
}

var offlineKeyPrefixRules = []keyPrefixRule{
	{Prefix: "sk-or-v1-", Name: i18n.T("freebies.openrouterFreeTier"), Provider: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", APIStyle: "openai"},
	{Prefix: "sk-or-", Name: "OpenRouter", Provider: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", APIStyle: "openai"},
	{Prefix: "AIza", Name: "Google Gemini", Provider: "Google AI Studio", BaseURL: "https://generativelanguage.googleapis.com/v1beta", APIStyle: "gemini"},
	{Prefix: "gsk_", Name: i18n.T("freebies.groqFreeTier"), Provider: "Groq", BaseURL: "https://api.groq.com/openai/v1", APIStyle: "openai"},
	{Prefix: "sk-ant-", Name: "Anthropic", Provider: "Anthropic", BaseURL: "https://api.anthropic.com/v1", APIStyle: "anthropic"},
	{Prefix: "csk-", Name: i18n.T("freebies.cerebrasFreeTier"), Provider: "Cerebras", BaseURL: "https://api.cerebras.ai/v1", APIStyle: "openai"},
	{Prefix: "nvapi-", Name: "NVIDIA NIM", Provider: "NVIDIA NIM", BaseURL: "https://integrate.api.nvidia.com/v1", APIStyle: "openai"},
	{Prefix: "hf_", Name: "HuggingFace", Provider: "HuggingFace", BaseURL: "https://router.huggingface.co/v1", APIStyle: "openai"},
	{Prefix: "xai-", Name: "xAI", Provider: "xAI", BaseURL: "https://api.x.ai/v1", APIStyle: "openai"},
	{Prefix: "fw_", Name: "Fireworks AI", Provider: "Fireworks", BaseURL: "https://api.fireworks.ai/inference/v1", APIStyle: "openai"},
}

var CommonVaultProviderHints = []VaultProviderHint{
	{ID: "siliconflow", Name: "硅基流动", BaseURL: "https://api.siliconflow.cn/v1", APIStyle: "openai"}, // @i18n-ignore: Chinese API provider name
	{ID: "bailian", Name: "阿里云百炼", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", APIStyle: "openai"}, // @i18n-ignore: Chinese API provider name
	{ID: "modelscope", Name: "魔搭社区", BaseURL: "https://api-inference.modelscope.cn/v1", APIStyle: "openai"}, // @i18n-ignore: Chinese API provider name
	{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", APIStyle: "openai"},
	{ID: "zhipu", Name: "智谱 BigModel", BaseURL: "https://open.bigmodel.cn/api/paas/v4", APIStyle: "openai"}, // @i18n-ignore: Chinese API provider name
	{ID: "qiniu", Name: "七牛云 AI", BaseURL: "https://api.qnaigc.com/v1", APIStyle: "openai"}, // @i18n-ignore: Chinese API provider name
	{ID: "volc", Name: "火山方舟", BaseURL: "https://ark.cn-beijing.volces.com/api/v3", APIStyle: "openai"}, // @i18n-ignore: Chinese API provider name
	{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", APIStyle: "openai"},
}

// ParseSmartVaultInput 离线解析任意粘贴的 API Key、.env、curl 或 URL+Key 文本（绝不外发 Key）。
func ParseSmartVaultInput(raw string) ParsedSmartVault {
	text := strings.TrimSpace(raw)
	out := ParsedSmartVault{APIStyle: "openai"}
	if text == "" {
		return out
	}

	if m := envKeyLineRe.FindStringSubmatch(text); len(m) >= 2 {
		out.APIKey = strings.TrimSpace(m[1])
	}
	if out.APIKey == "" {
		if m := apiKeyTokenRe.FindString(text); m != "" {
			out.APIKey = strings.TrimSpace(m)
		}
	}
	if out.APIKey == "" && !strings.ContainsAny(text, " \t\r\n") && !strings.HasPrefix(strings.ToLower(text), "http") && len(text) >= 12 {
		out.APIKey = text
	}

	if m := envURLlineRe.FindStringSubmatch(text); len(m) >= 2 {
		out.BaseURL = NormalizeVaultBaseURL(m[1])
	}
	if out.BaseURL == "" {
		if m := urlExtractRe.FindString(text); m != "" {
			out.BaseURL = NormalizeVaultBaseURL(m)
		}
	}
	if m := envModelRe.FindStringSubmatch(text); len(m) >= 2 {
		out.Models = []string{strings.TrimSpace(m[1])}
	}

	if out.APIKey != "" {
		for _, rule := range offlineKeyPrefixRules {
			if strings.HasPrefix(out.APIKey, rule.Prefix) {
				out.APIStyle = rule.APIStyle
				out.BaseURL = firstNonEmpty(out.BaseURL, rule.BaseURL)
				out.Provider = firstNonEmpty(out.Provider, rule.Provider)
				out.Name = firstNonEmpty(out.Name, rule.Name)
				break
			}
		}
	}
	if out.BaseURL != "" {
		EnrichVaultMetaFromURL(&out)
	}
	return out
}

func NormalizeVaultBaseURL(raw string) string {
	s := strings.TrimSpace(strings.TrimRight(raw, ",.;\"'"))
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	parsed, err := url.Parse(s)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ""
	}
	path := strings.TrimRight(parsed.Path, "/")
	for _, suffix := range []string{"/chat/completions", "/completions", "/messages", "/models", "/embeddings"} {
		if strings.HasSuffix(strings.ToLower(path), suffix) {
			path = path[:len(path)-len(suffix)]
			break
		}
	}
	if path == "" {
		lowHost := strings.ToLower(parsed.Hostname())
		switch {
		case strings.Contains(lowHost, "openrouter.ai"):
			path = "/api/v1"
		case strings.Contains(lowHost, "dashscope.aliyuncs.com"):
			path = "/compatible-mode/v1"
		case strings.Contains(lowHost, "bigmodel.cn"):
			path = "/api/paas/v4"
		case strings.Contains(lowHost, "generativelanguage.googleapis.com"):
			path = "/v1beta"
		default:
			path = "/v1"
		}
	}
	return parsed.Scheme + "://" + parsed.Host + path
}

func EnrichVaultMetaFromURL(v *ParsedSmartVault) {
	low := strings.ToLower(v.BaseURL)
	switch {
	case strings.Contains(low, "openrouter.ai"):
		v.Provider = firstNonEmpty(v.Provider, "OpenRouter")
		v.Name = firstNonEmpty(v.Name, i18n.T("freebies.openrouterFreeTier"))
	case strings.Contains(low, "siliconflow"):
		v.Provider = firstNonEmpty(v.Provider, "硅基流动") // @i18n-ignore: Chinese API provider name
		v.Name = firstNonEmpty(v.Name, "硅基流动") // @i18n-ignore: Chinese API provider name
	case strings.Contains(low, "dashscope.aliyuncs.com"):
		v.Provider = firstNonEmpty(v.Provider, "阿里云百炼") // @i18n-ignore: Chinese API provider name
		v.Name = firstNonEmpty(v.Name, "阿里云百炼") // @i18n-ignore: Chinese API provider name
	case strings.Contains(low, "modelscope.cn"):
		v.Provider = firstNonEmpty(v.Provider, "魔搭社区") // @i18n-ignore: Chinese API provider name
		v.Name = firstNonEmpty(v.Name, "魔搭社区免费 API") // @i18n-ignore: Chinese API provider name
	case strings.Contains(low, "deepseek.com"):
		v.Provider = firstNonEmpty(v.Provider, "DeepSeek")
		v.Name = firstNonEmpty(v.Name, "DeepSeek")
	case strings.Contains(low, "bigmodel.cn"):
		v.Provider = firstNonEmpty(v.Provider, "智谱 BigModel") // @i18n-ignore: Chinese API provider name
		v.Name = firstNonEmpty(v.Name, "智谱 BigModel") // @i18n-ignore: Chinese API provider name
	case strings.Contains(low, "qnaigc.com") || strings.Contains(low, "qiniu"):
		v.Provider = firstNonEmpty(v.Provider, "七牛云 AI") // @i18n-ignore: Chinese API provider name
		v.Name = firstNonEmpty(v.Name, "七牛云免费 API") // @i18n-ignore: Chinese API provider name
	case strings.Contains(low, "volces.com"):
		v.Provider = firstNonEmpty(v.Provider, "火山方舟") // @i18n-ignore: Chinese API provider name
		v.Name = firstNonEmpty(v.Name, "火山方舟") // @i18n-ignore: Chinese API provider name
	case strings.Contains(low, "generativelanguage.googleapis.com"):
		v.Provider = firstNonEmpty(v.Provider, "Google AI Studio")
		v.Name = firstNonEmpty(v.Name, "Google Gemini")
		v.APIStyle = "gemini"
	case strings.Contains(low, "api.anthropic.com"):
		v.Provider = firstNonEmpty(v.Provider, "Anthropic")
		v.Name = firstNonEmpty(v.Name, "Anthropic")
		v.APIStyle = "anthropic"
	default:
		host := extractHostLower(v.BaseURL)
		v.Provider = firstNonEmpty(v.Provider, host)
		v.Name = firstNonEmpty(v.Name, host)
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

func extractHostLower(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(parsed.Hostname(), "www."))
}
