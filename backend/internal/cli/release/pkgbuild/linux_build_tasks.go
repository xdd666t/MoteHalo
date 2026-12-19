package pkgbuild

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/cli/cliutil"
	"motehalo/backend/internal/cli/release/changelog"
)

// BuildLinuxBin 编译零 CGO Linux 二进制（motehalo + motehalo-cli + web-dist）并输出 tar.gz 便携包。
func BuildLinuxBin(repoRoot string, opts UnixBuildOptions) int {
	arch := resolveBuildArch(opts.Arch, "amd64")
	version, err := changelog.ReadVersionName(repoRoot)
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
	if err := prepareLinuxBinaries(repoRoot, outDir, arch, version, opts.SkipBuild); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-bin] %v\n", err)
		return 1
	}
	if _, err := SyncDirIncremental(filepath.Join(repoRoot, "web", "dist"), filepath.Join(outDir, "web-dist")); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-bin] 同步 web-dist 失败: %v\n", err)
		return 1
	}
	if pngBytes, rErr := os.ReadFile(filepath.Join(repoRoot, "docs", "installer", "assets", "MoteHalo.png")); rErr == nil {
		_ = os.WriteFile(filepath.Join(outDir, "motehalo.png"), pngBytes, 0o644)
	}
	_ = os.WriteFile(filepath.Join(outDir, "motehalo.desktop"), []byte(renderLinuxDesktopEntry("motehalo")), 0o644)

	if !opts.SkipTarGz {
		tgzPath := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("MoteHalo-%s-linux-%s.tar.gz", version, arch))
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

func prepareLinuxBinaries(repoRoot, outDir, arch, version string, skipBuild bool) error {
	motehaloOut := filepath.Join(outDir, "motehalo")
	cliOut := filepath.Join(outDir, "motehalo-cli")
	if skipBuild {
		if !cliutil.FileExists(motehaloOut) {
			crossDir := filepath.Join(repoRoot, "dist", "cross", "linux-"+arch)
			if cliutil.FileExists(filepath.Join(crossDir, "motehalo")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "motehalo"), motehaloOut); err != nil {
					return fmt.Errorf("复制预编译 motehalo 失败: %w", err)
				}
			}
			if cliutil.FileExists(filepath.Join(crossDir, "motehalo-cli")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "motehalo-cli"), cliOut); err != nil {
					return fmt.Errorf("复制预编译 motehalo-cli 失败: %w", err)
				}
			}
		}
		if !cliutil.FileExists(motehaloOut) {
			return fmt.Errorf("已指定 --skip-build 但缺少预编译二进制: %s", motehaloOut)
		}
		_ = os.Chmod(motehaloOut, 0o755)
		if cliutil.FileExists(cliOut) {
			_ = os.Chmod(cliOut, 0o755)
		}
		return nil
	}
	backendDir := filepath.Join(repoRoot, "backend")
	buildEnv := map[string]string{"CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": arch}
	ldflags := fmt.Sprintf("-s -w -X motehalo/backend/internal/core/foundation.BuildVersion=%s", version)
	if upFlags := MygoUpdateLdflagsForTarget(repoRoot, "linux-"+arch); upFlags != "" {
		ldflags += upFlags
	}
	if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+ldflags, "-o", motehaloOut, "./cmd/motehalo-desktop"); err != nil {
		return fmt.Errorf("编译 motehalo 失败: %w", err)
	}
	cliLdflags := fmt.Sprintf("-s -w -X motehalo/backend/internal/core/foundation.BuildVersion=%s", version)
	if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+cliLdflags, "-o", cliOut, "./cmd/motehalo-cli"); err != nil {
		return fmt.Errorf("编译 motehalo-cli 失败: %w", err)
	}
	return nil
}

