package quality

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	_ "motehalo/backend/internal/cli/arch/locales"
	"motehalo/backend/internal/core/i18n"
)

// TSSuppressHit 描述生产 TS/TSX 源码中的 @ts-ignore / @ts-nocheck / @ts-expect-error 注释逃逸。
type TSSuppressHit struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Directive string `json:"directive"`
}

// I18nHardcodedHit 描述生产 TS/TSX AST 中未抽离的中文或全角中文标点字面量。
type I18nHardcodedHit struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// WebImportCycle 描述文件级运行时循环依赖环路。
type WebImportCycle struct {
	EntryFile string   `json:"entryFile"`
	Line      int      `json:"line"`
	Specifier string   `json:"specifier"`
	Nodes     []string `json:"nodes"`
}

// TSQualityReport 对应 web/scripts/check-ts-quality.mjs 输出的完整 AST 质量报告。
type TSQualityReport struct {
	Components   map[string]int   `json:"components"`
	Functions    map[string]int   `json:"functions"`
	Nesting      map[string]int   `json:"nesting"`
	AsUnknown    map[string]int   `json:"asUnknown"`
	AsAny        map[string]int   `json:"asAny"`
	Locations    map[string]int   `json:"locations"`
	TSSuppress    []TSSuppressHit    `json:"tsSuppress"`
	I18nHardcoded []I18nHardcodedHit `json:"i18nHardcoded"`
	Cycles        []WebImportCycle   `json:"cycles"`
	NestingWatch  []NestingEntry     `json:"nestingWatch"`
}

func emptyTSQualityReport() TSQualityReport {
	return TSQualityReport{
		Components: map[string]int{},
		Functions:  map[string]int{},
		Nesting:    map[string]int{},
		AsUnknown:  map[string]int{},
		AsAny:      map[string]int{},
		Locations:  map[string]int{},
	}
}

func hasProdTSFiles(packagesRoot string) bool {
	if _, err := os.Stat(packagesRoot); err != nil {
		return false
	}
	found := false
	_ = filepath.WalkDir(packagesRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", "dist", ".tsbuild", "coverage", "__tests__", "generated":
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if (strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".tsx")) && !strings.HasSuffix(name, ".d.ts") &&
			!strings.HasSuffix(name, ".test.ts") && !strings.HasSuffix(name, ".test.tsx") &&
			!strings.HasSuffix(name, ".spec.ts") && !strings.HasSuffix(name, ".spec.tsx") {
			found = true
		}
		return nil
	})
	return found
}

func resolveTSQualityScript(repoRoot string) (string, error) {
	localScript := filepath.Join(repoRoot, "web", "scripts", "check-ts-quality.mjs")
	localTS := filepath.Join(repoRoot, "web", "node_modules", "typescript", "package.json")
	if _, err := os.Stat(localScript); err == nil {
		if _, tsErr := os.Stat(localTS); tsErr == nil {
			return localScript, nil
		}
	}
	// 供临时目录单测复用当前仓库自带的 TypeScript Compiler AST 扫描器，绝不静默降级。
	if _, callerFile, _, ok := runtime.Caller(0); ok {
		fallbackRepo := filepath.Clean(filepath.Join(filepath.Dir(callerFile), "..", "..", "..", "..", ".."))
		fallbackScript := filepath.Join(fallbackRepo, "web", "scripts", "check-ts-quality.mjs")
		fallbackTS := filepath.Join(fallbackRepo, "web", "node_modules", "typescript", "package.json")
		if _, err := os.Stat(fallbackScript); err == nil {
			if _, tsErr := os.Stat(fallbackTS); tsErr == nil {
				return fallbackScript, nil
			}
		}
	}
	return "", fmt.Errorf("%s", i18n.T("cliArch.quality.missingWebScript"))
}

// ScanWebQuality 调用真实 TypeScript Compiler AST 扫描前端质量、深嵌套、类型逃逸与运行时循环依赖。
// 若目录存在前端源码但 Node/TS 执行失败，明确返回错误，绝不静默降级跳过检查。
func ScanWebQuality(repoRoot string, maxComponentLines, maxFuncLines, maxNesting int) (TSQualityReport, error) {
	packagesRoot := filepath.Join(repoRoot, "web", "packages")
	if !hasProdTSFiles(packagesRoot) {
		return emptyTSQualityReport(), nil
	}
	scriptPath, err := resolveTSQualityScript(repoRoot)
	if err != nil {
		return emptyTSQualityReport(), err
	}
	cmd := exec.Command(
		"node",
		scriptPath,
		"--repo-root", repoRoot,
		"--packages-root", packagesRoot,
		"--max-component-lines", strconv.Itoa(maxComponentLines),
		"--max-func-lines", strconv.Itoa(maxFuncLines),
		"--max-nesting", strconv.Itoa(maxNesting),
	)
	cmd.Dir = repoRoot
	out, runErr := cmd.Output()
	if runErr != nil {
		detail := runErr.Error()
		if exitErr, ok := runErr.(*exec.ExitError); ok && len(exitErr.Stderr) > 0 {
			detail = strings.TrimSpace(string(exitErr.Stderr))
		}
		return emptyTSQualityReport(), fmt.Errorf("%s", i18n.T("cliArch.quality.webScanFailed", detail))
	}
	report := emptyTSQualityReport()
	if err := json.Unmarshal(out, &report); err != nil {
		return emptyTSQualityReport(), fmt.Errorf("%s: %w", i18n.T("cliArch.quality.webReportParseFailed"), err)
	}
	return report, nil
}
