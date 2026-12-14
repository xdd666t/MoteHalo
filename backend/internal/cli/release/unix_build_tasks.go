package release

import (
	"mote/backend/internal/cli/cliutil"
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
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
	if !forceWeb && cliutil.FileExists(filepath.Join(distDir, "index.html")) {
		// 默认执行完整 pnpm build，保证打包产物与最新前端源码一致
	}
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

func renderHomebrewCask(version, arm64SHA, amd64SHA string) string {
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
	version, err := ReadVersionName(repoRoot)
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

	moteOut := filepath.Join(macOSDir, "Mote")
	cliOut := filepath.Join(macOSDir, "mote-cli")
	if opts.SkipBuild {
		if !cliutil.FileExists(moteOut) {
			crossDir := filepath.Join(repoRoot, "dist", "cross", "darwin-"+arch)
			if cliutil.FileExists(filepath.Join(crossDir, "Mote")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "Mote"), moteOut); err != nil {
					fmt.Fprintf(os.Stderr, "[macos build-app] 复制预编译 Mote 失败: %v\n", err)
					return 1
				}
				_ = os.Chmod(moteOut, 0o755)
			}
			if cliutil.FileExists(filepath.Join(crossDir, "mote-cli")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "mote-cli"), cliOut); err != nil {
					fmt.Fprintf(os.Stderr, "[macos build-app] 复制预编译 mote-cli 失败: %v\n", err)
					return 1
				}
				_ = os.Chmod(cliOut, 0o755)
			}
		}
		if !cliutil.FileExists(moteOut) {
			fmt.Fprintf(os.Stderr, "[macos build-app] 已指定 --skip-build 但缺少预编译二进制: %s\n", moteOut)
			return 1
		}
		_ = os.Chmod(moteOut, 0o755)
		if cliutil.FileExists(cliOut) {
			_ = os.Chmod(cliOut, 0o755)
		}
	} else {
		backendDir := filepath.Join(repoRoot, "backend")
		buildEnv := map[string]string{
			"CGO_ENABLED": "0",
			"GOOS":        "darwin",
			"GOARCH":      arch,
		}
		ldflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
		if upFlags := mygoUpdateLdflagsForTarget(repoRoot, "darwin-"+arch); upFlags != "" {
			ldflags += upFlags
		}
		if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+ldflags, "-o", moteOut, "./cmd/mote-desktop"); err != nil {
			fmt.Fprintf(os.Stderr, "[macos build-app] 编译 Mote 失败: %v\n", err)
			return 1
		}
		cliLdflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
		if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+cliLdflags, "-o", cliOut, "./cmd/mote-cli"); err != nil {
			fmt.Fprintf(os.Stderr, "[macos build-app] 编译 mote-cli 失败: %v\n", err)
			return 1
		}
	}

	if _, err := SyncDirIncremental(filepath.Join(repoRoot, "web", "dist"), filepath.Join(resDir, "web-dist")); err != nil {
		fmt.Fprintf(os.Stderr, "[macos build-app] 同步 web-dist 失败: %v\n", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Info.plist"), []byte(renderMacOSInfoPlist(version)), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[macos build-app] 写入 Info.plist 失败: %v\n", err)
		return 1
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

	if runtime.GOOS == "darwin" {
		if identity := strings.TrimSpace(os.Getenv("APPLE_SIGN_IDENTITY")); identity != "" {
			if err := cliutil.RunStreaming(repoRoot, nil, "codesign", "--deep", "--force", "--options", "runtime", "--timestamp", "--sign", identity, appDir); err != nil {
				fmt.Fprintf(os.Stderr, "[macos build-app] codesign 失败: %v\n", err)
				return 1
			}
		} else {
			// 无 Apple Developer ID 证书时执行 ad-hoc 签名，避免 Apple Silicon 直接拒绝执行未签名二进制
			_ = cliutil.RunStreaming(repoRoot, nil, "codesign", "--deep", "--force", "--sign", "-", appDir)
		}
	}

	fmt.Printf("[macos build-app] 构建完成 (darwin/%s) -> %s\n", arch, appDir)
	return 0
}

// BuildMacOSDMG 组装 Mote.app 并打包为 DMG（macOS 原生 hdiutil）或跨平台 tar.gz，并输出 Homebrew Cask 模板。
func BuildMacOSDMG(repoRoot string, opts UnixBuildOptions) int {
	if code := BuildMacOSApp(repoRoot, opts); code != 0 {
		return code
	}
	arch := resolveBuildArch(opts.Arch, "arm64")
	version, _ := ReadVersionName(repoRoot)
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
		hdiErr := cliutil.RunStreaming(repoRoot, nil, "hdiutil", "create", "-volname", "Mote", "-srcfolder", stageDir, "-ov", "-format", "UDZO", dmgPath)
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
	_, _ = WriteFileIfChanged(caskPath, []byte(renderHomebrewCask(version, "", "")), 0o644)
	macOSDMGMutex.Unlock()
	return 0
}

