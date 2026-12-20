package pkgbuild

import (
	"motehalo/backend/internal/cli/cliutil"
	"motehalo/backend/internal/cli/release/changelog"
	"motehalo/backend/internal/core/i18n"
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

func renderRPMSpec(version, goArch string) string {
	cleanVer := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if cleanVer == "" {
		cleanVer = "0.1.0"
	}
	rpmArch := "x86_64"
	if goArch == "arm64" || goArch == "aarch64" {
		rpmArch = "aarch64"
	}
	// @i18n-ignore: generated Linux RPM spec metadata
	return fmt.Sprintf(`%%define debug_package %%{nil}
%%define _build_id_links none
%%define __os_install_post %%{nil}
# TargetArch: %s (specified via rpmbuild --target %s-linux for cross-arch builds)
Name:           motehalo
Version:        %s
Release:        1%%{?dist}
Summary:        MoteHalo 本地高权限全能硬核工具箱
License:        MIT
URL:            https://github.com/xdd666t/MoteHalo
AutoReqProv:    no
Requires:       gtk3, libsecret

%%description
MoteHalo 跨平台 AI 账号额度管理、本地 MCP 自动化与系统工具桌面端。

%%install
mkdir -p %%{buildroot}/opt/motehalo
mkdir -p %%{buildroot}/usr/bin
mkdir -p %%{buildroot}/usr/share/applications
mkdir -p %%{buildroot}/usr/share/icons/hicolor/256x256/apps
cp -r %%{_sourcedir}/motehalo-payload/* %%{buildroot}/opt/motehalo/
chmod 0755 %%{buildroot}/opt/motehalo/motehalo %%{buildroot}/opt/motehalo/motehalo-cli
cat << 'EOF' > %%{buildroot}/usr/bin/motehalo
#!/bin/sh
exec /opt/motehalo/motehalo "$@"
EOF
cat << 'EOF' > %%{buildroot}/usr/bin/motehalo-cli
#!/bin/sh
exec /opt/motehalo/motehalo-cli "$@"
EOF
chmod 0755 %%{buildroot}/usr/bin/motehalo %%{buildroot}/usr/bin/motehalo-cli
cp %%{_sourcedir}/motehalo.desktop %%{buildroot}/usr/share/applications/motehalo.desktop
if [ -f %%{_sourcedir}/motehalo-payload/motehalo.png ]; then
  cp %%{_sourcedir}/motehalo-payload/motehalo.png %%{buildroot}/usr/share/icons/hicolor/256x256/apps/motehalo.png
fi

%%files
/opt/motehalo
/usr/bin/motehalo
/usr/bin/motehalo-cli
/usr/share/applications/motehalo.desktop
/usr/share/icons/hicolor/256x256/apps/motehalo.png
`, rpmArch, rpmArch, cleanVer)
}

// BuildLinuxRPM 构建 Fedora / openSUSE / RHEL .rpm 安装包（依赖 rpmbuild）。
func BuildLinuxRPM(repoRoot string, opts UnixBuildOptions) int {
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
	rpmArch := "x86_64"
	if arch == "arm64" {
		rpmArch = "aarch64"
	}
	srcDir := filepath.Join(repoRoot, "dist", "linux-"+arch)
	topDir := filepath.Join(repoRoot, "dist", "rpmbuild-"+arch)
	_ = os.RemoveAll(topDir)
	defer os.RemoveAll(topDir)

	sourcesDir := filepath.Join(topDir, "SOURCES")
	payloadDir := filepath.Join(sourcesDir, "motehalo-payload")
	specsDir := filepath.Join(topDir, "SPECS")
	for _, d := range []string{payloadDir, specsDir, filepath.Join(topDir, "RPMS"), filepath.Join(topDir, "BUILD"), filepath.Join(topDir, "SRPMS")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.rpmMkdirFailed", err))
			return 1
		}
	}
	if _, err := SyncDirIncremental(srcDir, payloadDir); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.rpmCopyFailed", err))
		return 1
	}
	_ = os.WriteFile(filepath.Join(sourcesDir, "motehalo.desktop"), []byte(renderLinuxDesktopEntry("/usr/bin/motehalo")), 0o644)
	specPath := filepath.Join(specsDir, "motehalo.spec")
	if err := os.WriteFile(specPath, []byte(renderRPMSpec(version, arch)), 0o644); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.rpmWriteSpecFailed", err))
		return 1
	}

	rpmbuild, err := exec.LookPath("rpmbuild")
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.rpmToolMissing"))
		return 1
	}
	if err := cliutil.RunStreaming(repoRoot, nil, rpmbuild, "-bb", "--target", rpmArch+"-linux", "--define", "_topdir "+topDir, specPath); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.rpmBuildFailed", err))
		return 1
	}

	outDir := filepath.Join(repoRoot, "dist", "installer")
	_ = os.MkdirAll(outDir, 0o755)
	copied := 0
	_ = filepath.WalkDir(filepath.Join(topDir, "RPMS"), func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() || !strings.HasSuffix(p, ".rpm") {
			return nil
		}
		dst := filepath.Join(outDir, fmt.Sprintf("motehalo-%s-1.%s.rpm", strings.TrimPrefix(version, "v"), rpmArch))
		if cErr := cliutil.CopyFile(p, dst); cErr == nil {
			fmt.Print(i18n.T("cliRelease.pkgbuild.rpmBuildDone", dst))
			copied++
		}
		return nil
	})
	if copied == 0 {
		fmt.Fprintln(os.Stderr, i18n.T("cliRelease.pkgbuild.rpmNoOutput"))
		return 1
	}
	return 0
}

