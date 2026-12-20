package release

import (
	"motehalo/backend/internal/cli/cliutil"
	"motehalo/backend/internal/cli/release/changelog"
	"motehalo/backend/internal/cli/release/pkgbuild"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/core/i18n"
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
// 绝不打包进入客户端产物（MoteHalo.exe 运行期零 GitHub Token）。
func resolveGitHubPublishToken(repoRoot string, explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return strings.TrimSpace(explicit)
	}
	for _, envKey := range []string{"GITHUB_TOKEN", "GH_TOKEN", "MOTEHALO_GITHUB_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			return v
		}
	}
	if props, err := cliutil.ReadPropertiesFile(filepath.Join(repoRoot, "local.properties")); err == nil {
		for _, k := range []string{"github.token", "GITHUB_TOKEN", "gh.token", "motehalo.github.token"} {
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
	return changelog.ExtractChangelogNotesForVersion(repoRoot, version)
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
		return fmt.Errorf("%s", i18n.T("cliRelease.release.emptyChecksums"))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}

func buildReleaseBodyWithCI(notes string, ci ciProvenanceInfo) string {
	var sb strings.Builder
	// @i18n-ignore: GitHub Release body accompanies Chinese CHANGELOG.md
	sb.WriteString("### 更新内容\n")
	sb.WriteString(strings.TrimSpace(notes))
	sb.WriteString("\n")
	if ci.Enabled && ci.Repository != "" {
		// @i18n-ignore: GitHub Release body accompanies Chinese CHANGELOG.md
		sb.WriteString("\n### 公开构建与溯源验证\n")
		// @i18n-ignore: GitHub Release body accompanies Chinese CHANGELOG.md
		sb.WriteString("- 构建环境：GitHub Actions 托管公开流水线（Windows / macOS / Linux，非本地私有编译）\n")
		// @i18n-ignore: GitHub Release body accompanies Chinese CHANGELOG.md
		sb.WriteString("- 校验清单：三端完整 SHA-256 摘要见下方附件 `SHA256SUMS.txt`\n")
		if ci.CommitSHA != "" {
			shortSHA := ci.CommitSHA
			if len(shortSHA) > 12 {
				shortSHA = shortSHA[:12]
			}
			// @i18n-ignore: GitHub Release body accompanies Chinese CHANGELOG.md
			sb.WriteString(fmt.Sprintf("- 源码提交：[`%s`](%s/%s/commit/%s)\n", shortSHA, ci.ServerURL, ci.Repository, ci.CommitSHA))
		}
		if ci.RunID != "" {
			// @i18n-ignore: GitHub Release body accompanies Chinese CHANGELOG.md
			sb.WriteString(fmt.Sprintf("- 构建日志：[%s/actions/runs/%s](%s/%s/actions/runs/%s)\n", ci.Repository, ci.RunID, ci.ServerURL, ci.Repository, ci.RunID))
		}
		// @i18n-ignore: GitHub Release body accompanies Chinese CHANGELOG.md
		sb.WriteString(fmt.Sprintf("- SLSA 构建来源验签：\n```bash\ngh attestation verify <安装包文件> --repo %s\n```\n", ci.Repository))
	}
	return sb.String()
}

// BuildAndPackageRelease 构建 Windows 安装包与 MyGo Ed25519 签名热更新套件并汇总产物摘要。
func BuildAndPackageRelease(repoRoot string, opts pkgbuild.WindowsBuildOptions) int {
	version, err := changelog.ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[release] %v\n", err)
		return 1
	}
	fmt.Print(i18n.T("cliRelease.release.buildStart", version))
	if code := pkgbuild.BuildWindowsInstaller(repoRoot, opts); code != 0 {
		return code
	}
	installerPath := filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("MoteHalo-Setup-%s.exe", version))
	hash, err := cliutil.Sha256File(installerPath)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.release.hashInstallerFailed", err))
		return 1
	}
	notes := extractChangelogNotesForVersion(repoRoot, version)
	forceUpdate := changelog.ReadForceUpdateFlag(repoRoot)
	updateFiles, bundleErr := pkgbuild.BuildMygoUpdateBundle(repoRoot, version, notes, forceUpdate)
	if bundleErr != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.release.genUpdateArchiveFailed", bundleErr))
		return 1
	}
	sumsMeta := []ReleaseAssetMeta{{Name: filepath.Base(installerPath), SHA256: hash}}
	for _, uf := range updateFiles {
		uh, uhErr := cliutil.Sha256File(uf)
		if uhErr != nil {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.release.hashUpdateAssetFailed", filepath.Base(uf), uhErr))
			return 1
		}
		sumsMeta = append(sumsMeta, ReleaseAssetMeta{Name: filepath.Base(uf), SHA256: uh})
	}
	sumsPath := filepath.Join(repoRoot, "dist", "installer", "SHA256SUMS.txt")
	if err := writeSHA256SumsFile(sumsPath, sumsMeta); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.release.writeChecksumsFailed", err))
		return 1
	}
	fmt.Print(i18n.T("cliRelease.release.releaseReady", installerPath, hash, sumsPath))
	for _, m := range sumsMeta[1:] {
		fmt.Print(i18n.T("cliRelease.release.releaseUpdateAsset", m.Name, m.SHA256))
	}
	return 0
}

