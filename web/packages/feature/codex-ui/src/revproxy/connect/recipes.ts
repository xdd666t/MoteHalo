import "../../locales/zh-CN";
import { t } from "@motehalo/core-i18n";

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
    badge: "Dual-track",
    get hint() { return t("codex:revproxy.connect.recipeCodexHint"); },
    language: "toml",
    buildSnippet: (baseUrl, apiKey) =>
      `model_provider = "motehalo_codex_proxy"\n\n[model_providers.motehalo_codex_proxy]\nname = "MoteHalo Codex Reverse Proxy"\nbase_url = "${baseUrl}"\nwire_api = "responses"\nexperimental_bearer_token = "${apiKey}"`,
  },
  {
    id: "opencode",
    name: "OpenCode",
    badge: "OpenAI Compatible",
    get hint() { return t("codex:revproxy.connect.recipeOpenCodeHint"); },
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
    badge: "Alias",
    get hint() { return t("codex:revproxy.connect.recipeClaudeHint"); },
    language: "powershell",
    buildSnippet: (baseUrl, apiKey) =>
      `$env:ANTHROPIC_BASE_URL="${stripV1(baseUrl)}"\n$env:ANTHROPIC_AUTH_TOKEN="${apiKey}"\nclaude`,
  },
  {
    id: "cursor",
    name: "Cursor / Continue",
    badge: "IDE",
    get hint() { return t("codex:revproxy.connect.recipeCursorHint"); },
    language: "text",
    buildSnippet: (baseUrl, apiKey) =>
      `OpenAI Base URL: ${baseUrl}\nOpenAI API Key:  ${apiKey}\nModels:          gpt-5.3-codex / gpt-5.4-codex`,
  },
  {
    id: "cline",
    name: "Cline / Roo Code",
    badge: "VS Code",
    get hint() { return t("codex:revproxy.connect.recipeClineHint"); },
    language: "text",
    buildSnippet: (baseUrl, apiKey) =>
      `API Provider: OpenAI Compatible\nBase URL:     ${baseUrl}\nAPI Key:      ${apiKey}\nModel ID:     gpt-5.3-codex`,
  },
  {
    id: "cherry",
    name: "Cherry Studio",
    badge: "Desktop",
    get hint() { return t("codex:revproxy.connect.recipeCherryHint"); },
    language: "text",
    buildSnippet: (baseUrl, apiKey) =>
      `API URL (/v1):   ${baseUrl}\nAPI Root (no /v1): ${stripV1(baseUrl)}\nAPI Key:         ${apiKey}`,
  },
  {
    id: "powershell",
    name: "PowerShell ENV",
    badge: "Windows",
    get hint() { return t("codex:revproxy.connect.recipePsHint"); },
    language: "powershell",
    buildSnippet: (baseUrl, apiKey) =>
      `$env:OPENAI_BASE_URL="${baseUrl}"\n$env:OPENAI_API_KEY="${apiKey}"`,
  },
  {
    id: "bash",
    name: "Bash / curl",
    badge: "Linux / macOS",
    get hint() { return t("codex:revproxy.connect.recipeBashHint"); },
    language: "bash",
    buildSnippet: (baseUrl, apiKey) =>
      `export OPENAI_BASE_URL="${baseUrl}"\nexport OPENAI_API_KEY="${apiKey}"\ncurl -s "${baseUrl}/models" -H "Authorization: Bearer $OPENAI_API_KEY"`,
  },
];

export function resolveRecipeTool(raw: string): ToolRecipe {
  return TOOL_RECIPES.find((r) => r.id === raw) ?? TOOL_RECIPES[0]!;
}
