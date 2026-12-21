package pkgbuild

import (
	"motehalo/backend/internal/cli/cliutil"
	"motehalo/backend/internal/cli/release/changelog"
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
)

const (
	mygoUpdateTarget     = "windows-amd64"
	MygoUpdateKeyEnv     = "MYGO_UPDATER_PRIVATE_KEY"
	mygoUpdateKeyFile    = "config/update-keys/mygo-update.key"
	mygoUpdatePubFile    = "config/update-keys/mygo-update.pub"
	mygoPackagePrefix    = "github.com/egoist/mygo."
	mygoAppName          = "MoteHalo"
	mygoAppIdentifier    = "io.github.xdd666t.motehalo"
	mygoAppURLSchemes    = "motehalo,zcode"
	mygoUpdateEntryExe   = "MoteHalo.exe"
	defaultGitHubSlug    = "xdd666t/MoteHalo"
)

var (
	mygoUpdatePublicKeyRegex = regexp.MustCompile(`publicKey:\s*"([^"]+)"`)
	mygoUpdateGitHubRegex    = regexp.MustCompile(`github:\s*"([^"]+)"`)
	mygoUpdatesBlockRegex    = regexp.MustCompile(`(?s)updates:\s*\{[^}]*\}`)
)

// GenerateMygoUpdateKeypair 生成 Ed25519 更新签名密钥对：私钥写本机 gitignored 目录，公钥自动写入 mygo.config.ts。
func GenerateMygoUpdateKeypair(repoRoot string, force bool) int {
	privPath := filepath.Join(repoRoot, filepath.FromSlash(mygoUpdateKeyFile))
	pubPath := filepath.Join(repoRoot, filepath.FromSlash(mygoUpdatePubFile))
	if !force && cliutil.FileExists(privPath) {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.keygenExists", privPath))
		return 1
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.keygenGenerateFailed", err))
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(privPath), 0o700); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.keygenMkdirFailed", err))
		return 1
	}
	privText := base64.StdEncoding.EncodeToString(priv)
	pubText := base64.StdEncoding.EncodeToString(pub)
	if err := os.WriteFile(privPath, []byte(privText+"\n"), 0o600); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.keygenWritePrivFailed", err))
		return 1
	}
	if err := os.WriteFile(pubPath, []byte(pubText+"\n"), 0o644); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.keygenWritePubFailed", err))
		return 1
	}
	if err := writeMygoConfigUpdates(repoRoot, pubText, defaultGitHubSlug); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.keygenUpdateConfigFailed", err))
		return 1
	}
	fmt.Print(i18n.T("cliRelease.pkgbuild.keygenDone", pubText, privPath))
	return 0
}

func writeMygoConfigUpdates(repoRoot, publicKey, githubSlug string) error {
	cfgPath := filepath.Join(repoRoot, "mygo.config.ts")
	rawBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	content := string(rawBytes)
	updatesBlock := fmt.Sprintf("updates: {\n    publicKey: %q,\n    github: %q,\n  }", publicKey, githubSlug)
	if mygoUpdatesBlockRegex.MatchString(content) {
		content = mygoUpdatesBlockRegex.ReplaceAllString(content, updatesBlock)
	} else {
		idx := strings.LastIndex(content, "});")
		if idx < 0 {
			return fmt.Errorf("%s", i18n.T("cliRelease.pkgbuild.mygoMissingDefineEnd"))
		}
		prefix := strings.TrimRight(content[:idx], " \t\r\n")
		if !strings.HasSuffix(prefix, ",") {
			prefix += ","
		}
		content = prefix + "\n  " + updatesBlock + ",\n});\n"
	}
	return os.WriteFile(cfgPath, []byte(content), 0o644)
}

// MygoUpdateConfig 读取 mygo.config.ts 中 updates.publicKey 与 updates.github，作为 MyGo 更新套件的唯一配置源。
func MygoUpdateConfig(repoRoot string) (publicKey string, github string, err error) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "mygo.config.ts"))
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", i18n.T("cliRelease.pkgbuild.readMygoConfigFailed"), err)
	}
	pk := mygoUpdatePublicKeyRegex.FindStringSubmatch(string(raw))
	gh := mygoUpdateGitHubRegex.FindStringSubmatch(string(raw))
	if len(pk) != 2 || len(gh) != 2 {
		return "", "", fmt.Errorf("%s", i18n.T("cliRelease.pkgbuild.mygoMissingUpdatesCfg"))
	}
	return strings.TrimSpace(pk[1]), strings.TrimSpace(gh[1]), nil
}

// mygoUpdateLdflags 返回 Windows amd64 目标与 `mygo build` 同款的链接参数。
func mygoUpdateLdflags(repoRoot string) string {
	return MygoUpdateLdflagsForTarget(repoRoot, mygoUpdateTarget)
}

