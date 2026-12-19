package arch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"motehalo/backend/internal/app/background"
	"motehalo/backend/internal/cli/arch/audit"
	"motehalo/backend/internal/cli/arch/quality"
	"motehalo/backend/internal/cli/arch/report"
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
		fmt.Fprintf(os.Stderr, "[motehalo-cli arch check] 发现 %d 项架构违规:\n", len(violations))
		for _, v := range violations {
			fmt.Fprintf(os.Stderr, "  - %s\n", report.FormatHuman(v))
		}
		return 1
	}
	if opts.Scope != "" {
		fmt.Printf("[motehalo-cli arch check --scope %s] 全部 Go/Web 分层边界、零豁免质量硬门禁、循环依赖、契约零漂移与作用域越界门禁通过。\n", opts.Scope)
	} else {
		fmt.Println("[motehalo-cli arch check] 全部 Go/Web 分层边界、零豁免质量硬门禁、循环依赖、RPC 契约与 OperationTrace 门禁通过。")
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
	out = append(out, quality.CheckQualityGates(repoRoot)...)
	out = append(out, quality.CheckTestQualityGuardrails(repoRoot)...)
	return out
}

// RunAudit 执行原生只读架构热点与腐化体检（园丁清淤，不修改源码、返回码恒为 0）。
func RunAudit(repoRoot string, opts ArchAuditOptions) int {
	return audit.RunAudit(repoRoot, opts)
}
