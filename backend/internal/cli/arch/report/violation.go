package report

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

// Violation 表示一条结构化架构违规项，支持人类可读整改指引与 JSON 机器消费。
type Violation struct {
	Rule        string `json:"rule"`
	Location    string `json:"location,omitempty"`
	Message     string `json:"message"`
	Remediation string `json:"remediation,omitempty"`
}

// FormatHuman 将违规项格式化为带 AI 可执行整改指引（Remediation Loop）的文本。
func FormatHuman(v Violation) string {
	loc := strings.TrimSpace(v.Location)
	header := fmt.Sprintf("[%s] %s", v.Rule, v.Message)
	if loc != "" && !strings.Contains(v.Message, loc) {
		header = fmt.Sprintf("[%s] %s — %s", v.Rule, loc, v.Message)
	}
	if strings.TrimSpace(v.Remediation) == "" {
		return header
	}
	return fmt.Sprintf("%s\n    ↳ 整改指引: %s", header, v.Remediation)
}

var (
	tsBlockCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)
	tsLineCommentRe  = regexp.MustCompile(`(?m)//.*$`)
)

// CountPhysicalLines 计算文件物理行数（与全仓行数上限口径一致）。
func CountPhysicalLines(raw []byte) int {
	if len(raw) == 0 {
		return 0
	}
	trimmed := bytes.TrimSuffix(raw, []byte("\n"))
	return bytes.Count(trimmed, []byte("\n")) + 1
}

// StripTSComments 去除 TS/TSX 中的块注释与行注释，供轻量正则扫描器复用。
func StripTSComments(src string) string {
	noBlock := tsBlockCommentRe.ReplaceAllString(src, "")
	return tsLineCommentRe.ReplaceAllString(noBlock, "")
}

type legacyRuleHint struct {
	needle      string
	rule        string
	remediation string
}