// BuildLinuxBin 编译零 CGO Linux 二进制（mote + mote-cli + web-dist）并输出 tar.gz 便携包。
func BuildLinuxBin(repoRoot string, opts UnixBuildOptions) int {
	arch := resolveBuildArch(opts.Arch, "amd64")
	version, err := ReadVersionName(repoRoot)
	if err != nil || strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	if err := ensureWebDistBuilt(repoRoot, opts.SkipWeb, opts.ForceWeb); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-bin] %v\n", err)
		return 1
	}

	outDir := filepath.Join(repoRoot, "dist", "linux-"+arch)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-bin] 创建目录失败: %v\n", err)
		return 1
	}
	moteOut := filepath.Join(outDir, "mote")
	cliOut := filepath.Join(outDir, "mote-cli")
	if opts.SkipBuild {
		if !cliutil.FileExists(moteOut) {
			crossDir := filepath.Join(repoRoot, "dist", "cross", "linux-"+arch)
			if cliutil.FileExists(filepath.Join(crossDir, "mote")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "mote"), moteOut); err != nil {
					fmt.Fprintf(os.Stderr, "[linux build-bin] 复制预编译 mote 失败: %v\n", err)
					return 1
				}
			}
			if cliutil.FileExists(filepath.Join(crossDir, "mote-cli")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "mote-cli"), cliOut); err != nil {
					fmt.Fprintf(os.Stderr, "[linux build-bin] 复制预编译 mote-cli 失败: %v\n", err)
					return 1
				}
			}
		}
		if !cliutil.FileExists(moteOut) {
			fmt.Fprintf(os.Stderr, "[linux build-bin] 已指定 --skip-build 但缺少预编译二进制: %s\n", moteOut)
			return 1
		}
		_ = os.Chmod(moteOut, 0o755)
		if cliutil.FileExists(cliOut) {
			_ = os.Chmod(cliOut, 0o755)
		}
	} else {
		backendDir := filepath.Join(repoRoot, "backend")
		buildEnv := map[string]string{
			"CGO_ENABLED": "0",
			"GOOS":        "linux",
			"GOARCH":      arch,
		}
		ldflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
		if upFlags := mygoUpdateLdflagsForTarget(repoRoot, "linux-"+arch); upFlags != "" {
			ldflags += upFlags
		}
		if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+ldflags, "-o", moteOut, "./cmd/mote-desktop"); err != nil {
			fmt.Fprintf(os.Stderr, "[linux build-bin] 编译 mote 失败: %v\n", err)
			return 1
		}
		cliLdflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
		if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+cliLdflags, "-o", cliOut, "./cmd/mote-cli"); err != nil {
			fmt.Fprintf(os.Stderr, "[linux build-bin] 编译 mote-cli 失败: %v\n", err)
			return 1
		}
	}
	if _, err := SyncDirIncremental(filepath.Join(repoRoot, "web", "dist"), filepath.Join(outDir, "web-dist")); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-bin] 同步 web-dist 失败: %v\n", err)
		return 1
	}
	if pngBytes, rErr := os.ReadFile(filepath.Join(repoRoot, "docs", "installer", "assets", "Mote.png")); rErr == nil {
		_ = os.WriteFile(filepath.Join(outDir, "mote.png"), pngBytes, 0o644)
	}
	_ = os.WriteFile(filepath.Join(outDir, "mote.desktop"), []byte(renderLinuxDesktopEntry("mote")), 0o644)

	if !opts.SkipTarGz {
		tgzPath := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("Mote-%s-linux-%s.tar.gz", version, arch))
		if err := createTarGzFromDir(outDir, tgzPath); err != nil {
			fmt.Fprintf(os.Stderr, "[linux build-bin] 打包 tar.gz 失败: %v\n", err)
			return 1
		}
		fmt.Printf("[linux build-bin] 构建完成 (linux/%s) -> %s\n", arch, tgzPath)
		return 0
	}
	fmt.Printf("[linux build-bin] 产物就绪 (linux/%s) -> %s\n", arch, outDir)
	return 0
}