func createPortableZip(srcDir, version, outZipPath string) error {
	if err := os.MkdirAll(filepath.Dir(outZipPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(outZipPath)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()

	prefix := fmt.Sprintf("MoteHalo-%s-portable", strings.TrimPrefix(strings.TrimSpace(version), "v"))
	addFile := func(diskPath, archiveRel string) error {
		info, err := os.Stat(diskPath)
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(filepath.Join(prefix, archiveRel))
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		rf, err := os.Open(diskPath)
		if err != nil {
			return err
		}
		defer rf.Close()
		_, err = io.Copy(w, rf)
		return err
	}

	for _, name := range []string{"MoteHalo.exe", "motehalo-cli.exe"} {
		p := filepath.Join(srcDir, name)
		if cliutil.FileExists(p) {
			if err := addFile(p, name); err != nil {
				return err
			}
		}
	}
	webDist := filepath.Join(srcDir, "web-dist")
	if err := filepath.WalkDir(webDist, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() {
			return wErr
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		return addFile(p, rel)
	}); err != nil {
		return err
	}

	// @i18n-ignore: packaged Chinese portable README
	readme := "MoteHalo Windows 便携版使用说明\r\n\r\n1. 解压至任意可写目录后直接双击 MoteHalo.exe 启动（无需管理员权限安装）。\r\n2. 伴生命令行工具 motehalo-cli.exe 位于同级目录，可加入 PATH 供脚本与 MCP Server 调用。\r\n3. 便携版数据默认存储在 %APPDATA%\\MoteHalo，也可通过 `MoteHalo.exe --data-dir .\\data` 完全便携隔离。\r\n"
	// @i18n-ignore: packaged Chinese portable README filename
	rw, err := zw.Create(prefix + "/README-便携版.txt")
	if err != nil {
		return err
	}
	_, err = io.WriteString(rw, readme)
	return err
}

// BuildWindowsPortable 打包免安装 Windows Portable ZIP（含 MoteHalo.exe、motehalo-cli.exe 与 web-dist）。
func BuildWindowsPortable(repoRoot string, opts WindowsBuildOptions, skipBuild bool) int {
	if !skipBuild {
		if code := BuildWindowsExeWithOptions(repoRoot, opts); code != 0 {
			return code
		}
	}
	version, err := changelog.ReadVersionName(repoRoot)
	if err != nil || strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	srcDir := filepath.Join(repoRoot, "dist", "windows")
	if !cliutil.FileExists(filepath.Join(srcDir, "MoteHalo.exe")) {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.winPortableMissingExe", filepath.Join(srcDir, "MoteHalo.exe")))
		return 1
	}
	outPath := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("MoteHalo-%s-windows-amd64-portable.zip", strings.TrimPrefix(version, "v")))
	if err := createPortableZip(srcDir, version, outPath); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.winPortableZipFailed", err))
		return 1
	}
	hash, _ := cliutil.Sha256File(outPath)
	fmt.Print(i18n.T("cliRelease.pkgbuild.winPortableDone", outPath, hash))
	return 0
}