// MygoUpdateLdflagsForTarget 返回任意目标平台（如 windows-amd64 / darwin-arm64 / linux-amd64）
// 与 `mygo build` 对齐的完整打包元数据与自更新器链接参数。
func MygoUpdateLdflagsForTarget(repoRoot, target string) string {
	pub, gh, err := MygoUpdateConfig(repoRoot)
	if err != nil {
		return ""
	}
	cleanTarget := strings.TrimSpace(target)
	if cleanTarget == "" {
		cleanTarget = mygoUpdateTarget
	}
	ver, _ := changelog.ReadVersionName(repoRoot)
	ver = strings.TrimPrefix(strings.TrimSpace(ver), "v")
	if ver == "" {
		ver = "0.1.0"
	}
	feed := fmt.Sprintf("https://github.com/%s/releases/latest/download/update-%s.json", gh, cleanTarget)
	return fmt.Sprintf(
		" -X %sproduction=1 -X %spackageName=%s -X %spackageVersion=%s -X %spackageIdentifier=%s -X %spackageURLSchemes=%s -X %spackageUpdateFeed=%s -X %spackageUpdateKey=%s -X motehalo/backend/internal/desktophost/updater.updatePublicKey=%s",
		mygoPackagePrefix,
		mygoPackagePrefix, mygoAppName,
		mygoPackagePrefix, ver,
		mygoPackagePrefix, mygoAppIdentifier,
		mygoPackagePrefix, mygoAppURLSchemes,
		mygoPackagePrefix, feed,
		mygoPackagePrefix, pub,
		pub,
	)
}

func loadMygoUpdateSigningKey(repoRoot, publicKey string) (ed25519.PrivateKey, error) {
	text := strings.TrimSpace(os.Getenv(MygoUpdateKeyEnv))
	if text == "" {
		candidates := []string{
			filepath.Join(repoRoot, filepath.FromSlash(mygoUpdateKeyFile)),
		}
		if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
			candidates = append(candidates, filepath.Join(cfgDir, "mygo", "update-keys", "mygo-update.key"))
		}
		for _, p := range candidates {
			if raw, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(raw)) != "" {
				text = strings.TrimSpace(string(raw))
				break
			}
		}
	}
	if text == "" {
		return nil, fmt.Errorf("%s", i18n.T("cliRelease.pkgbuild.missingUpdatePrivKey", MygoUpdateKeyEnv, mygoUpdateKeyFile))
	}
	b, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("%s", i18n.T("cliRelease.pkgbuild.invalidUpdatePrivKey"))
	}
	key := ed25519.PrivateKey(b)
	if base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)) != publicKey {
		return nil, fmt.Errorf("%s", i18n.T("cliRelease.pkgbuild.mismatchUpdatePrivKey"))
	}
	return key, nil
}

// BuildMygoUpdateBundle 按 MyGo 更新格式将 dist/windows 打成已签名 tar.gz 并写出 update-windows-amd64.json，
// 返回切片按安全上传顺序排列：[archivePath, manifestPath]（清单始终排在最后上传）。
func BuildMygoUpdateBundle(repoRoot, version, notes string, forceUpdate bool) ([]string, error) {
	return BuildMygoUpdateBundleForTarget(repoRoot, mygoUpdateTarget, filepath.Join(repoRoot, "dist", "windows"), version, notes, forceUpdate)
}

func resolveUpdateTargetSourceDir(repoRoot, target string) (string, string, bool, error) {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "windows-amd64":
		return filepath.Join(repoRoot, "dist", "windows"), mygoUpdateEntryExe, false, nil
	case "darwin-arm64":
		return filepath.Join(repoRoot, "dist", "macos-arm64", "MoteHalo.app"), filepath.Join("Contents", "MacOS", "MoteHalo"), true, nil
	case "darwin-amd64":
		return filepath.Join(repoRoot, "dist", "macos-amd64", "MoteHalo.app"), filepath.Join("Contents", "MacOS", "MoteHalo"), true, nil
	case "linux-amd64":
		return filepath.Join(repoRoot, "dist", "linux-amd64"), "motehalo", false, nil
	case "linux-arm64":
		return filepath.Join(repoRoot, "dist", "linux-arm64"), "motehalo", false, nil
	default:
		return "", "", false, fmt.Errorf("%s", i18n.T("cliRelease.pkgbuild.unsupportedUpdateTarget", target))
	}
}

