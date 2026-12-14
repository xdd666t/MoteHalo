package arch

import (
	"fmt"
	"os"
	"path/filepath"

	"mote/backend/internal/app/background"
)

// ArchCheckOptions 控制架构门禁的可选越界作用域参数。
type ArchCheckOptions struct {
	Scope string
	Base  string
}

// RunArchCheck 执行全仓架构边界、行数上限、RPC 契约零漂移与 OperationTrace 1:1 校验。
func RunArchCheck(repoRoot string) int {
	return RunArchCheckWithOptions(repoRoot, ArchCheckOptions{})
}

// RunArchCheckWithOptions 执行全仓架构门禁，并按需附加多 AI 并行开发的 --scope 越界阻断校验。
func RunArchCheckWithOptions(repoRoot string, opts ArchCheckOptions) int {
	var violations []string

	backendInternal := filepath.Join(repoRoot, "backend", "internal")
	violations = append(violations, checkPlatformManifestAlignment(repoRoot)...)
	violations = append(violations, background.ValidateFeatureContracts()...)
	violations = append(violations, checkGoBoundariesAndLineCaps(backendInternal)...)
	violations = append(violations, checkRPCContractDrift(repoRoot)...)
	violations = append(violations, checkOpenAPISchemaDrift(repoRoot)...)
	violations = append(violations, checkOperationTraceAlignment(repoRoot)...)
	violations = append(violations, checkNonPortablePathTraceKeys()...)
	violations = append(violations, checkOperationTraceUsageAndCoverage(repoRoot)...)
	violations = append(violations, checkWebBoundaries(repoRoot, filepath.Join(repoRoot, "web", "packages"))...)
	violations = append(violations, checkQualityRatchets(repoRoot)...)
	violations = append(violations, checkTestQualityGuardrails(repoRoot)...)
	if opts.Scope != "" {
		violations = append(violations, CheckScopeBoundaries(repoRoot, opts.Scope, opts.Base)...)
	}

	if len(violations) > 0 {
		fmt.Fprintln(os.Stderr, "[mote-cli arch check] 发现架构违规项:")
		for _, v := range violations {
			fmt.Fprintf(os.Stderr, "  - %s\n", v)
		}
		return 1
	}
	if opts.Scope != "" {
		fmt.Printf("[mote-cli arch check --scope %s] 全部 Go/Web 分层边界、行数棘轮、契约零漂移与作用域越界门禁通过。\n", opts.Scope)
	} else {
		fmt.Println("[mote-cli arch check] 全部 Go/Web 分层边界、行数棘轮、RPC 契约与 OperationTrace 门禁通过。")
	}
	return 0
}
