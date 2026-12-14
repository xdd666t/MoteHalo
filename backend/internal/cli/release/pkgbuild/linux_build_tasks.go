package pkgbuild

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"mote/backend/internal/cli/cliutil"
	"mote/backend/internal/cli/release/changelog"
)

// BuildLinuxBin 编译零 CGO Linux 二进制（mote + mote-cli + web-dist）并输出 tar.gz 便携包。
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

func prepareLinuxBinaries(repoRoot, outDir, arch, version string, skipBuild bool) error {
	moteOut := filepath.Join(outDir, "mote")
	cliOut := filepath.Join(outDir, "mote-cli")
	if skipBuild {
		if !cliutil.FileExists(moteOut) {
			crossDir := filepath.Join(repoRoot, "dist", "cross", "linux-"+arch)
			if cliutil.FileExists(filepath.Join(crossDir, "mote")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "mote"), moteOut); err != nil {
					return fmt.Errorf("复制预编译 mote 失败: %w", err)
				}
			}
			if cliutil.FileExists(filepath.Join(crossDir, "mote-cli")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "mote-cli"), cliOut); err != nil {
					return fmt.Errorf("复制预编译 mote-cli 失败: %w", err)
				}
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
	buildEnv := map[string]string{"CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": arch}
	ldflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
	if upFlags := MygoUpdateLdflagsForTarget(repoRoot, "linux-"+arch); upFlags != "" {
		ldflags += upFlags
	}
	if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+ldflags, "-o", moteOut, "./cmd/mote-desktop"); err != nil {
		return fmt.Errorf("编译 mote 失败: %w", err)
	}
	cliLdflags := fmt.Sprintf("-s -w -X mote/backend/internal/core/foundation.BuildVersion=%s", version)
	if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+cliLdflags, "-o", cliOut, "./cmd/mote-cli"); err != nil {
		return fmt.Errorf("编译 mote-cli 失败: %w", err)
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
	version, _ := changelog.ReadVersionName(repoRoot)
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