// BuildMygoUpdateBundleForTarget 为任意受支持的目标平台生成 Ed25519 签名更新归档与 update-<target>.json 清单。
func BuildMygoUpdateBundleForTarget(repoRoot, target, sourceDir, version, notes string, forceUpdate bool) ([]string, error) {
	cleanTarget := strings.ToLower(strings.TrimSpace(target))
	if cleanTarget == "" {
		cleanTarget = mygoUpdateTarget
	}
	defaultDir, entryRel, preserveTopDir, err := resolveUpdateTargetSourceDir(repoRoot, cleanTarget)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(sourceDir) == "" {
		sourceDir = defaultDir
	}
	sourceDir = filepath.Clean(sourceDir)
	if strings.HasSuffix(strings.ToLower(sourceDir), ".app") {
		preserveTopDir = true
	}
	if !cliutil.FileExists(filepath.Join(sourceDir, entryRel)) {
		return nil, fmt.Errorf("%s", i18n.T("cliRelease.pkgbuild.missingPlatformArtifact", filepath.Join(sourceDir, entryRel), cleanTarget))
	}
	pub, gh, err := MygoUpdateConfig(repoRoot)
	if err != nil {
		return nil, err
	}
	key, err := loadMygoUpdateSigningKey(repoRoot, pub)
	if err != nil {
		return nil, err
	}
	outDir := filepath.Join(repoRoot, "dist", "update")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	archiveName := fmt.Sprintf("MoteHalo-%s-%s.tar.gz", version, cleanTarget)
	manifestName := fmt.Sprintf("update-%s.json", cleanTarget)
	archivePath := filepath.Join(outDir, archiveName)
	extras := resolveLegacyForwarderEntries(repoRoot, cleanTarget)
	size, digest, err := writeTarGz(archivePath, sourceDir, preserveTopDir, extras...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("cliRelease.pkgbuild.updateArchiveFailed", cleanTarget), err)
	}
	manifest := map[string]any{
		"version":     version,
		"notes":       strings.TrimSpace(notes),
		"date":        time.Now().UTC().Format(time.RFC3339),
		"url":         fmt.Sprintf("https://github.com/%s/releases/download/v%s/%s", gh, version, archiveName),
		"size":        size,
		"signature":   base64.StdEncoding.EncodeToString(ed25519.Sign(key, digest)),
		"forceUpdate": forceUpdate,
	}
	data, _ := json.MarshalIndent(manifest, "", "  ")
	manifestPath := filepath.Join(outDir, manifestName)
	if err := os.WriteFile(manifestPath, append(data, '\n'), 0o644); err != nil {
		return nil, err
	}
	return []string{archivePath, manifestPath}, nil
}

// BuildUpdateBundleCommand 提供 CLI 入口为指定目标平台（含 darwin/linux）签发更新包与清单。
func BuildUpdateBundleCommand(repoRoot, target, version, notes string, forceUpdate bool) int {
	ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if ver == "" {
		var err error
		ver, err = changelog.ReadVersionName(repoRoot)
		if err != nil || strings.TrimSpace(ver) == "" {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.bundleReadVerFailed", err))
			return 1
		}
	}
	resolvedNotes := strings.TrimSpace(notes)
	if resolvedNotes == "" {
		resolvedNotes = changelog.ExtractChangelogNotesForVersion(repoRoot, ver)
	}
	files, err := BuildMygoUpdateBundleForTarget(repoRoot, target, "", ver, resolvedNotes, forceUpdate)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[release build-update-bundle] %v\n", err)
		return 1
	}
	for _, f := range files {
		fmt.Print(i18n.T("cliRelease.pkgbuild.bundleDone", f))
	}
	return 0
}

// FinalizeReleaseManifests 汇总给定目录下三端全部安装包与更新归档，生成合并 SHA256SUMS.txt 与真实哈希的 motehalo.rb Homebrew Cask。
func FinalizeReleaseManifests(repoRoot, assetsDir, version string) int {
	ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if ver == "" {
		var err error
		ver, err = changelog.ReadVersionName(repoRoot)
		if err != nil || strings.TrimSpace(ver) == "" {
			ver = "0.1.0"
		}
	}
	dir := strings.TrimSpace(assetsDir)
	if dir == "" {
		dir = filepath.Join(repoRoot, "dist", "installer")
	} else if !filepath.IsAbs(dir) {
		if _, statErr := os.Stat(dir); statErr != nil {
			repoRel := filepath.Join(repoRoot, dir)
			if _, relErr := os.Stat(repoRel); relErr == nil {
				dir = repoRel
			}
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.finalizeReadDirFailed", dir, err))
		return 1
	}
	var lines []string
	var arm64SHA, amd64SHA string
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		if name == "SHA256SUMS.txt" || name == "motehalo.rb" || strings.HasSuffix(name, ".json") {
			continue
		}
		full := filepath.Join(dir, name)
		sum, hErr := sha256FileHex(full)
		if hErr != nil {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.finalizeHashFailed", name, hErr))
			return 1
		}
		lines = append(lines, fmt.Sprintf("%s  %s", sum, name))
		if strings.HasSuffix(name, "-darwin-arm64.dmg") {
			arm64SHA = sum
		} else if strings.HasSuffix(name, "-darwin-amd64.dmg") {
			amd64SHA = sum
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.finalizeWriteSumsFailed", err))
		return 1
	}
	if err := os.WriteFile(filepath.Join(dir, "motehalo.rb"), []byte(RenderHomebrewCask(ver, arm64SHA, amd64SHA)), 0o644); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.pkgbuild.finalizeWriteCaskFailed", err))
		return 1
	}
	fmt.Print(i18n.T("cliRelease.pkgbuild.finalizeDone", len(lines), dir))
	return 0
}

