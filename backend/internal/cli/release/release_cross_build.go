package release

import (
	"mote/backend/internal/cli/cliutil"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/core/foundation"
)

type crossCompileTarget struct {
	ID         string
	GOOS       string
	GOARCH     string
	AppOutName string
	CLIOutName string
	GUIWindows bool
}

var defaultCrossCompileTargets = []crossCompileTarget{
	{ID: "windows-amd64", GOOS: "windows", GOARCH: "amd64", AppOutName: "Mote.exe", CLIOutName: "mote-cli.exe", GUIWindows: true},
	{ID: "darwin-arm64", GOOS: "darwin", GOARCH: "arm64", AppOutName: "Mote", CLIOutName: "mote-cli"},
	{ID: "darwin-amd64", GOOS: "darwin", GOARCH: "amd64", AppOutName: "Mote", CLIOutName: "mote-cli"},
	{ID: "linux-amd64", GOOS: "linux", GOARCH: "amd64", AppOutName: "mote", CLIOutName: "mote-cli"},
	{ID: "linux-arm64", GOOS: "linux", GOARCH: "arm64", AppOutName: "mote", CLIOutName: "mote-cli"},
}

// CrossCompileReleaseOptions 控制跨平台纯 Go 交叉编译中枢参数。
type CrossCompileReleaseOptions struct {
	Version     string
	Targets     string // 逗号分隔目标列表，空表示全量 5 目标
	OutDir      string // 默认 dist/cross
	Concurrency int    // 并发 go build 数，默认 min(NumCPU, 4)
}

func resolveCrossCompileTargets(raw string) ([]crossCompileTarget, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return defaultCrossCompileTargets, nil
	}
	byID := make(map[string]crossCompileTarget, len(defaultCrossCompileTargets))
	for _, t := range defaultCrossCompileTargets {
		byID[t.ID] = t
	}
	var selected []crossCompileTarget
	seen := make(map[string]bool)
	for _, part := range strings.Split(cleaned, ",") {
		id := strings.ToLower(strings.TrimSpace(part))
		if id == "" || seen[id] {
			continue
		}
		t, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("未知交叉编译目标: %s", id)
		}
		seen[id] = true
		selected = append(selected, t)
	}
	if len(selected) == 0 {
		return defaultCrossCompileTargets, nil
	}
	return selected, nil
}

