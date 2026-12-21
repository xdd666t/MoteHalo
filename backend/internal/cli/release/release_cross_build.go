package release

import (
	"motehalo/backend/internal/cli/cliutil"
	"motehalo/backend/internal/cli/release/changelog"
	"motehalo/backend/internal/cli/release/pkgbuild"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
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
	{ID: "windows-amd64", GOOS: "windows", GOARCH: "amd64", AppOutName: "MoteHalo.exe", CLIOutName: "motehalo-cli.exe", GUIWindows: true},
	{ID: "darwin-arm64", GOOS: "darwin", GOARCH: "arm64", AppOutName: "MoteHalo", CLIOutName: "motehalo-cli"},
	{ID: "darwin-amd64", GOOS: "darwin", GOARCH: "amd64", AppOutName: "MoteHalo", CLIOutName: "motehalo-cli"},
	{ID: "linux-amd64", GOOS: "linux", GOARCH: "amd64", AppOutName: "motehalo", CLIOutName: "motehalo-cli"},
	{ID: "linux-arm64", GOOS: "linux", GOARCH: "arm64", AppOutName: "motehalo", CLIOutName: "motehalo-cli"},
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
			return nil, fmt.Errorf("%s", i18n.T("cliRelease.release.unknownTarget", id))
		}
		seen[id] = true
		selected = append(selected, t)
	}
	if len(selected) == 0 {
		return defaultCrossCompileTargets, nil
	}
	return selected, nil
}

type crossCompileBuildJob struct {
	target  crossCompileTarget
	pkgPath string
	outPath string
	ldflags string
	label   string
}

// CrossCompileReleaseCommand 在单一高速宿主（推荐 Linux）并发交叉编译全部三端零 CGO 二进制、PE 资源 (.syso) 与应用图标 (.ico/.icns)。
// 下游 Windows / macOS / Linux 打包端无需安装 Go SDK 即可直接消费预编译产物并执行原生封装与冒烟校验。
func CrossCompileReleaseCommand(repoRoot string, opts CrossCompileReleaseOptions) int {
	t0 := time.Now()
	version := strings.TrimPrefix(strings.TrimSpace(opts.Version), "v")
	if version == "" {
		v, err := changelog.ReadVersionName(repoRoot)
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
	icoBytes, cleanupSyso, err := generateCrossCompileAssets(repoRoot, outRoot, version)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] %v\n", err)
		return 1
	}
	defer cleanupSyso()

	jobs, err := planCrossCompileJobs(repoRoot, outRoot, version, targets, icoBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] %v\n", err)
		return 1
	}
	workers := resolveCrossCompileWorkers(opts.Concurrency)
	fmt.Print(i18n.T("cliRelease.release.crossStart", version, len(jobs), workers))
	if err := runCrossCompilePool(filepath.Join(repoRoot, "backend"), jobs, workers); err != nil {
		fmt.Fprintf(os.Stderr, "[cross-compile] %v\n", err)
		return 1
	}
	fmt.Print(i18n.T("cliRelease.release.crossDone", len(jobs), time.Since(t0).Seconds(), outRoot))
	return 0
}

func generateCrossCompileAssets(repoRoot, outRoot, version string) ([]byte, func(), error) {
	assetsDir := filepath.Join(outRoot, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		return nil, func() {}, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.mkdirAssetsFailed"), err)
	}
	pngBytes := foundation.BuildAppIconPNG(256)
	if _, err := pkgbuild.WriteFileIfChanged(filepath.Join(assetsDir, "MoteHalo.png"), pngBytes, 0o644); err != nil {
		return nil, func() {}, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.writePngFailed"), err)
	}
	icoBytes, err := foundation.EncodeAppIconICO(foundation.DefaultWindowsIconSizes)
	if err != nil {
		return nil, func() {}, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.encodeIcoFailed"), err)
	}
	if _, err := pkgbuild.WriteFileIfChanged(filepath.Join(assetsDir, "MoteHalo.ico"), icoBytes, 0o644); err != nil {
		return nil, func() {}, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.writeIcoFailed"), err)
	}
	icnsBytes, err := pkgbuild.EncodeICNSFromPNG(pngBytes)
	if err != nil {
		return nil, func() {}, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.encodeIcnsFailed"), err)
	}
	if _, err := pkgbuild.WriteFileIfChanged(filepath.Join(assetsDir, "MoteHalo.icns"), icnsBytes, 0o644); err != nil {
		return nil, func() {}, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.writeIcnsFailed"), err)
	}
	sysoPath := filepath.Join(repoRoot, "backend", "cmd", "motehalo-desktop", "rsrc_windows_amd64.syso")
	sysoBytes, err := foundation.BuildWindowsResourceSyso(version, "amd64")
	if err != nil {
		return nil, func() {}, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.buildSysoFailed"), err)
	}
	if err := os.WriteFile(sysoPath, sysoBytes, 0o644); err != nil {
		return nil, func() {}, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.writeSysoFailed"), err)
	}
	return icoBytes, func() { _ = os.Remove(sysoPath) }, nil
}

