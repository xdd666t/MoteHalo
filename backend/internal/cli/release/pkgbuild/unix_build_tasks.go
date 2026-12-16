package pkgbuild

import (
	"mote/backend/internal/cli/cliutil"
	"mote/backend/internal/cli/release/changelog"
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var macOSDMGMutex sync.Mutex

// UnixBuildOptions 控制 macOS / Linux 多架构打包参数。
type UnixBuildOptions struct {
	Arch      string // arm64 | amd64（空则默认当前架构）
	SkipWeb   bool   // CI 复用已构建好的 web/dist 时跳过前端重复编译
	SkipBuild bool   // 复用已交叉编译好的二进制（CI 零 Go 打包 / 避免 deb/rpm/appimage 重复编译）
	SkipTarGz bool   // 跳过生成未上传的 dist/installer/Mote-*-linux-*.tar.gz
	ForceWeb  bool
}

func resolveBuildArch(explicit string, defaultArch string) string {
	a := strings.ToLower(strings.TrimSpace(explicit))
	switch a {
	case "arm64", "aarch64":
		return "arm64"
	case "amd64", "x64", "x86_64":
		return "amd64"
	default:
		if defaultArch != "" {
			return defaultArch
		}
		return runtime.GOARCH
	}
}

func ensureWebDistBuilt(repoRoot string, skipWeb bool, forceWeb bool) error {
	webDir := filepath.Join(repoRoot, "web")
	distDir := filepath.Join(webDir, "dist")
	if skipWeb {
		if !cliutil.FileExists(filepath.Join(distDir, "index.html")) {
			return fmt.Errorf("已指定 --skip-web 但缺少前端产物: %s", filepath.Join(distDir, "index.html"))
		}
		return nil
	}
	_ = forceWeb
	pnpmBin := cliutil.ResolveBinary("pnpm")
	if err := cliutil.RunStreaming(webDir, nil, pnpmBin, "build"); err != nil {
		return fmt.Errorf("Web 前端构建失败: %w", err)
	}
	return nil
}

func renderMacOSInfoPlist(version string) string {
	cleanVer := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if cleanVer == "" {
		cleanVer = "0.1.0"
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>zh_CN</string>
	<key>CFBundleExecutable</key>
	<string>Mote</string>
	<key>CFBundleIconFile</key>
	<string>Mote.icns</string>
	<key>CFBundleIdentifier</key>
	<string>io.github.xdd666t.mote</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>Mote</string>
	<key>CFBundleDisplayName</key>
	<string>Mote</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>%s</string>
	<key>CFBundleVersion</key>
	<string>%s</string>
	<key>LSMinimumSystemVersion</key>
	<string>13.0</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>LSUIElement</key>
	<false/>
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleURLName</key>
			<string>io.github.xdd666t.mote.deeplink</string>
			<key>CFBundleURLSchemes</key>
			<array>
				<string>mote</string>
				<string>zcode</string>
			</array>
		</dict>
	</array>
</dict>
</plist>
`, cleanVer, cleanVer)
}

func renderLinuxDesktopEntry(execPath string) string {
	execVal := strings.TrimSpace(execPath)
	if execVal == "" {
		execVal = "mote"
	}
	if !strings.Contains(execVal, "%u") && !strings.Contains(execVal, "%U") {
		execVal += " %u"
	}
	return "[Desktop Entry]\nType=Application\nName=Mote\nComment=本地高权限全能硬核工具箱\nExec=" + execVal + "\nIcon=mote\nTerminal=false\nCategories=Development;Utility;\nStartupWMClass=mote\nMimeType=x-scheme-handler/mote;x-scheme-handler/zcode;\n"
}

func renderDebianControl(version, goArch string) string {
	debArch := goArch
	if debArch == "x86_64" {
		debArch = "amd64"
	}
	cleanVer := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if cleanVer == "" {
		cleanVer = "0.1.0"
	}
	return fmt.Sprintf(`Package: mote
Version: %s
Section: utils
Priority: optional
Architecture: %s
Maintainer: Mote Contributors <noreply@github.com>
Depends: libgtk-3-0, libwebkit2gtk-4.1-0 | libwebkit2gtk-4.0-37, libsecret-1-0
Description: Mote 本地高权限全能硬核工具箱
 跨平台 AI 账号额度管理、本地 MCP 自动化与系统工具桌面端。
`, cleanVer, debArch)
}

func RenderHomebrewCask(version, arm64SHA, amd64SHA string) string {
	cleanVer := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if arm64SHA == "" {
		arm64SHA = "REPLACE_WITH_ARM64_DMG_SHA256"
	}
	if amd64SHA == "" {
		amd64SHA = "REPLACE_WITH_AMD64_DMG_SHA256"
	}
	return fmt.Sprintf(`cask "mote" do
  arch arm: "arm64", intel: "amd64"

  version "%s"
  sha256 arm:   "%s",
         intel: "%s"

  url "https://github.com/xdd666t/mote/releases/download/v#{version}/Mote-#{version}-darwin-#{arch}.dmg"
  name "Mote"
  desc "本地高权限全能硬核工具箱"
  homepage "https://github.com/xdd666t/mote"

  app "Mote.app"
  binary "#{appdir}/Mote.app/Contents/MacOS/mote-cli"
end
`, cleanVer, arm64SHA, amd64SHA)
}

func createTarGzFromDir(srcDir, outPath string) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gw, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		return err
	}
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()

	baseRoot := filepath.Dir(srcDir)
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(baseRoot, path)
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if d.IsDir() && !strings.HasSuffix(hdr.Name, "/") {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rf, err := os.Open(path)
		if err != nil {
			return err
		}
		defer rf.Close()
		_, err = io.Copy(tw, rf)
		return err
	})
}

// BuildMacOSApp 编译零 CGO macOS Mote.app 应用包（含伴生 mote-cli、web-dist 与 Info.plist），支持可选 codesign 钩子。
func BuildMacOSApp(repoRoot string, opts UnixBuildOptions) int {
	arch := resolveBuildArch(opts.Arch, "arm64")
	version, err := changelog.ReadVersionName(repoRoot)
	if err != nil || strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	if err := ensureWebDistBuilt(repoRoot, opts.SkipWeb, opts.ForceWeb); err != nil {
		fmt.Fprintf(os.Stderr, "[macos build-app] %v\n", err)
		return 1
	}

	appDir := filepath.Join(repoRoot, "dist", "macos-"+arch, "Mote.app")
	macOSDir := filepath.Join(appDir, "Contents", "MacOS")
	resDir := filepath.Join(appDir, "Contents", "Resources")
	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[macos build-app] 创建目录失败: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[macos build-app] 创建资源目录失败: %v\n", err)
		return 1
	}

	if err := prepareMacOSBinaries(repoRoot, macOSDir, arch, version, opts.SkipBuild); err != nil {
		fmt.Fprintf(os.Stderr, "[macos build-app] %v\n", err)
		return 1
	}
	if err := assembleMacOSAppResources(repoRoot, appDir, resDir, version); err != nil {
		fmt.Fprintf(os.Stderr, "[macos build-app] %v\n", err)
		return 1
	}
	if err := signMacOSAppBundle(repoRoot, appDir); err != nil {
		fmt.Fprintf(os.Stderr, "[macos build-app] %v\n", err)
		return 1
	}

	fmt.Printf("[macos build-app] 构建完成 (darwin/%s) -> %s\n", arch, appDir)
	return 0
}

func prepareMacOSBinaries(repoRoot, macOSDir, arch, version string, skipBuild bool) error {
	moteOut := filepath.Join(macOSDir, "Mote")
	cliOut := filepath.Join(macOSDir, "mote-cli")
	if skipBuild {
		if !cliutil.FileExists(moteOut) {
			crossDir := filepath.Join(repoRoot, "dist", "cross", "darwin-"+arch)
			if cliutil.FileExists(filepath.Join(crossDir, "Mote")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "Mote"), moteOut); err != nil {
					return fmt.Errorf("复制预编译 Mote 失败: %w", err)
				}
				_ = os.Chmod(moteOut, 0o755)
			}
			if cliutil.FileExists(filepath.Join(crossDir, "mote-cli")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "mote-cli"), cliOut); err != nil {
					return fmt.Errorf("复制预编译 mote-cli 失败: %w", err)
				}
				_ = os.Chmod(cliOut, 0o755)
			}
		}
		if !cliutil.FileExists(moteOut) {
			return fmt.Errorf("已指定 --skip-build 但缺少预编译二进制: %s", moteOut)
		}
		_ = os.Chmod(moteOut, 0o755)
		if cliutil.FileExists(cliOut) {
			_ = os.Chmod(cliOut, 0o755)
		}
		return nil
	}
	backendDir := filepath.Join(repoRoot, "backend")
	buildEnv := map[string]string{
		"CGO_ENABLED": "0",
		"GOOS":        "darwin",
		"GOARCH":      arch,
	}
	ldflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
	if upFlags := MygoUpdateLdflagsForTarget(repoRoot, "darwin-"+arch); upFlags != "" {
		ldflags += upFlags
	}
	if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+ldflags, "-o", moteOut, "./cmd/mote-desktop"); err != nil {
		return fmt.Errorf("编译 Mote 失败: %w", err)
	}
	cliLdflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
	if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+cliLdflags, "-o", cliOut, "./cmd/mote-cli"); err != nil {
		return fmt.Errorf("编译 mote-cli 失败: %w", err)
	}
	return nil
}

func assembleMacOSAppResources(repoRoot, appDir, resDir, version string) error {
	if _, err := SyncDirIncremental(filepath.Join(repoRoot, "web", "dist"), filepath.Join(resDir, "web-dist")); err != nil {
		return fmt.Errorf("同步 web-dist 失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Info.plist"), []byte(renderMacOSInfoPlist(version)), 0o644); err != nil {
		return fmt.Errorf("写入 Info.plist 失败: %w", err)
	}
	pngSrc := filepath.Join(repoRoot, "docs", "installer", "assets", "Mote.png")
	if pngBytes, rErr := os.ReadFile(pngSrc); rErr == nil {
		_ = os.WriteFile(filepath.Join(resDir, "Mote.png"), pngBytes, 0o644)
		prebuiltICNS := filepath.Join(repoRoot, "dist", "cross", "assets", "Mote.icns")
		if rawICNS, icnsReadErr := os.ReadFile(prebuiltICNS); icnsReadErr == nil && len(rawICNS) > 0 {
			_ = os.WriteFile(filepath.Join(resDir, "Mote.icns"), rawICNS, 0o644)
		} else if icnsErr := WriteICNSFromPNGFile(pngSrc, filepath.Join(resDir, "Mote.icns")); icnsErr != nil {
			fmt.Fprintf(os.Stderr, "[macos build-app] 警告：生成 Mote.icns 失败: %v\n", icnsErr)
		}
	}
	return nil
}

func signMacOSAppBundle(repoRoot, appDir string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	if identity := strings.TrimSpace(os.Getenv("APPLE_SIGN_IDENTITY")); identity != "" {
		if err := cliutil.RunStreaming(repoRoot, nil, "codesign", "--deep", "--force", "--options", "runtime", "--timestamp", "--sign", identity, appDir); err != nil {
			return fmt.Errorf("codesign 失败: %w", err)
		}
		return nil
	}
	// 无 Apple Developer ID 证书时执行 ad-hoc 签名，避免 Apple Silicon 直接拒绝执行未签名二进制
	_ = cliutil.RunStreaming(repoRoot, nil, "codesign", "--deep", "--force", "--sign", "-", appDir)
	return nil
}

// BuildMacOSDMG 组装 Mote.app 并打包为 DMG（macOS 原生 hdiutil）或跨平台 tar.gz，并输出 Homebrew Cask 模板。
func BuildMacOSDMG(repoRoot string, opts UnixBuildOptions) int {
	if code := BuildMacOSApp(repoRoot, opts); code != 0 {
		return code
	}
	arch := resolveBuildArch(opts.Arch, "arm64")
	version, _ := changelog.ReadVersionName(repoRoot)
	if strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	appDir := filepath.Join(repoRoot, "dist", "macos-"+arch, "Mote.app")
	instDir := filepath.Join(repoRoot, "dist", "installer")
	_ = os.MkdirAll(instDir, 0o755)

	if runtime.GOOS == "darwin" {
		dmgPath := filepath.Join(instDir, fmt.Sprintf("Mote-%s-darwin-%s.dmg", version, arch))
		_ = os.Remove(dmgPath)
		stageDir := filepath.Join(repoRoot, "dist", "macos-"+arch, "dmg-stage")
		_ = os.RemoveAll(stageDir)
		_ = os.MkdirAll(stageDir, 0o755)
		defer os.RemoveAll(stageDir)

		if err := cliutil.RunStreaming(repoRoot, nil, "cp", "-R", appDir, filepath.Join(stageDir, "Mote.app")); err != nil {
			fmt.Fprintf(os.Stderr, "[macos build-dmg] 复制 Mote.app 失败: %v\n", err)
			return 1
		}
		_ = os.Symlink("/Applications", filepath.Join(stageDir, "Applications"))
		dmgReadme := "Mote macOS 安装说明\n\n1. 将 Mote.app 拖入右侧 Applications 文件夹。\n2. 若本版本为社区未公证构建，首次打开提示“无法验证开发者”时，请在终端运行：\n   xattr -cr /Applications/Mote.app\n3. 伴生 CLI 位于：/Applications/Mote.app/Contents/MacOS/mote-cli\n"
		_ = os.WriteFile(filepath.Join(stageDir, "README-安装说明.txt"), []byte(dmgReadme), 0o644)
		macOSDMGMutex.Lock()
		hdiErr := runMacOSHdiutilCreate(repoRoot, stageDir, dmgPath)
		macOSDMGMutex.Unlock()
		if hdiErr != nil {
			fmt.Fprintf(os.Stderr, "[macos build-dmg] hdiutil 创建 DMG 失败: %v\n", hdiErr)
			return 1
		}
		if profile := strings.TrimSpace(os.Getenv("APPLE_NOTARY_PROFILE")); profile != "" {
			if err := cliutil.RunStreaming(repoRoot, nil, "xcrun", "notarytool", "submit", dmgPath, "--keychain-profile", profile, "--wait"); err != nil {
				fmt.Fprintf(os.Stderr, "[macos build-dmg] notarytool 公证失败: %v\n", err)
				return 1
			}
			_ = cliutil.RunStreaming(repoRoot, nil, "xcrun", "stapler", "staple", dmgPath)
		}
		fmt.Printf("[macos build-dmg] DMG 打包完成 -> %s\n", dmgPath)
	} else {
		tgzPath := filepath.Join(instDir, fmt.Sprintf("Mote-%s-darwin-%s.tar.gz", version, arch))
		if err := createTarGzFromDir(appDir, tgzPath); err != nil {
			fmt.Fprintf(os.Stderr, "[macos build-dmg] 归档 tar.gz 失败: %v\n", err)
			return 1
		}
		fmt.Printf("[macos build-dmg] 当前非 macOS 宿主，已输出应用包归档 -> %s\n", tgzPath)
	}

	macOSDMGMutex.Lock()
	caskPath := filepath.Join(instDir, "mote.rb")
	_, _ = WriteFileIfChanged(caskPath, []byte(RenderHomebrewCask(version, "", "")), 0o644)
	macOSDMGMutex.Unlock()
	return 0
}

func runMacOSHdiutilCreate(repoRoot, stageDir, dmgPath string) error {
	var lastErr error
	for attempt := 1; attempt <= 4; attempt++ {
		_ = os.Remove(dmgPath)
		lastErr = cliutil.RunStreaming(repoRoot, nil, "hdiutil", "create", "-volname", "Mote", "-srcfolder", stageDir, "-ov", "-format", "UDZO", dmgPath)
		if lastErr == nil {
			return nil
		}
		if attempt < 4 {
			fmt.Fprintf(os.Stderr, "[macos build-dmg] hdiutil 第 %d 次失败 (%v)，2s 后重试...\n", attempt, lastErr)
			time.Sleep(2 * time.Second)
		}
	}
	return lastErr
}