// CrossCompileReleaseCommand 在单一高速宿主（推荐 Linux）并发交叉编译全部三端零 CGO 二进制、PE 资源 (.syso) 与应用图标 (.ico/.icns)。
// 下游 Windows / macOS / Linux 打包端无需安装 Go SDK 即可直接消费预编译产物并执行原生封装与冒烟校验。
func CrossCompileReleaseCommand(repoRoot string, opts CrossCompileReleaseOptions) int {
	t0 := time.Now()
	version := strings.TrimPrefix(strings.TrimSpace(opts.Version), "v")
	if version == "" {
		v, err := ReadVersionName(repoRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[cross-compile] %v\n", err)
			return 1
		}
		version = v
	}
	targets, err := resolveCrossCompileTargets(opts.Targets)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] %v\n", err)
		return 1
	}

	outRoot := strings.TrimSpace(opts.OutDir)
	if outRoot == "" {
		outRoot = filepath.Join(repoRoot, "dist", "cross")
	} else if !filepath.IsAbs(outRoot) {
		outRoot = filepath.Join(repoRoot, outRoot)
	}
	assetsDir := filepath.Join(outRoot, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] 创建资产目录失败: %v\n", err)
		return 1
	}

	// 1. 纯 Go 生成共享图标资产 (PNG / ICO / ICNS) 及 Windows PE 资源对象 (.syso)。
	pngBytes := foundation.BuildAppIconPNG(256)
	if _, err := WriteFileIfChanged(filepath.Join(assetsDir, "Mote.png"), pngBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] 写入 Mote.png 失败: %v\n", err)
		return 1
	}
	icoBytes, err := foundation.EncodeAppIconICO(foundation.DefaultWindowsIconSizes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] 编码 Mote.ico 失败: %v\n", err)
		return 1
	}
	if _, err := WriteFileIfChanged(filepath.Join(assetsDir, "Mote.ico"), icoBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] 写入 Mote.ico 失败: %v\n", err)
		return 1
	}
	icnsBytes, err := EncodeICNSFromPNG(pngBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] 编码 Mote.icns 失败: %v\n", err)
		return 1
	}
	if _, err := WriteFileIfChanged(filepath.Join(assetsDir, "Mote.icns"), icnsBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] 写入 Mote.icns 失败: %v\n", err)
		return 1
	}

	backendDir := filepath.Join(repoRoot, "backend")
	sysoPath := filepath.Join(backendDir, "cmd", "mote-desktop", "rsrc_windows_amd64.syso")
	sysoBytes, err := foundation.BuildWindowsResourceSyso(version, "amd64")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] 构建 rsrc_windows_amd64.syso 失败: %v\n", err)
		return 1
	}
	if err := os.WriteFile(sysoPath, sysoBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] 写入 rsrc_windows_amd64.syso 失败: %v\n", err)
		return 1
	}
	defer func() { _ = os.Remove(sysoPath) }()

	// 2. 并发交叉编译全部目标平台（每个目标同时产出桌面主程序 + 伴生 mote-cli）。
	type buildJob struct {
		target  crossCompileTarget
		pkgPath string
		outPath string
		ldflags string
		label   string
	}
	var jobs []buildJob
	for _, tgt := range targets {
		targetDir := filepath.Join(outRoot, tgt.ID)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "[cross-compile] 创建目录 %s 失败: %v\n", targetDir, err)
			return 1
		}
		if tgt.GOOS == "windows" {
			_, _ = WriteFileIfChanged(filepath.Join(targetDir, "Mote.ico"), icoBytes, 0o644)
		}
		appLdflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
		if tgt.GUIWindows {
			appLdflags = fmt.Sprintf("-s -w -H=windowsgui -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
		}
		if upFlags := mygoUpdateLdflagsForTarget(repoRoot, tgt.ID); upFlags != "" {
			appLdflags += upFlags
		}
		cliLdflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
		jobs = append(jobs,
			buildJob{
				target:  tgt,
				pkgPath: "./cmd/mote-desktop",
				outPath: filepath.Join(targetDir, tgt.AppOutName),
				ldflags: appLdflags,
				label:   tgt.ID + "/desktop",
			},
			buildJob{
				target:  tgt,
				pkgPath: "./cmd/mote-cli",
				outPath: filepath.Join(targetDir, tgt.CLIOutName),
				ldflags: cliLdflags,
				label:   tgt.ID + "/cli",
			},
		)
	}

	workers := opts.Concurrency
	if workers <= 0 {
		workers = runtime.NumCPU()
		if workers > 4 {
			workers = 4
		}
		if workers < 2 {
			workers = 2
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch := make(chan buildJob, len(jobs))
	for _, j := range jobs {
		ch <- j
	}
	close(ch)

	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	fmt.Printf("[cross-compile] 开始并发交叉编译 v%s (%d 个二进制, concurrency=%d)...\n", version, len(jobs), workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range ch {
				if ctx.Err() != nil {
					return
				}
				jStart := time.Now()
				env := map[string]string{
					"CGO_ENABLED": "0",
					"GOOS":        j.target.GOOS,
					"GOARCH":      j.target.GOARCH,
				}
				if err := cliutil.RunStreamingContext(ctx, backendDir, env, "go", "build", "-trimpath", "-ldflags="+j.ldflags, "-o", j.outPath, j.pkgPath); err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("%s 编译失败: %w", j.label, err)
					}
					errMu.Unlock()
					cancel()
					return
				}
				fmt.Printf("[cross-compile] 完成 %-22s (%.2fs) -> %s\n", j.label, time.Since(jStart).Seconds(), j.outPath)
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] %v\n", firstErr)
		return 1
	}

	fmt.Printf("[cross-compile] 全部 %d 个平台二进制与图标资源编译完成 (总计 %.2fs) -> %s\n", len(jobs), time.Since(t0).Seconds(), outRoot)
	return 0
}