type resolvedPublishPlan struct {
	version              string
	tag                  string
	releaseName          string
	owner                string
	repo                 string
	installerPath        string
	effectiveForceUpdate bool
	notes                string
}

// PublishGitHubRelease 一键封版递增版本/构建安装包与 MyGo 签名更新包并发布到公开 GitHub Releases。
func PublishGitHubRelease(repoRoot string, opts PublishReleaseOptions) int {
	if opts.BumpVersion && !opts.DryRun {
		if _, code := changelog.BumpReleaseVersion(repoRoot, opts.Notes); code != 0 {
			return code
		}
	}
	if code := changelog.ValidateChangelogConsistency(repoRoot); code != 0 {
		return code
	}

	plan, code := resolvePublishPlan(repoRoot, opts)
	if code != 0 {
		return code
	}
	if code := ensurePublishInstaller(repoRoot, plan.version, plan.installerPath, opts); code != 0 {
		return code
	}
	assetsMeta, assetsToUpload, err := buildPublishReleaseAssets(repoRoot, plan)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[publish-release] %v\n", err)
		return 1
	}
	body := buildReleaseBody(plan.notes)
	if opts.DryRun {
		printPublishDryRun(plan, assetsMeta, body)
		return 0
	}
	return executeGitHubReleasePublish(repoRoot, plan, opts, body, assetsToUpload)
}

func resolvePublishPlan(repoRoot string, opts PublishReleaseOptions) (resolvedPublishPlan, int) {
	version := strings.TrimPrefix(strings.TrimSpace(opts.Version), "v")
	if version == "" || (opts.BumpVersion && !opts.DryRun) {
		v, err := changelog.ReadVersionName(repoRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[publish-release] %v\n", err)
			return resolvedPublishPlan{}, 1
		}
		version = v
	}
	tag := strings.TrimSpace(opts.Tag)
	if tag == "" || (opts.BumpVersion && !opts.DryRun) {
		tag = "v" + version
	}
	releaseName := strings.TrimSpace(opts.ReleaseName)
	if releaseName == "" || (opts.BumpVersion && !opts.DryRun) {
		releaseName = "MoteHalo " + tag
	}
	owner, repo := resolveRepoOwnerName(repoRoot, opts.RepoOwner, opts.RepoName)
	installerPath := strings.TrimSpace(opts.InstallerPath)
	if installerPath == "" || (opts.BumpVersion && !opts.DryRun) {
		installerPath = filepath.Join(repoRoot, "dist", "installer", fmt.Sprintf("MoteHalo-Setup-%s.exe", version))
	}
	notes := strings.TrimSpace(opts.Notes)
	if (opts.BumpVersion && !opts.DryRun) || notes == "" {
		notes = extractChangelogNotesForVersion(repoRoot, version)
	}
	return resolvedPublishPlan{
		version:              version,
		tag:                  tag,
		releaseName:          releaseName,
		owner:                owner,
		repo:                 repo,
		installerPath:        installerPath,
		effectiveForceUpdate: opts.ForceUpdate || changelog.ReadForceUpdateFlag(repoRoot),
		notes:                notes,
	}, 0
}

