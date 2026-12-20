package report

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	_ "motehalo/backend/internal/cli/arch/locales"
	"motehalo/backend/internal/core/i18n"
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
	return i18n.T("cliArch.report.remediationFormat", header, v.Remediation)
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
	needle    string
	needleKey string
	rule      string
	fixKey    string
}

var legacyRuleHints = []legacyRuleHint{
	{needleKey: "cliArch.report.needleGoFileLines", rule: "go-file-lines", fixKey: "cliArch.report.fixGoFileLines"},
	{needleKey: "cliArch.report.needleWebFileLines", rule: "web-file-lines", fixKey: "cliArch.report.fixWebFileLines"},
	{needleKey: "cliArch.report.needleZeroLeak", rule: "zero-platform-leak", fixKey: "cliArch.report.fixZeroLeak"},
	{needleKey: "cliArch.report.needleAiDag", rule: "go-ai-dag", fixKey: "cliArch.report.fixAiDag"},
	{needleKey: "cliArch.report.needleNoRawExec", rule: "go-no-raw-exec", fixKey: "cliArch.report.fixNoRawExec"},
	{needleKey: "cliArch.report.needleFeatureIso", rule: "go-feature-isolation", fixKey: "cliArch.report.fixFeatureIso"},
	{needleKey: "cliArch.report.needleFeatureAi", rule: "go-feature-ai-boundary", fixKey: "cliArch.report.fixFeatureAi"},
	{needleKey: "cliArch.report.needleSpiCap", rule: "go-spi-capabilities", fixKey: "cliArch.report.fixSpiCap"},
	{needleKey: "cliArch.report.needlePersistencePure", rule: "core-persistence-pure", fixKey: "cliArch.report.fixPersistencePure"},
	{needleKey: "cliArch.report.needleCoreLayer", rule: "go-core-layer", fixKey: "cliArch.report.fixCoreLayer"},
	{needleKey: "cliArch.report.needleDesktophostLayer", rule: "go-desktophost-layer", fixKey: "cliArch.report.fixDesktophostLayer"},
	{needleKey: "cliArch.report.needleWebRelEscape", rule: "web-no-relative-escape", fixKey: "cliArch.report.fixWebRelEscape"},
	{needleKey: "cliArch.report.needleWebDeepImport", rule: "web-public-facade", fixKey: "cliArch.report.fixWebDeepImport"},
	{needleKey: "cliArch.report.needleDesignSys", rule: "web-design-system", fixKey: "cliArch.report.fixDesignSys"},
	{needleKey: "cliArch.report.needleWebFeatureIso", rule: "web-feature-isolation", fixKey: "cliArch.report.fixWebFeatureIso"},
	{needleKey: "cliArch.report.needleNoNode", rule: "web-no-node-builtin", fixKey: "cliArch.report.fixNoNode"},
	{needleKey: "cliArch.report.needleGhostDep", rule: "web-no-ghost-dep", fixKey: "cliArch.report.fixGhostDep"},
	{needleKey: "cliArch.report.needleTailwind", rule: "web-tailwind-content", fixKey: "cliArch.report.fixTailwind"},
	{needleKey: "cliArch.report.needleCrossRpc", rule: "web-rpc-isolation", fixKey: "cliArch.report.fixCrossRpc"},
	{needle: "OperationTrace", rule: "operation-trace", fixKey: "cliArch.report.fixOperationTrace"},
	{needleKey: "cliArch.report.needleRawUseState", rule: "operation-trace-state", fixKey: "cliArch.report.fixRawUseState"},
	{needle: "localStorage", rule: "no-browser-storage", fixKey: "cliArch.report.fixBrowserStorage"},
	{needle: "sessionStorage", rule: "no-browser-storage", fixKey: "cliArch.report.fixBrowserStorage"},
	{needleKey: "cliArch.report.needleDrift", rule: "contract-drift", fixKey: "cliArch.report.fixDrift"},
	{needle: "platforms.manifest.json", rule: "manifest-ssot", fixKey: "cliArch.report.fixManifest"},
	{needleKey: "cliArch.report.needleScope", rule: "scope-boundary", fixKey: "cliArch.report.fixScope"},
}

// EnrichLegacy 将既有字符串报错补齐统一规则码与 AI 整改指引。
func EnrichLegacy(raw string) Violation {
	msg := strings.TrimSpace(raw)
	for _, h := range legacyRuleHints {
		needle := h.needle
		if needle == "" && h.needleKey != "" {
			needle = i18n.T(h.needleKey)
		}
		if needle != "" && strings.Contains(msg, needle) {
			return Violation{
				Rule:        h.rule,
				Message:     msg,
				Remediation: i18n.T(h.fixKey),
			}
		}
	}
	return Violation{
		Rule:        "arch-boundary",
		Message:     msg,
		Remediation: i18n.T("cliArch.report.defaultRemediation"),
	}
}
