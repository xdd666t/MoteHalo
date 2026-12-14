package release

import (
	"mote/backend/internal/cli/cliutil"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// PublishReleaseOptions 定义公开仓库 GitHub Release 一键发布参数。
type PublishReleaseOptions struct {
	Version           string
	Tag               string
	ReleaseName       string
	RepoOwner         string
	RepoName          string
	Token             string
	InstallerPath     string
	Notes             string
	ForceUpdate       bool
	Draft             bool
	Prerelease        bool
	OverwriteExisting bool
	DryRun            bool
	BumpVersion       bool
	Rebuild           bool
	SkipTests         bool
	SkipWeb           bool
	SkipBuild         bool
	ForceWeb          bool
	Compression       string
}

// ReleaseAssetMeta 描述发布资产文件名与 64 位小写 SHA-256 摘要。
type ReleaseAssetMeta struct {
	Name   string
	SHA256 string
}

// resolveGitHubPublishToken 仅用于开发者本机发布上传 GitHub Releases 时的写权限认证；
// 绝不打包进入客户端产物（Mote.exe 运行期零 GitHub Token）。
func resolveGitHubPublishToken(repoRoot string, explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return strings.TrimSpace(explicit)
	}
	for _, envKey := range []string{"GITHUB_TOKEN", "GH_TOKEN", "MOTE_GITHUB_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			return v
		}
	}
	if props, err := cliutil.ReadPropertiesFile(filepath.Join(repoRoot, "local.properties")); err == nil {
		for _, k := range []string{"github.token", "GITHUB_TOKEN", "gh.token", "mote.github.token"} {
			if v := strings.TrimSpace(props[k]); v != "" {
				return v
			}
		}
	}
	if ghRes, err := cliutil.RunCapture(repoRoot, nil, "gh", "auth", "token", "--hostname", "github.com"); err == nil && ghRes.ExitCode == 0 {
		if tok := strings.TrimSpace(ghRes.Stdout); tok != "" {
			return tok
		}
	}
	if tok := resolveGitCredentialToken(repoRoot); tok != "" {
		return tok
	}
	return ""
}

func resolveGitCredentialToken(repoRoot string) string {
	cmd := exec.Command("git", "credential", "fill")
	if repoRoot != "" {
		cmd.Dir = repoRoot
	}
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never")
	cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "password=") {
			if tok := strings.TrimSpace(strings.TrimPrefix(line, "password=")); tok != "" {
				return tok
			}
		}
	}
	return ""
}

func extractChangelogNotesForVersion(repoRoot string, version string) string {
	if body, ok := findChangelogSectionBody(repoRoot, version); ok {
		return body
	}
	return "- 常规体验优化与问题修复"
}

func buildReleaseBody(notes string) string {
	return buildReleaseBodyWithCI(notes, currentCIProvenance())
}

type ciProvenanceInfo struct {
	Enabled    bool
	ServerURL  string
	Repository string
	CommitSHA  string
	RunID      string
}

func currentCIProvenance() ciProvenanceInfo {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("GITHUB_ACTIONS")), "true") {
		return ciProvenanceInfo{}
	}
	server := strings.TrimRight(strings.TrimSpace(os.Getenv("GITHUB_SERVER_URL")), "/")
	if server == "" {
		server = "https://github.com"
	}
	return ciProvenanceInfo{
		Enabled:    true,
		ServerURL:  server,
		Repository: strings.TrimSpace(os.Getenv("GITHUB_REPOSITORY")),
		CommitSHA:  strings.TrimSpace(os.Getenv("GITHUB_SHA")),
		RunID:      strings.TrimSpace(os.Getenv("GITHUB_RUN_ID")),
	}
}

