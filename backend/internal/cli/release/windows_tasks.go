package release

import (
	"mote/backend/internal/cli/arch"
	"mote/backend/internal/cli/cliutil"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/core/foundation"
)

// WindowsBuildOptions 定义桌面端 EXE 与安装包构建选项。
type WindowsBuildOptions struct {
	SkipTests   bool
	SkipWeb     bool   // 复用已构建好的 web/dist（CI 零 Node/pnpm 打包）
	SkipBuild   bool   // 复用已交叉编译好的 dist/windows/Mote.exe（CI 零 Go 打包）
	ForceWeb    bool
	Compression string // fast | normal | max（空默认 normal）
}

func buildStopProcessesInRootScript(targetRoot string) string {
	cleaned := strings.TrimSpace(targetRoot)
	if cleaned != "" {
		if absTarget, err := filepath.Abs(cleaned); err == nil {
			cleaned = absTarget
		}
	}
	escaped := strings.ReplaceAll(cleaned, "'", "''")
	return fmt.Sprintf(
		`$root = [System.IO.Path]::GetFullPath('%s').TrimEnd('\', '/') + '\'; Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath -and $_.ExecutablePath.StartsWith($root, [System.StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }`,
		escaped,
	)
}

// StopMoteProcesses 清理运行中的 Mote.exe 进程，避免打包或安装时文件占用。
// 当 targetRoot 非空时，仅清理可执行文件位于该目录树下的进程，避免误杀其他目录中正常运行的安装版实例。
func StopMoteProcesses(targetRoot string) int {
	cleanedTarget := strings.TrimSpace(targetRoot)
	if cleanedTarget != "" {
		if absTarget, err := filepath.Abs(cleanedTarget); err == nil {
			cleanedTarget = absTarget
		}
	}
	if runtime.GOOS != "windows" {
		pattern := "Mote"
		if cleanedTarget != "" {
			pattern = cleanedTarget
		}
		_, _ = cliutil.RunCapture("", nil, "pkill", "-f", pattern)
		return 0
	}
	if killed := stopMoteProcessesNative(cleanedTarget); killed >= 0 {
		if killed > 0 {
			time.Sleep(200 * time.Millisecond)
			if cleanedTarget != "" {
				fmt.Printf("[windows] 已清理目录 %s 下的 %d 个 Mote 进程\n", cleanedTarget, killed)
			} else {
				fmt.Printf("[windows] 已清理 %d 个运行中的 Mote.exe 进程\n", killed)
			}
		}
		return 0
	}
	if cleanedTarget != "" {
		psScript := buildStopProcessesInRootScript(cleanedTarget)
		_, _ = cliutil.RunCapture("", nil, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", psScript)
		time.Sleep(200 * time.Millisecond)
		fmt.Printf("[windows] 已清理目录 %s 下的 Mote 进程\n", cleanedTarget)
		return 0
	}
	_, _ = cliutil.RunCapture("", nil, "taskkill", "/F", "/IM", "Mote.exe", "/T")
	time.Sleep(200 * time.Millisecond)
	return 0
}

// GenerateAppIcon 纯 Go 生成 docs/installer/assets/Mote.png、Mote.ico 及桌面端 PE 资源 (.syso)。
func GenerateAppIcon(repoRoot string) int {
	assetsDir := filepath.Join(repoRoot, "docs", "installer", "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[generate-icon] 创建目录失败: %v\n", err)
		return 1
	}

	pngPath := filepath.Join(assetsDir, "Mote.png")
	icoPath := filepath.Join(assetsDir, "Mote.ico")

	if _, err := WriteFileIfChanged(pngPath, foundation.BuildAppIconPNG(256), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[generate-icon] 写入 PNG 失败: %v\n", err)
		return 1
	}
	icoBytes, err := foundation.EncodeAppIconICO(foundation.DefaultWindowsIconSizes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[generate-icon] ICO 编码失败: %v\n", err)
		return 1
	}
	if _, err := WriteFileIfChanged(icoPath, icoBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[generate-icon] 写入 ICO 失败: %v\n", err)
		return 1
	}

	version, verErr := ReadVersionName(repoRoot)
	if verErr != nil || strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	sysoPath := filepath.Join(repoRoot, "backend", "cmd", "mote-desktop", "rsrc_windows_amd64.syso")
	sysoBytes, err := foundation.BuildWindowsResourceSyso(version, "amd64")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[generate-icon] 构建 Windows PE 资源 (.syso) 失败: %v\n", err)
		return 1
	}
	if _, err := WriteFileIfChanged(sysoPath, sysoBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[generate-icon] 写入 Windows PE 资源 (.syso) 失败: %v\n", err)
		return 1
	}

	fmt.Printf("[generate-icon] 已生成应用图标与内嵌资源:\n  - %s\n  - %s\n  - %s\n", pngPath, icoPath, sysoPath)
	return 0
}