func ensurePublishInstaller(repoRoot, version, installerPath string, opts PublishReleaseOptions) int {
	if opts.Rebuild || !cliutil.FileExists(installerPath) {
		fmt.Print(i18n.T("cliRelease.release.publishAutoBuildWin", version))
		if code := pkgbuild.BuildWindowsInstaller(repoRoot, pkgbuild.WindowsBuildOptions{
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
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.release.publishMissingInstaller", installerPath))
		return 1
	}
	return 0
}

func buildPublishReleaseAssets(repoRoot string, plan resolvedPublishPlan) ([]ReleaseAssetMeta, []string, error) {
	updateFiles, bundleErr := pkgbuild.BuildMygoUpdateBundle(repoRoot, plan.version, plan.notes, plan.effectiveForceUpdate)
	if bundleErr != nil {
		return nil, nil, bundleErr
	}
	baseAssets := append([]string{plan.installerPath}, updateFiles...)
	assetsMeta := make([]ReleaseAssetMeta, 0, len(baseAssets))
	for _, p := range baseAssets {
		h, hErr := cliutil.Sha256File(p)
		if hErr != nil {
			return nil, nil, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.hashAssetFailed", filepath.Base(p)), hErr)
		}
		assetsMeta = append(assetsMeta, ReleaseAssetMeta{Name: filepath.Base(p), SHA256: h})
	}
	sumsPath := filepath.Join(repoRoot, "dist", "installer", "SHA256SUMS.txt")
	if err := writeSHA256SumsFile(sumsPath, assetsMeta); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.writeSumsFailed"), err)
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
	return assetsMeta, assetsToUpload, nil
}

func printPublishDryRun(plan resolvedPublishPlan, assetsMeta []ReleaseAssetMeta, body string) {
	fmt.Print(i18n.T("cliRelease.release.publishDryRun",
		plan.owner, plan.repo, plan.tag, plan.releaseName, plan.effectiveForceUpdate))
	for i, am := range assetsMeta {
		fmt.Printf("    %d. %s (SHA-256: %s)\n", i+1, am.Name, am.SHA256)
	}
	fmt.Printf("\n%s\n", body)
}

func executeGitHubReleasePublish(repoRoot string, plan resolvedPublishPlan, opts PublishReleaseOptions, body string, assetsToUpload []string) int {
	token := resolveGitHubPublishToken(repoRoot, opts.Token)
	if token == "" {
		fmt.Fprintln(os.Stderr, i18n.T("cliRelease.release.publishNoToken"))
		return 1
	}
	targetCommitish := ""
	if opts.BumpVersion {
		sha, syncErr := syncReleaseBumpToRemote(repoRoot, plan.version)
		if syncErr != nil {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.release.publishPushFailed", syncErr))
			return 1
		}
		targetCommitish = sha
	}
	apiClient, uploadClient := newGitHubHTTPClients()
	relResp, err := upsertGitHubRelease(apiClient, plan.owner, plan.repo, token, plan.tag, plan.releaseName, body, targetCommitish, opts.Draft, opts.Prerelease)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.release.publishCreateFailed", err))
		return 1
	}
	if err := uploadGitHubReleaseAssetsConcurrent(apiClient, uploadClient, plan.owner, plan.repo, relResp.ID, relResp.UploadURL, token, assetsToUpload, opts.OverwriteExisting, 4); err != nil {
		fmt.Fprintf(os.Stderr, "[publish-release] %v\n", err)
		return 1
	}
	fmt.Print(i18n.T("cliRelease.release.publishDone", relResp.HTMLURL))
	return 0
}