func writeSHA256SumsFile(path string, assets []ReleaseAssetMeta) error {
	var sb strings.Builder
	for _, a := range assets {
		name := strings.TrimSpace(a.Name)
		h := strings.ToLower(strings.TrimSpace(a.SHA256))
		if name == "" || h == "" || name == "SHA256SUMS.txt" {
			continue
		}
		sb.WriteString(fmt.Sprintf("%s  %s\n", h, name))
	}
	if sb.Len() == 0 {
		return fmt.Errorf("SHA256SUMS 内容为空")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}

func buildReleaseBodyWithCI(notes string, ci ciProvenanceInfo) string {
	var sb strings.Builder
	sb.WriteString("### 更新内容\n")
	sb.WriteString(strings.TrimSpace(notes))
	sb.WriteString("\n")
	if ci.Enabled && ci.Repository != "" {
		sb.WriteString("\n### 公开构建与溯源验证\n")
		sb.WriteString("- 构建环境：GitHub Actions 托管公开流水线（Windows / macOS / Linux，非本地私有编译）\n")
		sb.WriteString("- 校验清单：三端完整 SHA-256 摘要见下方附件 `SHA256SUMS.txt`\n")
		if ci.CommitSHA != "" {
			shortSHA := ci.CommitSHA
			if len(shortSHA) > 12 {
				shortSHA = shortSHA[:12]
			}
			sb.WriteString(fmt.Sprintf("- 源码提交：[`%s`](%s/%s/commit/%s)\n", shortSHA, ci.ServerURL, ci.Repository, ci.CommitSHA))
		}
		if ci.RunID != "" {
			sb.WriteString(fmt.Sprintf("- 构建日志：[%s/actions/runs/%s](%s/%s/actions/runs/%s)\n", ci.Repository, ci.RunID, ci.ServerURL, ci.Repository, ci.RunID))
		}
		sb.WriteString(fmt.Sprintf("- SLSA 构建来源验签：\n```bash\ngh attestation verify <安装包文件> --repo %s\n```\n", ci.Repository))
	}
	return sb.String()
}

// BuildAndPackageRelease 构建 Windows 安装包与 MyGo Ed25519 签名热更新套件并汇总产物摘要。
func BuildAndPackageRelease(repoRoot string, opts WindowsBuildOptions) int {
	version, err := ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[release] %v\n", err)
		return 1
	}
	fmt.Printf("[release] 开始构建发布产物 (v%s)...\n", version)
	if code := BuildWindowsInstaller(repoRoot, opts); code != 0 {
		return code
	}
	installerPath := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("Mote-Setup-%s.exe", version))
	hash, err := cliutil.Sha256File(installerPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[release] 计算安装包哈希失败: %v\n", err)
		return 1
	}
	notes := extractChangelogNotesForVersion(repoRoot, version)
	forceUpdate := ReadForceUpdateFlag(repoRoot)
	updateFiles, bundleErr := buildMygoUpdateBundle(repoRoot, version, notes, forceUpdate)
	if bundleErr != nil {
		fmt.Fprintf(os.Stderr, "[release] 生成 MyGo 热更新归档失败: %v\n", bundleErr)
		return 1
	}
	sumsMeta := []ReleaseAssetMeta{{Name: filepath.Base(installerPath), SHA256: hash}}
	for _, uf := range updateFiles {
		uh, uhErr := cliutil.Sha256File(uf)
		if uhErr != nil {
			fmt.Fprintf(os.Stderr, "[release] 计算更新资产 %s SHA-256 失败: %v\n", filepath.Base(uf), uhErr)
			return 1
		}
		sumsMeta = append(sumsMeta, ReleaseAssetMeta{Name: filepath.Base(uf), SHA256: uh})
	}
	sumsPath := filepath.Join(repoRoot, "dist", "installer", "SHA256SUMS.txt")
	if err := writeSHA256SumsFile(sumsPath, sumsMeta); err != nil {
		fmt.Fprintf(os.Stderr, "[release] 写入 SHA256SUMS.txt 失败: %v\n", err)
		return 1
	}
	fmt.Printf("[release] 发布产物就绪:\n  - Windows 安装包: %s\n  - SHA-256: %s\n  - 校验清单: %s\n", installerPath, hash, sumsPath)
	for _, m := range sumsMeta[1:] {
		fmt.Printf("  - MyGo 更新资产: %s (SHA-256=%s)\n", m.Name, m.SHA256)
	}
	return 0
}