func runParallelCodes(tasks ...func() int) int {
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		failCode int
	)
	for _, fn := range tasks {
		task := fn
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c := task(); c != 0 {
				mu.Lock()
				if failCode == 0 {
					failCode = c
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return failCode
}

// PackageWindowsAllCommand 复用预编译产物并并行产出 Windows 安装包、便携 ZIP 与 Ed25519 签名热更新包。
func PackageWindowsAllCommand(repoRoot, version, compression string, forceUpdate, skipWeb, skipBuild, skipTests bool) int {
	ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if ver == "" {
		var err error
		ver, err = changelog.ReadVersionName(repoRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[windows package-all] %v\n", err)
			return 1
		}
	}
	buildOpts := WindowsBuildOptions{
		SkipTests:   skipTests,
		SkipWeb:     skipWeb,
		SkipBuild:   skipBuild,
		Compression: compression,
	}
	if code := BuildWindowsExeWithOptions(repoRoot, buildOpts); code != 0 {
		return code
	}
	notes := changelog.ExtractChangelogNotesForVersion(repoRoot, ver)
	effectiveForce := forceUpdate || changelog.ReadForceUpdateFlag(repoRoot)

	// 仅执行 ISCC（零重复 build-exe / 零文件争用）、portable ZIP 与 MyGo 签名更新包，三路并行压榨打包极限。
	return runParallelCodes(
		func() int {
			return runInnoSetupInstaller(repoRoot, compression)
		},
		func() int {
			return BuildWindowsPortable(repoRoot, buildOpts, true)
		},
		func() int {
			files, err := BuildMygoUpdateBundle(repoRoot, ver, notes, effectiveForce)
			if err != nil {
				fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.winPkgAllBundleFailed", err))
				return 1
			}
			for _, f := range files {
				fmt.Print(i18n.T("cliRelease.pkgbuild.winPkgAllBundleReady", f))
			}
			return 0
		},
	)
}

// PackageMacOSAllCommand 并行组装、签名、打包多架构 macOS DMG 与 Ed25519 签名热更新包。
func PackageMacOSAllCommand(repoRoot, archList, version string, forceUpdate, skipWeb, skipBuild bool) int {
	ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if ver == "" {
		ver, _ = changelog.ReadVersionName(repoRoot)
	}
	effectiveForce := forceUpdate || changelog.ReadForceUpdateFlag(repoRoot)
	archs := splitArchList(archList, []string{"arm64", "amd64"})
	tasks := make([]func() int, 0, len(archs))
	for _, a := range archs {
		arch := a
		tasks = append(tasks, func() int {
			if code := BuildMacOSDMG(repoRoot, UnixBuildOptions{
				Arch:      arch,
				SkipWeb:   skipWeb,
				SkipBuild: skipBuild,
			}); code != 0 {
				return code
			}
			return BuildUpdateBundleCommand(repoRoot, "darwin-"+arch, ver, "", effectiveForce)
		})
	}
	return runParallelCodes(tasks...)
}

// PackageLinuxAllCommand 在单台 Linux 宿主上一次性就绪双架构产物并并行打包 .deb / .rpm / .AppImage / 签名更新包，彻底消除重复编译与冗余 tar.gz。
func PackageLinuxAllCommand(repoRoot, archList, version string, forceUpdate, skipWeb, skipBuild bool) int {
	ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if ver == "" {
		ver, _ = changelog.ReadVersionName(repoRoot)
	}
	effectiveForce := forceUpdate || changelog.ReadForceUpdateFlag(repoRoot)
	archs := splitArchList(archList, []string{"amd64", "arm64"})
	for _, arch := range archs {
		if code := BuildLinuxBin(repoRoot, UnixBuildOptions{
			Arch:      arch,
			SkipWeb:   skipWeb,
			SkipBuild: skipBuild,
			SkipTarGz: true,
		}); code != 0 {
			return code
		}
	}
	var tasks []func() int
	for _, a := range archs {
		arch := a
		reuseOpts := UnixBuildOptions{Arch: arch, SkipWeb: true, SkipBuild: true, SkipTarGz: true}
		tasks = append(tasks,
			func() int { return BuildLinuxDeb(repoRoot, reuseOpts) },
			func() int { return BuildLinuxRPM(repoRoot, reuseOpts) },
			func() int { return BuildUpdateBundleCommand(repoRoot, "linux-"+arch, ver, "", effectiveForce) },
		)
		if arch == "amd64" {
			tasks = append(tasks, func() int {
				return BuildLinuxAppImage(repoRoot, reuseOpts)
			})
		}
	}
	return runParallelCodes(tasks...)
}

func splitArchList(raw string, fallback []string) []string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return fallback
	}
	var out []string
	for _, part := range strings.Split(cleaned, ",") {
		if a := strings.TrimSpace(part); a != "" {
			out = append(out, resolveBuildArch(a, a))
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