// RefreshWindowsShellIconCache 通知 Windows Shell 刷新可执行文件与任务栏图标缓存（无头 CI 环境跳过）。
func RefreshWindowsShellIconCache() {
	if runtime.GOOS != "windows" || strings.TrimSpace(os.Getenv("CI")) != "" || strings.TrimSpace(os.Getenv("GITHUB_ACTIONS")) != "" {
		return
	}
	_, _ = cliutil.RunCapture("", nil, "ie4uinit.exe", "-show")
}

// BuildWindowsExe 编译前端静态资源与零 CGO Windows 单文件 EXE，并执行 --smoke-verify 冒烟验证。
func BuildWindowsExe(repoRoot string) int {
	return BuildWindowsExeWithOptions(repoRoot, WindowsBuildOptions{})
}

// BuildWindowsExeWithOptions 按指定构建选项并行编译前端与零 CGO Windows 桌面端 EXE、增量同步 web-dist 并执行冒烟验证。
func BuildWindowsExeWithOptions(repoRoot string, opts WindowsBuildOptions) int {
	cliutil.SetupToolPaths(repoRoot)
	t0 := time.Now()
	webDir := filepath.Join(repoRoot, "web")
	backendDir := filepath.Join(repoRoot, "backend")
	distDir := filepath.Join(repoRoot, "dist", "windows")
	webDistTarget := filepath.Join(distDir, "web-dist")
	exeOut := filepath.Join(distDir, "Mote.exe")

	fmt.Println("==> 1/3 并行执行架构门禁、Web 前端构建（支持源码指纹缓存）与零 CGO Go 桌面端编译")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		wg          sync.WaitGroup
		archCode    int
		webCode     int
		goCode      int
		archDur     time.Duration
		webDur      time.Duration
		goDur       time.Duration
		webCacheHit bool
	)

	if !opts.SkipTests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			archCode = arch.RunArchCheck(repoRoot)
			archDur = time.Since(start)
			if archCode != 0 {
				cancel()
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		start := time.Now()
		if opts.SkipWeb {
			if !cliutil.FileExists(filepath.Join(webDir, "dist", "index.html")) {
				fmt.Fprintf(os.Stderr, "[build-exe] 已指定 --skip-web 但缺少前端产物: %s\n", filepath.Join(webDir, "dist", "index.html"))
				webCode = 1
				webDur = time.Since(start)
				cancel()
				return
			}
			webCacheHit = true
			webDur = time.Since(start)
			fmt.Printf("[build-exe] 复用外部预构建 web/dist，跳过 pnpm build (%.2fs)\n", webDur.Seconds())
			return
		}
		sourceHash, hit, hashErr := CheckWebBuildCache(webDir)
		if hashErr == nil && hit && !opts.ForceWeb {
			webCacheHit = true
			webDur = time.Since(start)
			fmt.Printf("[build-exe] Web 源码未变更，命中缓存跳过 pnpm build (%.2fs)\n", webDur.Seconds())
			return
		}
		if ctx.Err() != nil {
			webDur = time.Since(start)
			return
		}
		webEnv := map[string]string{"UV_THREADPOOL_SIZE": "16"}
		if err := cliutil.RunStreamingContext(ctx, webDir, webEnv, "pnpm", "build"); err != nil {
			if ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "[build-exe] 前端构建失败: %v\n", err)
			}
			webCode = 1
			webDur = time.Since(start)
			cancel()
			return
		}
		if err := WriteWebBuildStamp(webDir, sourceHash); err != nil {
			fmt.Fprintf(os.Stderr, "[build-exe] 提示: 写入前端构建缓存戳失败: %v\n", err)
		}
		webDur = time.Since(start)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		start := time.Now()
		if opts.SkipBuild {
			if !cliutil.FileExists(exeOut) {
				fmt.Fprintf(os.Stderr, "[build-exe] 已指定 --skip-build 但缺少预编译二进制: %s\n", exeOut)
				goCode = 1
				goDur = time.Since(start)
				cancel()
				return
			}
			icoSrc := filepath.Join(repoRoot, "docs", "installer", "assets", "Mote.ico")
			if rawIcon, readErr := os.ReadFile(icoSrc); readErr == nil {
				_, _ = WriteFileIfChanged(filepath.Join(distDir, "Mote.ico"), rawIcon, 0o644)
			}
			goDur = time.Since(start)
			fmt.Printf("[build-exe] 复用预编译 Windows 二进制，跳过 Go 编译 (%.2fs)\n", goDur.Seconds())
			return
		}
		if code := GenerateAppIcon(repoRoot); code != 0 {
			goCode = code
			goDur = time.Since(start)
			cancel()
			return
		}
		sysoPath := filepath.Join(backendDir, "cmd", "mote-desktop", "rsrc_windows_amd64.syso")
		defer func() {
			_ = os.Remove(sysoPath)
		}()

		StopMoteProcesses(distDir)
		if err := os.MkdirAll(distDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "[build-exe] 创建输出目录失败: %v\n", err)
			goCode = 1
			goDur = time.Since(start)
			cancel()
			return
		}
		if ctx.Err() != nil {
			goDur = time.Since(start)
			return
		}
		version, verErr := ReadVersionName(repoRoot)
		if verErr != nil || strings.TrimSpace(version) == "" {
			version = "0.1.0"
		}
		ldflags := fmt.Sprintf("-s -w -H=windowsgui -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
		if mygoFlags := mygoUpdateLdflags(repoRoot); mygoFlags != "" {
			ldflags += mygoFlags
		} else {
			fmt.Fprintln(os.Stderr, "[build-exe] 提示: mygo.config.ts 尚未配置 updates.publicKey，本次产物自更新将处于未启用态（运行 `mote-cli release keygen` 即可启用）")
		}

		buildEnv := map[string]string{"CGO_ENABLED": "0"}
		if err := cliutil.RunStreamingContext(ctx, backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+ldflags, "-o", exeOut, "./cmd/mote-desktop"); err != nil {
			if ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "[build-exe] Go 编译失败: %v\n", err)
			}
			goCode = 1
			goDur = time.Since(start)
			cancel()
			return
		}

		// 同步编译伴生控制台工具 mote-cli.exe（供自动化脚本与本机 stdio MCP 接入复用）
		cliOut := filepath.Join(distDir, "mote-cli.exe")
		cliLdflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
		if err := cliutil.RunStreamingContext(ctx, backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+cliLdflags, "-o", cliOut, "./cmd/mote-cli"); err != nil {
			if ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "[build-exe] mote-cli 编译失败: %v\n", err)
			}
			goCode = 1
			goDur = time.Since(start)
			cancel()
			return
		}

		icoSrc := filepath.Join(repoRoot, "docs", "installer", "assets", "Mote.ico")
		if rawIcon, readErr := os.ReadFile(icoSrc); readErr == nil {
			_, _ = WriteFileIfChanged(filepath.Join(distDir, "Mote.ico"), rawIcon, 0o644)
		}
		goDur = time.Since(start)
	}()

	wg.Wait()
	if archCode != 0 {
		return archCode
	}
	if webCode != 0 {
		return webCode
	}
	if goCode != 0 {
		return goCode
	}

	fmt.Println("==> 2/3 增量同步旁置前端静态资源 (web-dist)")
	tSync := time.Now()
	syncStats, err := SyncDirIncremental(filepath.Join(webDir, "dist"), webDistTarget)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[build-exe] 同步前端产物失败: %v\n", err)
		return 1
	}
	syncDur := time.Since(tSync)
	fmt.Printf("[build-exe] web-dist 同步完成 (%.2fs: 复制 %d, 跳过 %d, 清理 %d)\n", syncDur.Seconds(), syncStats.Copied, syncStats.Skipped, syncStats.Removed)
	RefreshWindowsShellIconCache()

	fmt.Println("==> 3/3 执行打包冒烟自检 (--smoke-verify)")
	tSmoke := time.Now()
	smokeDataDir, err := os.MkdirTemp("", "mote-smoke-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[build-exe] 创建临时自检目录失败: %v\n", err)
		return 1
	}
	defer os.RemoveAll(smokeDataDir)

	res, err := cliutil.RunCapture(
		distDir,
		nil,
		exeOut,
		"--addr", "127.0.0.1:0",
		"--data-dir", smokeDataDir,
		"--static-dir", webDistTarget,
		"--smoke-verify",
	)
	if err != nil || !strings.Contains(res.Stdout, "MOTE_SMOKE_OK") {
		fmt.Fprintf(os.Stderr, "[build-exe] 冒烟自检失败: err=%v, stdout=%s, stderr=%s\n", err, res.Stdout, res.Stderr)
		return 1
	}
	if runtime.GOOS == "windows" {
		if !strings.Contains(res.Stdout, `"vaultProtection":"windows-dpapi"`) {
			fmt.Fprintf(os.Stderr, "[build-exe] 冒烟自检失败: SecretVault 未启用 Windows DPAPI 保护: %s\n", res.Stdout)
			return 1
		}
		vaultKeyBytes, vkErr := os.ReadFile(filepath.Join(smokeDataDir, "vault.key"))
		if vkErr != nil || !strings.HasPrefix(strings.TrimSpace(string(vaultKeyBytes)), "dpapi:v1:") {
			fmt.Fprintf(os.Stderr, "[build-exe] 冒烟自检失败: vault.key 未使用 dpapi:v1: 封装 (err=%v)\n", vkErr)
			return 1
		}
	}
	smokeDur := time.Since(tSmoke)
	webModeLabel := "rebuild"
	if webCacheHit {
		webModeLabel = "cached"
	}
	fmt.Printf("[build-exe] 打包与冒烟自检通过 (总计 %.2fs | arch=%.2fs web[%s]=%.2fs go=%.2fs sync=%.2fs smoke=%.2fs) -> %s\n%s\n",
		time.Since(t0).Seconds(), archDur.Seconds(), webModeLabel, webDur.Seconds(), goDur.Seconds(), syncDur.Seconds(), smokeDur.Seconds(), exeOut, strings.TrimSpace(res.Stdout))
	return 0
}