// PublishGitHubRelease 一键封版递增版本/构建安装包与 MyGo 签名更新包并发布到公开 GitHub Releases。
func PublishGitHubRelease(repoRoot string, opts PublishReleaseOptions) int {
	if opts.BumpVersion && !opts.DryRun {
		if _, code := BumpReleaseVersion(repoRoot, opts.Notes); code != 0 {
			return code
		}
	}

	if code := ValidateChangelogConsistency(repoRoot); code != 0 {
		return code
	}

	version := strings.TrimPrefix(strings.TrimSpace(opts.Version), "v")
	if version == "" || (opts.BumpVersion && !opts.DryRun) {
		v, err := ReadVersionName(repoRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[publish-release] %v\n", err)
			return 1
		}
		version = v
	}

	tag := strings.TrimSpace(opts.Tag)
	if tag == "" || (opts.BumpVersion && !opts.DryRun) {
		tag = "v" + version
	}
	releaseName := strings.TrimSpace(opts.ReleaseName)
	if releaseName == "" || (opts.BumpVersion && !opts.DryRun) {
		releaseName = "Mote " + tag
	}
	owner := strings.TrimSpace(opts.RepoOwner)
	repo := strings.TrimSpace(opts.RepoName)
	if owner == "" || repo == "" {
		if _, gh, err := mygoUpdateConfig(repoRoot); err == nil {
			if parts := strings.SplitN(gh, "/", 2); len(parts) == 2 {
				if owner == "" {
					owner = parts[0]
				}
				if repo == "" {
					repo = parts[1]
				}
			}
		}
	}
	if owner == "" {
		owner = "xdd666t"
	}
	if repo == "" {
		repo = "mote"
	}

	installerPath := strings.TrimSpace(opts.InstallerPath)
	if installerPath == "" || (opts.BumpVersion && !opts.DryRun) {
		installerPath = filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("Mote-Setup-%s.exe", version))
	}
	if opts.Rebuild || !cliutil.FileExists(installerPath) {
		fmt.Printf("[publish-release] 自动构建 Windows 安装包 (v%s)...\n", version)
		if code := BuildWindowsInstaller(repoRoot, WindowsBuildOptions{
			SkipTests:   opts.SkipTests,
			SkipWeb:     opts.SkipWeb,
			SkipBuild:   opts.SkipBuild,
			ForceWeb:    opts.ForceWeb,
			Compression: opts.Compression,
		}); code != 0 {
			return code
		}
	}
	if !cliutil.FileExists(installerPath) {
		fmt.Fprintf(os.Stderr, "[publish-release] 缺少安装包文件: %s\n", installerPath)
		return 1
	}

	effectiveForceUpdate := opts.ForceUpdate || ReadForceUpdateFlag(repoRoot)
	var notes string
	if opts.BumpVersion && !opts.DryRun {
		notes = extractChangelogNotesForVersion(repoRoot, version)
	} else {
		notes = strings.TrimSpace(opts.Notes)
		if notes == "" {
			notes = extractChangelogNotesForVersion(repoRoot, version)
		}
	}

	updateFiles, bundleErr := buildMygoUpdateBundle(repoRoot, version, notes, effectiveForceUpdate)
	if bundleErr != nil {
		fmt.Fprintf(os.Stderr, "[publish-release] %v\n", bundleErr)
		return 1
	}

	baseAssets := append([]string{installerPath}, updateFiles...)
	assetsMeta := make([]ReleaseAssetMeta, 0, len(baseAssets))
	for _, p := range baseAssets {
		h, hErr := cliutil.Sha256File(p)
		if hErr != nil {
			fmt.Fprintf(os.Stderr, "[publish-release] 计算资产 %s SHA-256 失败: %v\n", filepath.Base(p), hErr)
			return 1
		}
		assetsMeta = append(assetsMeta, ReleaseAssetMeta{
			Name:   filepath.Base(p),
			SHA256: h,
		})
	}

	sumsPath := filepath.Join(repoRoot, "dist", "installer", "SHA256SUMS.txt")
	if err := writeSHA256SumsFile(sumsPath, assetsMeta); err != nil {
		fmt.Fprintf(os.Stderr, "[publish-release] 写入 SHA256SUMS.txt 失败: %v\n", err)
		return 1
	}
	// 严格保持 update-*.json 排在最后上传：Setup.exe -> .tar.gz -> SHA256SUMS.txt -> update-windows-amd64.json
	assetsToUpload := make([]string, 0, len(baseAssets)+1)
	if len(baseAssets) >= 2 {
		assetsToUpload = append(assetsToUpload, baseAssets[:len(baseAssets)-1]...)
		assetsToUpload = append(assetsToUpload, sumsPath)
		assetsToUpload = append(assetsToUpload, baseAssets[len(baseAssets)-1])
	} else {
		assetsToUpload = append(assetsToUpload, baseAssets...)
		assetsToUpload = append(assetsToUpload, sumsPath)
	}

	body := buildReleaseBody(notes)

	if opts.DryRun {
		fmt.Printf("[publish-release] Dry-Run 预演（未修改线上 GitHub Release）:\n  Repo: %s/%s\n  Tag: %s\n  Title: %s\n  ForceUpdate: %v\n  Upload Order:\n",
			owner, repo, tag, releaseName, effectiveForceUpdate)
		for i, am := range assetsMeta {
			fmt.Printf("    %d. %s (SHA-256: %s)\n", i+1, am.Name, am.SHA256)
		}
		fmt.Printf("\n%s\n", body)
		return 0
	}

	token := resolveGitHubPublishToken(repoRoot, opts.Token)
	if token == "" {
		fmt.Fprintln(os.Stderr, "[publish-release] 未检测到发布用 GitHub 写权限凭据，请设置 GITHUB_TOKEN / GH_TOKEN、配置 local.properties (github.token) 或登录 Git Credential Manager")
		return 1
	}

	// 封版提交必须先推送到远端，GitHub 才会把 tag 打在包含新版本号的提交上。
	targetCommitish := ""
	if opts.BumpVersion {
		sha, syncErr := syncReleaseBumpToRemote(repoRoot, version)
		if syncErr != nil {
			fmt.Fprintf(os.Stderr, "[publish-release] 推送封版提交失败: %v\n", syncErr)
			return 1
		}
		targetCommitish = sha
	}

	apiClient, uploadClient := newGitHubHTTPClients()
	relResp, err := upsertGitHubRelease(apiClient, owner, repo, token, tag, releaseName, body, targetCommitish, opts.Draft, opts.Prerelease)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[publish-release] 创建或更新 GitHub Release 失败: %v\n", err)
		return 1
	}

	// 并发上传安装包与归档，全部完成后再安全串行上传 SHA256SUMS.txt 与 update-windows-amd64.json，确保客户端永远不会读到缺少归档的清单。
	if err := uploadGitHubReleaseAssetsConcurrent(apiClient, uploadClient, owner, repo, relResp.ID, relResp.UploadURL, token, assetsToUpload, opts.OverwriteExisting, 4); err != nil {
		fmt.Fprintf(os.Stderr, "[publish-release] %v\n", err)
		return 1
	}

	fmt.Printf("[publish-release] 发布成功: %s\n", relResp.HTMLURL)
	return 0
}