// BuildLinuxDeb 构建 Debian / Ubuntu .deb 安装包（依赖 dpkg-deb）。
func BuildLinuxDeb(repoRoot string, opts UnixBuildOptions) int {
	if !opts.SkipBuild {
		if code := BuildLinuxBin(repoRoot, opts); code != 0 {
			return code
		}
	}
	arch := resolveBuildArch(opts.Arch, "amd64")
	version, _ := changelog.ReadVersionName(repoRoot)
	if strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	srcDir := filepath.Join(repoRoot, "dist", "linux-"+arch)
	stageDir := filepath.Join(repoRoot, "dist", "deb-stage-"+arch)
	_ = os.RemoveAll(stageDir)
	defer os.RemoveAll(stageDir)

	optDir := filepath.Join(stageDir, "opt", "motehalo")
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
	_ = os.Chmod(filepath.Join(optDir, "motehalo"), 0o755)
	_ = os.Chmod(filepath.Join(optDir, "motehalo-cli"), 0o755)
	_ = os.WriteFile(filepath.Join(binDir, "motehalo"), []byte("#!/bin/sh\nexec /opt/motehalo/motehalo \"$@\"\n"), 0o755)
	_ = os.WriteFile(filepath.Join(binDir, "motehalo-cli"), []byte("#!/bin/sh\nexec /opt/motehalo/motehalo-cli \"$@\"\n"), 0o755)
	_ = os.WriteFile(filepath.Join(appsDir, "motehalo.desktop"), []byte(renderLinuxDesktopEntry("/usr/bin/motehalo")), 0o644)
	if pngBytes, rErr := os.ReadFile(filepath.Join(srcDir, "motehalo.png")); rErr == nil {
		_ = os.WriteFile(filepath.Join(iconDir, "motehalo.png"), pngBytes, 0o644)
	}
	_ = os.WriteFile(filepath.Join(ctrlDir, "control"), []byte(renderDebianControl(version, arch)), 0o644)

	dpkgDeb, err := exec.LookPath("dpkg-deb")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-deb] 未找到 dpkg-deb（请在 Ubuntu/Debian Runner 上执行 build-deb）\n")
		return 1
	}
	debPath := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("motehalo_%s_%s.deb", version, arch))
	_ = os.MkdirAll(filepath.Dir(debPath), 0o755)
	if err := cliutil.RunStreaming(repoRoot, nil, dpkgDeb, "--build", "--root-owner-group", stageDir, debPath); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-deb] dpkg-deb 构建失败: %v\n", err)
		return 1
	}
	fmt.Printf("[linux build-deb] DEB 打包完成 -> %s\n", debPath)
	return 0
}

// BuildLinuxAppImage 组装标准 MoteHalo.AppDir 并调用 appimagetool 生成 AppImage。
func BuildLinuxAppImage(repoRoot string, opts UnixBuildOptions) int {
	if !opts.SkipBuild {
		if code := BuildLinuxBin(repoRoot, opts); code != 0 {
			return code
		}
	}
	arch := resolveBuildArch(opts.Arch, "amd64")
	version, _ := changelog.ReadVersionName(repoRoot)
	if strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	srcDir := filepath.Join(repoRoot, "dist", "linux-"+arch)
	appDir := filepath.Join(repoRoot, "dist", "MoteHalo-"+arch+".AppDir")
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
	_ = os.Chmod(filepath.Join(binDir, "motehalo"), 0o755)
	_ = os.Chmod(filepath.Join(binDir, "motehalo-cli"), 0o755)
	_ = os.WriteFile(filepath.Join(appDir, "AppRun"), []byte("#!/bin/sh\nHERE=\"$(dirname \"$(readlink -f \"$0\")\")\"\nexec \"$HERE/usr/bin/motehalo\" \"$@\"\n"), 0o755)
	_ = os.WriteFile(filepath.Join(appDir, "motehalo.desktop"), []byte(renderLinuxDesktopEntry("motehalo")), 0o644)
	if pngBytes, rErr := os.ReadFile(filepath.Join(srcDir, "motehalo.png")); rErr == nil {
		_ = os.WriteFile(filepath.Join(appDir, "motehalo.png"), pngBytes, 0o644)
	}

	tool, err := exec.LookPath("appimagetool")
	if err != nil {
		fmt.Printf("[linux build-appimage] 已生成标准 AppDir -> %s（安装 appimagetool 后可直接封包为 .AppImage）\n", appDir)
		return 0
	}
	outImg := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("MoteHalo-%s-linux-%s.AppImage", version, arch))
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