func sha256FileHex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

type extraTarEntry struct {
	name string
	data []byte
	mode int64
}

const linuxLegacyMoteForwarderScript = `#!/bin/sh
# MOTEHALO_LEGACY_FORWARDER_V1
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
MOTEHALO_FROM_LEGACY_MOTE=1 exec "$DIR/motehalo" "$@"
`

func resolveLegacyForwarderEntries(repoRoot, cleanTarget string) []extraTarEntry {
	switch cleanTarget {
	case "windows-amd64":
		forwarderPath := filepath.Join(repoRoot, "dist", "cross", "legacy-windows-amd64", "Mote.exe")
		raw, err := os.ReadFile(forwarderPath)
		if err != nil || len(raw) == 0 {
			return nil
		}
		return []extraTarEntry{{name: "Mote.exe", data: raw, mode: 0o755}}
	case "linux-amd64", "linux-arm64":
		return []extraTarEntry{{name: "mote", data: []byte(linuxLegacyMoteForwarderScript), mode: 0o755}}
	default:
		return nil
	}
}

// writeTarGz 将 dir 下的全部文件写入 gzip 压缩的 tar，返回归档大小与 SHA-256 摘要。
// 当 preserveTopDir 为 true 时（macOS .app bundle），归档保留顶层目录名（如 MoteHalo.app/...），
// 以满足 mygo Updater stageBundle 对顶层单一 .app 目录的硬性校验。
func writeTarGz(archivePath, dir string, preserveTopDir bool, extras ...extraTarEntry) (int64, []byte, error) {
	cleanDir := filepath.Clean(dir)
	baseDir := cleanDir
	if preserveTopDir {
		baseDir = filepath.Dir(cleanDir)
	}
	f, err := os.Create(archivePath)
	if err != nil {
		return 0, nil, err
	}
	sum := sha256.New()
	gz, _ := gzip.NewWriterLevel(io.MultiWriter(f, sum), gzip.DefaultCompression)
	tw := tar.NewWriter(gz)
	seen := make(map[string]bool)
	walkErr := filepath.WalkDir(cleanDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !preserveTopDir && p == cleanDir {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(baseDir, p)
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			link, err = os.Readlink(p)
			if err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		seen[hdr.Name] = true
		if d.IsDir() {
			hdr.Name += "/"
			hdr.Mode = 0o755
		} else if info.Mode().IsRegular() && shouldMarkTarEntryExecutable(hdr.Name) {
			hdr.Mode |= 0o755
		}
		hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""
		if err := tw.WriteHeader(hdr); err != nil || !info.Mode().IsRegular() {
			return err
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, src)
		closeErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if walkErr == nil {
		walkErr = appendExtraTarEntries(tw, extras, seen)
	}
	if err := firstError(walkErr, tw.Close(), gz.Close(), f.Close()); err != nil {
		return 0, nil, err
	}
	st, err := os.Stat(archivePath)
	if err != nil {
		return 0, nil, err
	}
	return st.Size(), sum.Sum(nil), nil
}

func appendExtraTarEntries(tw *tar.Writer, extras []extraTarEntry, seen map[string]bool) error {
	for _, entry := range extras {
		name := filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(entry.name), "./"))
		if name == "" || seen[name] {
			continue
		}
		mode := entry.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{
			Name:     name,
			Mode:     mode,
			Size:     int64(len(entry.data)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := tw.Write(entry.data); err != nil {
			return err
		}
		seen[name] = true
	}
	return nil
}

func firstError(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// shouldMarkTarEntryExecutable 确保在 Windows 宿主构建 macOS/Linux 更新归档时，Unix 主二进制保留 0755 可执行权限。
func shouldMarkTarEntryExecutable(slashName string) bool {
	norm := strings.TrimPrefix(strings.TrimSpace(slashName), "./")
	if strings.Contains(norm, "/Contents/MacOS/") {
		return true
	}
	switch norm {
	case "motehalo", "motehalo-cli", "mote", "MoteHalo", "AppRun":
		return true
	default:
		return false
	}
}
