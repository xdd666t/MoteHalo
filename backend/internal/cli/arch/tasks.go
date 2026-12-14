package arch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mote/backend/internal/app/background"
	"mote/backend/internal/cli/arch/audit"
	"mote/backend/internal/cli/arch/quality"
	"mote/backend/internal/cli/arch/report"
)

// ArchCheckOptions 控制架构门禁的可选越界作用域与输出格式参数。
type ArchCheckOptions struct {
	Scope string
	Base  string
	JSON  bool
}

// ArchAuditOptions 控制只读架构热点体检的窗口与输出格式。
type ArchAuditOptions = audit.Options

type archCheckJSONReport struct {
	OK         bool               `json:"ok"`
	Scope      string             `json:"scope,omitempty"`
	Count      int                `json:"count"`
	Violations []report.Violation `json:"violations"`
}

// RunArchCheck 执行全仓架构边界、行数上限、RPC 契约零漂移与 OperationTrace 1:1 校验。
func RunArchCheck(repoRoot string) int {
	return RunArchCheckWithOptions(repoRoot, ArchCheckOptions{})
}

// RunArchCheckWithOptions 执行全仓架构门禁，支持 --scope 越界阻断与 --json 结构化输出。
func RunArchCheckWithOptions(repoRoot string, opts ArchCheckOptions) int {
	violations := collectArchViolations(repoRoot, opts)
	if opts.JSON {
		payload := archCheckJSONReport{
			OK:         len(violations) == 0,
			Scope:      opts.Scope,
			Count:      len(violations),
			Violations: violations,
		}
		if payload.Violations == nil {
			payload.Violations = []report.Violation{}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		if len(violations) > 0 {
			return 1
		}
		return 0
	}
	if len(violations) > 0 {
		fmt.Fprintf(os.Stderr, "[mote-cli arch check] 发现 %d 项架构违规:\n", len(violations))
		for _, v := range violations {
			fmt.Fprintf(os.Stderr, "  - %s\n", report.FormatHuman(v))
		}
		return 1
	}
	if opts.Scope != "" {
		fmt.Printf("[mote-cli arch check --scope %s] 全部 Go/Web 分层边界、质量棘轮、循环依赖、契约零漂移与作用域越界门禁通过。\n", opts.Scope)
	} else {
		fmt.Println("[mote-cli arch check] 全部 Go/Web 分层边界、质量棘轮、循环依赖、RPC 契约与 OperationTrace 门禁通过。")
	}
	return 0
}

func collectArchViolations(repoRoot string, opts ArchCheckOptions) []report.Violation {
	backendInternal := filepath.Join(repoRoot, "backend", "internal")
	var legacy []string
	legacy = append(legacy, checkPlatformManifestAlignment(repoRoot)...)
	legacy = append(legacy, background.ValidateFeatureContracts()...)
	legacy = append(legacy, checkGoBoundariesAndLineCaps(backendInternal)...)
	legacy = append(legacy, checkRPCContractDrift(repoRoot)...)
	legacy = append(legacy, checkOpenAPISchemaDrift(repoRoot)...)
	legacy = append(legacy, checkOperationTraceAlignment(repoRoot)...)
	legacy = append(legacy, checkNonPortablePathTraceKeys()...)
	legacy = append(legacy, checkOperationTraceUsageAndCoverage(repoRoot)...)
	legacy = append(legacy, checkWebBoundaries(repoRoot, filepath.Join(repoRoot, "web", "packages"))...)
	if opts.Scope != "" {
		legacy = append(legacy, CheckScopeBoundaries(repoRoot, opts.Scope, opts.Base)...)
	}

	out := make([]report.Violation, 0, len(legacy)+8)
	for _, msg := range legacy {
		out = append(out, report.EnrichLegacy(msg))
	}
	out = append(out, quality.CheckQualityRatchets(repoRoot)...)
	out = append(out, quality.CheckTestQualityGuardrails(repoRoot)...)
	return out
}

// RunTightenQualityRatchet 单向收紧 .arch-quality-baseline.json 与 .arch-line-baseline.json（只减不增，绝不放宽）。
func RunTightenQualityRatchet(repoRoot string) int {
	next, legacyWeb, err := quality.TightenAllRatchets(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[arch tighten-ratchet] %v\n", err)
		return 1
	}
	fmt.Printf(
		"[arch tighten-ratchet] 已收紧基线: Go长函数=%d, Go深嵌套=%d, Web巨型组件=%d, Web长函数=%d, Web深嵌套=%d, Web强转=%d, 超限目录/包=%d, Web超限文件=%d\n",
		len(next.GoFuncLineAllowances),
		len(next.GoNestingAllowances),
		len(next.WebComponentLineAllowances),
		len(next.WebFuncLineAllowances),
		len(next.WebNestingAllowances),
		len(next.WebAsUnknownAllowances),
		len(next.PkgBudgetAllowances),
		legacyWeb,
	)
	return 0
}

// RunCheckRatchetMonotonic 执行基线反放水校验 CLI 入口。
func RunCheckRatchetMonotonic(repoRoot, baseRef string) int {
	if strings.TrimSpace(baseRef) == "" {
		baseRef = "origin/main"
	}
	errs, err := quality.CheckRatchetMonotonic(repoRoot, baseRef)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[arch check-ratchet-monotonic] 执行失败: %v\n", err)
		return 1
	}
	if len(errs) > 0 {
		fmt.Fprintf(os.Stderr, "[arch check-ratchet-monotonic --base %s] 检测到基线放宽/偷加豁免:\n", baseRef)
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "  - %s\n", e)
		}
		return 1
	}
	fmt.Printf("[arch check-ratchet-monotonic --base %s] 行数与多维质量棘轮基线严格单调收敛，未发现放宽。\n", baseRef)
	return 0
}

// RunAudit 执行原生只读架构热点与腐化体检（园丁清淤，不修改源码、返回码恒为 0）。
func RunAudit(repoRoot string, opts ArchAuditOptions) int {
	return audit.RunAudit(repoRoot, opts)
}
