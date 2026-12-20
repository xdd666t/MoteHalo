package pkgbuild

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/cli/cliutil"
	"motehalo/backend/internal/cli/release/changelog"
	"motehalo/backend/internal/core/i18n"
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
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.linuxMkdirFailed", err))
		return 1
	}
	if err := prepareLinuxBinaries(repoRoot, outDir, arch, version, opts.SkipBuild); err != nil {
		fmt.Fprintf(os.Stderr, "[linux build-bin] %v\n", err)
		return 1
	}
	if _, err := SyncDirIncremental(filepath.Join(repoRoot, "web", "dist"), filepath.Join(outDir, "web-dist")); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.linuxSyncWebFailed", err))
		return 1
	}
	if pngBytes, rErr := os.ReadFile(filepath.Join(repoRoot, "docs", "installer", "assets", "MoteHalo.png")); rErr == nil {
		_ = os.WriteFile(filepath.Join(outDir, "motehalo.png"), pngBytes, 0o644)
	}
	_ = os.WriteFile(filepath.Join(outDir, "motehalo.desktop"), []byte(renderLinuxDesktopEntry("motehalo")), 0o644)

	if !opts.SkipTarGz {
		tgzPath := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("MoteHalo-%s-linux-%s.tar.gz", version, arch))
		if err := createTarGzFromDir(outDir, tgzPath); err != nil {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.linuxTarFailed", err))
			return 1
		}
		fmt.Print(i18n.T("cliRelease.pkgbuild.linuxBuildDone", arch, tgzPath))
		return 0
	}
	fmt.Print(i18n.T("cliRelease.pkgbuild.linuxArtifactReady", arch, outDir))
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
					return fmt.Errorf("%s: %w", i18n.T("cliRelease.pkgbuild.copyPrebuiltAppFailed"), err)
				}
			}
			if cliutil.FileExists(filepath.Join(crossDir, "motehalo-cli")) {
				if err := cliutil.CopyFile(filepath.Join(crossDir, "motehalo-cli"), cliOut); err != nil {
					return fmt.Errorf("%s: %w", i18n.T("cliRelease.pkgbuild.copyPrebuiltCLIFailed"), err)
				}
			}
		}
		if !cliutil.FileExists(motehaloOut) {
			return fmt.Errorf("%s", i18n.T("cliRelease.pkgbuild.skipBuildMissingBin", motehaloOut))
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
		return fmt.Errorf("%s: %w", i18n.T("cliRelease.pkgbuild.buildAppFailed"), err)
	}
	cliLdflags := fmt.Sprintf("-s -w -X motehalo/backend/internal/core/foundation.BuildVersion=%s", version)
	if err := cliutil.RunStreaming(backendDir, buildEnv, "go", "build", "-trimpath", "-ldflags="+cliLdflags, "-o", cliOut, "./cmd/motehalo-cli"); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("cliRelease.pkgbuild.buildCLIFailed"), err)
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
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.debMkdirFailed", err))
			return 1
		}
	}
	if _, err := SyncDirIncremental(srcDir, optDir); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.debCopyFailed", err))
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
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.debToolMissing"))
		return 1
	}
	debPath := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("motehalo_%s_%s.deb", version, arch))
	_ = os.MkdirAll(filepath.Dir(debPath), 0o755)
	if err := cliutil.RunStreaming(repoRoot, nil, dpkgDeb, "--build", "--root-owner-group", stageDir, debPath); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.debBuildFailed", err))
		return 1
	}
	fmt.Print(i18n.T("cliRelease.pkgbuild.debBuildDone", debPath))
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
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.appImageMkdirFailed", err))
		return 1
	}
	if _, err := SyncDirIncremental(srcDir, binDir); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.appImageCopyFailed", err))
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
		fmt.Print(i18n.T("cliRelease.pkgbuild.appImageDirReady", appDir))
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
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.appImageToolFailed", err))
		return 1
	}
	fmt.Print(i18n.T("cliRelease.pkgbuild.appImageBuildDone", outImg))
	return 0
}