// BuildLinuxDeb 构建 Debian / Ubuntu .deb 安装包（依赖 dpkg-deb）。
func BuildLinuxDeb(repoRoot string, opts UnixBuildOptions) int {
	if !opts.SkipBuild {
		if code := BuildLinuxBin(repoRoot, opts); code != 0 {
			return code
		}
	}
	arch := resolveBuildArch(opts.Arch, "amd64")
	version, _ := ReadVersionName(repoRoot)
	if strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	srcDir := filepath.Join(repoRoot, "dist", "linux-"+arch)
	stageDir := filepath.Join(repoRoot, "dist", "deb-stage-"+arch)
	_ = os.RemoveAll(stageDir)
	defer os.RemoveAll(stageDir)

	optDir := filepath.Join(stageDir, "opt", "mote")
	binDir := filepath.Join(stageDir, "usr", "bin")
	appsDir := filepath.Join(stageDir, "usr", "share", "applications")
	iconDir := filepath.Join(stageDir, "usr", "share", "icons", "hicolor", "256x256", "apps")
	ctrlDir := filepath.Join(stageDir, "DEBIAN")
	for _, d := range []string{optDir, binDir, appsDir, iconDir, ctrlDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "[linux build-deb] 创建暂存目录失败: %v\n", err)
			return 1
		}
	}
	if _, err := SyncDirIncremental(srcDir, optDir); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-deb] 复制产物失败: %v\n", err)
		return 1
	}
	_ = os.Chmod(filepath.Join(optDir, "mote"), 0o755)
	_ = os.Chmod(filepath.Join(optDir, "mote-cli"), 0o755)
	_ = os.WriteFile(filepath.Join(binDir, "mote"), []byte("#!/bin/sh\nexec /opt/mote/mote \"$@\"\n"), 0o755)
	_ = os.WriteFile(filepath.Join(binDir, "mote-cli"), []byte("#!/bin/sh\nexec /opt/mote/mote-cli \"$@\"\n"), 0o755)
	_ = os.WriteFile(filepath.Join(appsDir, "mote.desktop"), []byte(renderLinuxDesktopEntry("/usr/bin/mote")), 0o644)
	if pngBytes, rErr := os.ReadFile(filepath.Join(srcDir, "mote.png")); rErr == nil {
		_ = os.WriteFile(filepath.Join(iconDir, "mote.png"), pngBytes, 0o644)
	}
	_ = os.WriteFile(filepath.Join(ctrlDir, "control"), []byte(renderDebianControl(version, arch)), 0o644)

	dpkgDeb, err := exec.LookPath("dpkg-deb")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-deb] 未找到 dpkg-deb（请在 Ubuntu/Debian Runner 上执行 build-deb）\n")
		return 1
	}
	debPath := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("mote_%s_%s.deb", version, arch))
	_ = os.MkdirAll(filepath.Dir(debPath), 0o755)
	if err := cliutil.RunStreaming(repoRoot, nil, dpkgDeb, "--build", "--root-owner-group", stageDir, debPath); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-deb] dpkg-deb 构建失败: %v\n", err)
		return 1
	}
	fmt.Printf("[linux build-deb] DEB 打包完成 -> %s\n", debPath)
	return 0
}

// BuildLinuxAppImage 组装标准 Mote.AppDir 并调用 appimagetool 生成 AppImage。
func BuildLinuxAppImage(repoRoot string, opts UnixBuildOptions) int {
	if !opts.SkipBuild {
		if code := BuildLinuxBin(repoRoot, opts); code != 0 {
			return code
		}
	}
	arch := resolveBuildArch(opts.Arch, "amd64")
	version, _ := ReadVersionName(repoRoot)
	if strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	srcDir := filepath.Join(repoRoot, "dist", "linux-"+arch)
	appDir := filepath.Join(repoRoot, "dist", "Mote-"+arch+".AppDir")
	_ = os.RemoveAll(appDir)
	binDir := filepath.Join(appDir, "usr", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-appimage] 创建 AppDir 失败: %v\n", err)
		return 1
	}
	if _, err := SyncDirIncremental(srcDir, binDir); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-appimage] 复制产物失败: %v\n", err)
		return 1
	}
	_ = os.Chmod(filepath.Join(binDir, "mote"), 0o755)
	_ = os.Chmod(filepath.Join(binDir, "mote-cli"), 0o755)
	_ = os.WriteFile(filepath.Join(appDir, "AppRun"), []byte("#!/bin/sh\nHERE=\"$(dirname \"$(readlink -f \"$0\")\")\"\nexec \"$HERE/usr/bin/mote\" \"$@\"\n"), 0o755)
	_ = os.WriteFile(filepath.Join(appDir, "mote.desktop"), []byte(renderLinuxDesktopEntry("mote")), 0o644)
	if pngBytes, rErr := os.ReadFile(filepath.Join(srcDir, "mote.png")); rErr == nil {
		_ = os.WriteFile(filepath.Join(appDir, "mote.png"), pngBytes, 0o644)
	}

	tool, err := exec.LookPath("appimagetool")
	if err != nil {
		fmt.Printf("[linux build-appimage] 已生成标准 AppDir -> %s（安装 appimagetool 后可直接封包为 .AppImage）\n", appDir)
		return 0
	}
	outImg := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("Mote-%s-linux-%s.AppImage", version, arch))
	_ = os.MkdirAll(filepath.Dir(outImg), 0o755)
	appImgEnv := map[string]string{}
	if strings.TrimSpace(os.Getenv("ARCH")) == "" {
		if arch == "arm64" {
			appImgEnv["ARCH"] = "aarch64"
		} else {
			appImgEnv["ARCH"] = "x86_64"
		}
	}
	if err := cliutil.RunStreaming(repoRoot, appImgEnv, tool, appDir, outImg); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-appimage] appimagetool 失败: %v\n", err)
		return 1
	}
	fmt.Printf("[linux build-appimage] AppImage 打包完成 -> %s\n", outImg)
	return 0
}