var legacyRuleHints = []legacyRuleHint{
	{"Go 单文件超行数上限", "go-file-lines", "按领域职责拆分为内聚子文件（<= 600 行），禁止机械拆 step1/step2 浅包装器。"},
	{"Web 单文件超行数上限", "web-file-lines", "拆分独立子组件或自定义 Hook（<= 800 行，零豁免硬上限）。"},
	{"零平台泄露门禁拦截", "zero-platform-leak", "将具体 AI 平台特化逻辑下沉到对应 feature/<platform> 或通过 spi 能力接口/清单元数据表达，共享层零硬编码平台名。"},
	{"违反 ai/ 微内核单向 DAG", "go-ai-dag", "遵循 spi ← hostenv ← store ← {oauth,proxy,fingerprint,usage,platformkit} ← {instances,transfer,tray,automation} ← runtime 单向依赖。"},
	{"禁止绕过 core/process 直接导入 os/exec", "go-no-raw-exec", "统一经 backend/internal/core/process 执行受管子进程，禁止业务层直调 os/exec。"},
	{"禁止 feature 横向互引", "go-feature-isolation", "跨功能协作通过 core/contract 或 ai/spi.HostServices 端口倒置，禁止 feature 间直接 import。"},
	{"禁止直接导入受限 ai/", "go-feature-ai-boundary", "feature 仅允许依赖 ai/{spi,hostenv,platformkit,oauth,proxy,fingerprint,usage}，其余能力经 spi.HostServices 注入。"},
	{"裸写 .(spi.*Capable)", "go-spi-capabilities", "统一通过 spi.ResolveCapabilities(plug) 读取聚合能力，禁止在 ai/spi 外散落运行时类型断言。"},
	{"core/persistence 禁止硬编码", "core-persistence-pure", "业务 OperationTrace 键应由各模块通过 Contract 声明注册，禁止写死在 core/persistence。"},
	{"core/ 禁止向上依赖", "go-core-layer", "core/* 为最底层无业务基础层，将高层协作抽象为接口下沉或改由上层注入。"},
	{"desktophost/ 禁止直接依赖", "go-desktophost-layer", "桌面壳层仅通过 core/contract 倒置接口与后台交互，禁止直连 feature/* 或 ai/*。"},
	{"禁止相对路径越狱跨包导入", "web-no-relative-escape", "跨包统一通过 @motehalo/<pkg> 公开出口导入，禁止用 ../ 越出当前包根目录。"},
	{"禁止绕过 index.ts 深层穿透", "web-public-facade", "改为从 @motehalo/<pkg> 根入口导入；若符号未导出，审慎评估后在该包 index.ts 暴露稳定 Public Facade。"},
	{"禁止绕过 @motehalo/core-design-system", "web-design-system", "浮层与提示统一使用 @motehalo/core-design-system 暴露的组件与 showMoteHaloToast，禁止业务包直连 @radix-ui/* 或 sonner。"},
	{"禁止前端 feature 跨包直连", "web-feature-isolation", "跨模块共享能力下沉至 @motehalo/domain 或 @motehalo/ai-*，禁止 feature/*-ui 互相导入。"},
	{"禁止渲染层导入 node:", "web-no-node-builtin", "Web 渲染层运行在浏览器/WebView 环境，禁止导入 node:* 原生模块；系统能力请经 RPC 委托 Go 后端。"},
	{"禁止幽灵依赖", "web-no-ghost-dep", "在对应包的 package.json dependencies/peerDependencies 中显式声明该依赖，避免隐式提升失效。"},
	{"tailwind.config.ts 的 content 未覆盖", "web-tailwind-content", "将缺失组件包路径补充到 web/tailwind.config.ts 的 content 数组中，避免生产构建丢样式。"},
	{"跨模块调用", "web-rpc-isolation", "仅允许调用本模块或公共平台（host/trace/diagnostics）RPC 与事件，跨模块协同请由后端聚合或事件解耦。"},
	{"OperationTrace", "operation-trace", "用户可切换交互态必须注册 Go OperationTrace 键并执行 `motehalo-cli arch gen-contracts`；瞬态 UI 勾选才允许加 `// @ephemeral-state: <原因>`。"},
	{"裸 useState", "operation-trace-state", "可持久交互态改用 useTraceState/useTraceString/useTraceBool；确属纯瞬态表单/弹窗状态请在上一行显式标注 `// @ephemeral-state: <原因>`。"},
	{"localStorage", "no-browser-storage", "严禁业务代码直读写 localStorage/sessionStorage，统一走 OperationTrace 或领域 SQLite 持久化。"},
	{"sessionStorage", "no-browser-storage", "严禁业务代码直读写 localStorage/sessionStorage，统一走 OperationTrace 或领域 SQLite 持久化。"},
	{"漂移", "contract-drift", "运行 `go -C backend run ./cmd/motehalo-cli arch gen-contracts` 同步最新生成物，禁止手改 src/generated/ 文件。"},
	{"platforms.manifest.json", "manifest-ssot", "以 config/platforms.manifest.json 为单一真相源，同步补齐前后端目录、feature_contracts.go、featureRegistry.ts、web/tsconfig.json 与 desktop-app/package.json。"},
	{"作用域越界", "scope-boundary", "当前 --scope 分支仅允许修改所属模块目录；底座或共享文件改动请切独立 --scope platform 通道合入。"},
}

// EnrichLegacy 将既有字符串报错补齐统一规则码与 AI 整改指引。
func EnrichLegacy(raw string) Violation {
	msg := strings.TrimSpace(raw)
	for _, h := range legacyRuleHints {
		if strings.Contains(msg, h.needle) {
			return Violation{
				Rule:        h.rule,
				Message:     msg,
				Remediation: h.remediation,
			}
		}
	}
	return Violation{
		Rule:        "arch-boundary",
		Message:     msg,
		Remediation: "参照仓根 AGENTS.md 架构分层与契约约束修正后重新执行 `go -C backend run ./cmd/motehalo-cli arch check`。",
	}
}