func resolveInnoCompression(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "fast":
		return "lzma2/fast"
	case "max", "ultra":
		return "lzma2"
	case "", "normal":
		return "lzma2/normal"
	default:
		return strings.TrimSpace(mode)
	}
}

func resolveInnoThreads() int {
	n := runtime.NumCPU()
	if n > 8 {
		return 8
	}
	if n < 2 {
		return 2
	}
	return n
}

func findInnoSetupCompiler() string {
	if envPath := strings.TrimSpace(os.Getenv("ISCC_EXE")); envPath != "" && cliutil.FileExists(envPath) {
		return envPath
	}
	if p, err := exec.LookPath("ISCC.exe"); err == nil {
		return p
	}
	if p, err := exec.LookPath("iscc"); err == nil {
		return p
	}
	candidates := []string{
		`C:\Program Files (x86)\Inno Setup 6\ISCC.exe`,
		`C:\Program Files\Inno Setup 6\ISCC.exe`,
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		candidates = append([]string{filepath.Join(localAppData, "Programs", "Inno Setup 6", "ISCC.exe")}, candidates...)
	}
	for _, c := range candidates {
		if cliutil.FileExists(c) {
			return c
		}
	}
	return ""
}

// BuildWindowsInstaller 编译桌面端可执行文件并使用 Inno Setup 6 打包生成 Windows 测试/发布安装包。
func BuildWindowsInstaller(repoRoot string, opts WindowsBuildOptions) int {
	cliutil.SetupToolPaths(repoRoot)
	if runtime.GOOS != "windows" {
		fmt.Fprintln(os.Stderr, "[build-installer] Windows 安装包编译仅支持在 Windows 环境下运行")
		return 1
	}

	if code := BuildWindowsExeWithOptions(repoRoot, opts); code != 0 {
		return code
	}
	return runInnoSetupInstaller(repoRoot, opts.Compression)
}