func planCrossCompileJobs(repoRoot, outRoot, version string, targets []crossCompileTarget, icoBytes []byte) ([]crossCompileBuildJob, error) {
	var jobs []crossCompileBuildJob
	for _, tgt := range targets {
		targetDir := filepath.Join(outRoot, tgt.ID)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.mkdirDirFailed", targetDir), err)
		}
		if tgt.GOOS == "windows" {
			_, _ = pkgbuild.WriteFileIfChanged(filepath.Join(targetDir, "MoteHalo.ico"), icoBytes, 0o644)
		}
		appLdflags := fmt.Sprintf("-s -w -X motehalo/backend/internal/core/foundation.BuildVersion=%s", version)
		if tgt.GUIWindows {
			appLdflags = fmt.Sprintf("-s -w -H=windowsgui -X motehalo/backend/internal/core/foundation.BuildVersion=%s", version)
		}
		if upFlags := pkgbuild.MygoUpdateLdflagsForTarget(repoRoot, tgt.ID); upFlags != "" {
			appLdflags += upFlags
		}
		cliLdflags := fmt.Sprintf("-s -w -X motehalo/backend/internal/core/foundation.BuildVersion=%s", version)
		jobs = append(jobs,
			crossCompileBuildJob{target: tgt, pkgPath: "./cmd/motehalo-desktop", outPath: filepath.Join(targetDir, tgt.AppOutName), ldflags: appLdflags, label: tgt.ID + "/desktop"},
			crossCompileBuildJob{target: tgt, pkgPath: "./cmd/motehalo-cli", outPath: filepath.Join(targetDir, tgt.CLIOutName), ldflags: cliLdflags, label: tgt.ID + "/cli"},
		)
		if tgt.ID == "windows-amd64" {
			legacyDir := filepath.Join(outRoot, "legacy-windows-amd64")
			if err := os.MkdirAll(legacyDir, 0o755); err != nil {
				return nil, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.mkdirDirFailed", legacyDir), err)
			}
			jobs = append(jobs, crossCompileBuildJob{
				target:  tgt,
				pkgPath: "./cmd/mote-forwarder",
				outPath: filepath.Join(legacyDir, "Mote.exe"),
				ldflags: "-s -w -H=windowsgui",
				label:   "windows-amd64/legacy-forwarder",
			})
		}
	}
	return jobs, nil
}

func resolveCrossCompileWorkers(requested int) int {
	if requested > 0 {
		return requested
	}
	workers := runtime.NumCPU()
	if workers > 4 {
		return 4
	}
	if workers < 2 {
		return 2
	}
	return workers
}

func runCrossCompilePool(backendDir string, jobs []crossCompileBuildJob, workers int) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch := make(chan crossCompileBuildJob, len(jobs))
	for _, j := range jobs {
		ch <- j
	}
	close(ch)

	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range ch {
				if ctx.Err() != nil {
					return
				}
				jStart := time.Now()
				env := map[string]string{"CGO_ENABLED": "0", "GOOS": j.target.GOOS, "GOARCH": j.target.GOARCH}
				if err := cliutil.RunStreamingContext(ctx, backendDir, env, "go", "build", "-trimpath", "-ldflags="+j.ldflags, "-o", j.outPath, j.pkgPath); err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("%s: %w", i18n.T("cliRelease.release.compileTargetFailed", j.label), err)
					}
					errMu.Unlock()
					cancel()
					return
				}
				fmt.Print(i18n.T("cliRelease.release.crossItemDone", j.label, time.Since(jStart).Seconds(), j.outPath))
			}
		}()
	}
	wg.Wait()
	return firstErr
}
