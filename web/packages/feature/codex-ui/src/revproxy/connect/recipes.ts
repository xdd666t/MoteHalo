type RecipeToolId =
  | "codex"
  | "opencode"
  | "claude-code"
  | "cursor"
  | "cline"
  | "cherry"
  | "powershell"
  | "bash";

export interface ToolRecipe {
  readonly id: RecipeToolId;
  readonly name: string;
  readonly badge: string;
  readonly hint: string;
  readonly language: string;
  readonly buildSnippet: (baseUrl: string, apiKey: string) => string;
}

const stripV1 = (url: string) => url.replace(/\/v1\/?$/, "");

export const TOOL_RECIPES: readonly ToolRecipe[] = [
  {
    id: "codex",
    name: "Codex CLI / App",
    badge: "原生双轨",
    hint: "点击控制台右上角「接入 Codex」即可由 MoteHalo 自动双轨接管；下方为手动 config.toml 参考片段。",
    language: "toml",
    buildSnippet: (baseUrl, apiKey) =>
      `model_provider = "motehalo_codex_proxy"\n\n[model_providers.motehalo_codex_proxy]\nname = "MoteHalo Codex Reverse Proxy"\nbase_url = "${baseUrl}"\nwire_api = "responses"\nexperimental_bearer_token = "${apiKey}"`,
  },
  {
    id: "opencode",
    name: "OpenCode",
    badge: "OpenAI 兼容",
    hint: "复制到 ~/.config/opencode/opencode.json 的 provider 节点即可接入。",
    language: "json",
    buildSnippet: (baseUrl, apiKey) =>
      JSON.stringify(
        {
          provider: {
            "motehalo-codex": {
              npm: "@ai-sdk/openai-compatible",
              name: "MoteHalo Codex Proxy",
              options: { baseURL: baseUrl, apiKey },
              models: { "gpt-5.3-codex": { name: "GPT-5.3 Codex" } },
            },
          },
        },
        null,
        2,
      ),
  },
  {
    id: "claude-code",
    name: "Claude Code",
    badge: "别名映射",
    hint: "配合「调度 → 一键预设 Claude → Codex 模型映射」，即可让 Claude Code 透明复用 Codex 号池。",
    language: "powershell",
    buildSnippet: (baseUrl, apiKey) =>
      `$env:ANTHROPIC_BASE_URL="${stripV1(baseUrl)}"\n$env:ANTHROPIC_AUTH_TOKEN="${apiKey}"\nclaude`,
  },
  {
    id: "cursor",
    name: "Cursor / Continue",
    badge: "IDE",
    hint: "在设置 → Models 中开启 Override OpenAI Base URL，分别填入下方地址与密钥。",
    language: "text",
    buildSnippet: (baseUrl, apiKey) =>
      `OpenAI Base URL: ${baseUrl}\nOpenAI API Key:  ${apiKey}\n推荐模型:        gpt-5.3-codex / gpt-5.4-codex`,
  },
  {
    id: "cline",
    name: "Cline / Roo Code",
    badge: "VS Code",
    hint: "API Provider 选择 OpenAI Compatible，填入 Base URL、API Key 与模型 ID。",
    language: "text",
    buildSnippet: (baseUrl, apiKey) =>
      `API Provider: OpenAI Compatible\nBase URL:     ${baseUrl}\nAPI Key:      ${apiKey}\nModel ID:     gpt-5.3-codex`,
  },
  {
    id: "cherry",
    name: "Cherry Studio",
    badge: "桌面客户端",
    hint: "新建 OpenAI 兼容服务商，关闭「默认 /v1 自动拼接」或填写去 /v1 基址即可。",
    language: "text",
    buildSnippet: (baseUrl, apiKey) =>
      `API 地址 (含 /v1): ${baseUrl}\nAPI 根址 (无 /v1): ${stripV1(baseUrl)}\nAPI 密钥:          ${apiKey}`,
  },
  {
    id: "powershell",
    name: "PowerShell ENV",
    badge: "Windows",
    hint: "当前终端会话临时注入 OpenAI SDK 兼容环境变量。",
    language: "powershell",
    buildSnippet: (baseUrl, apiKey) =>
      `$env:OPENAI_BASE_URL="${baseUrl}"\n$env:OPENAI_API_KEY="${apiKey}"`,
  },
  {
    id: "bash",
    name: "Bash / curl",
    badge: "Linux / macOS",
    hint: "终端环境变量与最小化 /v1/models 连通性测试命令。",
    language: "bash",
    buildSnippet: (baseUrl, apiKey) =>
      `export OPENAI_BASE_URL="${baseUrl}"\nexport OPENAI_API_KEY="${apiKey}"\ncurl -s "${baseUrl}/models" -H "Authorization: Bearer $OPENAI_API_KEY"`,
  },
];

export function resolveRecipeTool(raw: string): ToolRecipe {
  return TOOL_RECIPES.find((r) => r.id === raw) ?? TOOL_RECIPES[0]!;
}