func runInnoSetupInstaller(repoRoot string, compression string) int {
	version, err := ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[build-installer] %v\n", err)
		return 1
	}

	appDir := filepath.Join(repoRoot, "dist", "windows")
	exePath := filepath.Join(appDir, "Mote.exe")
	if !cliutil.FileExists(exePath) {
		fmt.Fprintf(os.Stderr, "[build-installer] 缺少桌面可执行文件: %s\n", exePath)
		return 1
	}

	iscc := findInnoSetupCompiler()
	if iscc == "" {
		fmt.Println("[build-installer] 未检测到 Inno Setup 6，尝试通过 winget 安装 JRSoftware.InnoSetup...")
		_ = cliutil.RunStreaming("", nil, "winget", "install", "--id", "JRSoftware.InnoSetup", "-e", "--silent", "--accept-package-agreements", "--accept-source-agreements")
		iscc = findInnoSetupCompiler()
	}
	if iscc == "" {
		fmt.Fprintln(os.Stderr, "[build-installer] 未找到 Inno Setup 编译器 (ISCC.exe)，请安装 Inno Setup 6 或设置 ISCC_EXE 环境变量")
		return 1
	}

	outDir := filepath.Join(repoRoot, "dist", "installer")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[build-installer] 创建输出目录失败: %v\n", err)
		return 1
	}
	tInstaller := time.Now()
	issPath := filepath.Join(repoRoot, "docs", "scripts", "windows", "mote.iss")
	iconPath := filepath.Join(repoRoot, "docs", "installer", "assets", "Mote.ico")
	outputBaseName := fmt.Sprintf("Mote-Setup-%s", version)
	compressionMode := resolveInnoCompression(compression)
	compressionThreads := resolveInnoThreads()

	args := []string{
		fmt.Sprintf("/DMyAppVersion=%s", version),
		fmt.Sprintf("/DAppDir=%s", appDir),
		fmt.Sprintf("/DOutputDir=%s", outDir),
		fmt.Sprintf("/DSetupIconFile=%s", iconPath),
		fmt.Sprintf("/DOutputBaseName=%s", outputBaseName),
		fmt.Sprintf("/DCompressionMode=%s", compressionMode),
		fmt.Sprintf("/DCompressionThreads=%d", compressionThreads),
		issPath,
	}
	fmt.Printf("[build-installer] 调用 ISCC 编译安装包 (%s, v%s, compression=%s, threads=%d)...\n", outputBaseName, version, compressionMode, compressionThreads)
	if err := cliutil.RunStreaming(repoRoot, nil, iscc, args...); err != nil {
		fmt.Fprintf(os.Stderr, "[build-installer] ISCC 编译失败: %v\n", err)
		return 1
	}

	expectedInstaller := filepath.Join(outDir, outputBaseName+".exe")
	if !cliutil.FileExists(expectedInstaller) {
		fmt.Fprintf(os.Stderr, "[build-installer] 未找到生成的安装包: %s\n", expectedInstaller)
		return 1
	}

	docsInstallerDir := filepath.Join(repoRoot, "docs", "installer")
	_ = os.MkdirAll(docsInstallerDir, 0o755)
	docsInstallerPath := filepath.Join(docsInstallerDir, fmt.Sprintf("Mote_setup_%s.exe", version))
	if err := cliutil.CopyFile(expectedInstaller, docsInstallerPath); err != nil {
		fmt.Fprintf(os.Stderr, "[build-installer] 同步安装包至 docs/installer 失败: %v\n", err)
		return 1
	}

	hash, _ := cliutil.Sha256File(expectedInstaller)
	sizeMB := 0.0
	if st, statErr := os.Stat(expectedInstaller); statErr == nil {
		sizeMB = float64(st.Size()) / (1024 * 1024)
	}
	fmt.Printf("[build-installer] 安装包生成成功 (ISCC %.2fs, %.2f MB):\n  - %s\n  - %s (已由 .gitignore 忽略)\n  - SHA256=%s\n", time.Since(tInstaller).Seconds(), sizeMB, expectedInstaller, docsInstallerPath, hash)
	return 0
}
