package release

import (
	"motehalo/backend/internal/cli/cliutil"
	"motehalo/backend/internal/cli/release/changelog"
	"motehalo/backend/internal/cli/release/pkgbuild"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ShipCloudReleaseOptions 定义纯 Go 一键云端发版触发参数（替代脆弱的 PowerShell 脚本）。
type ShipCloudReleaseOptions struct {
	Bump        bool
	DryRun      bool
	Draft       bool
	Prerelease  bool
	ForceUpdate bool
	AllowDirty  bool
	NoPush      bool
	Dispatch    bool
	Watch       bool
	Notes       string
	Ref         string
	RepoOwner   string
	RepoName    string
	Token       string
}

func resolveRepoOwnerName(repoRoot, explicitOwner, explicitRepo string) (string, string) {
	owner := strings.TrimSpace(explicitOwner)
	repo := strings.TrimSpace(explicitRepo)
	if owner == "" || repo == "" {
		if _, gh, err := pkgbuild.MygoUpdateConfig(repoRoot); err == nil {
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
		repo = "motehalo"
	}
	return owner, repo
}

// ShipCloudRelease 一键本地极速预检、可选封版、原子推送分支+标签（或 workflow_dispatch）触发云端三端原子发版。
func ShipCloudRelease(repoRoot string, opts ShipCloudReleaseOptions) int {
	cliutil.SetupToolPaths(repoRoot)
	owner, repo := resolveRepoOwnerName(repoRoot, opts.RepoOwner, opts.RepoName)

	ref := strings.TrimSpace(opts.Ref)
	if res, err := cliutil.RunCapture(repoRoot, nil, "git", "rev-parse", "--abbrev-ref", "HEAD"); err == nil && res.ExitCode == 0 {
		branch := strings.TrimSpace(res.Stdout)
		if branch != "" && branch != "HEAD" {
			if ref == "" || ref != branch {
				ref = branch
			}
		}
	}
	if ref == "" {
		ref = "main"
	}

	if !opts.AllowDirty {
		if res, err := cliutil.RunCapture(repoRoot, nil, "git", "status", "--porcelain"); err == nil && res.ExitCode == 0 {
			if dirty := nonBumpDirtyLines(res.Stdout); len(dirty) > 0 {
				fmt.Fprintf(os.Stderr, "[release ship] 工作区存在未提交改动（共 %d 项，首个为 %s）；请先提交/暂存或传入 --allow-dirty\n", len(dirty), dirty[0])
				return 1
			}
		}
	}

	if opts.Bump {
		if _, code := changelog.BumpReleaseVersion(repoRoot, opts.Notes); code != 0 {
			return code
		}
	}
	if code := changelog.ValidateChangelogConsistency(repoRoot); code != 0 {
		return code
	}

	version, err := changelog.ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[release ship] %v\n", err)
		return 1
	}
	tag := "v" + version
	useDispatch := opts.Dispatch || opts.DryRun || opts.Draft || opts.Prerelease || opts.ForceUpdate

	fmt.Printf("[release ship] 目标版本: %s (branch=%s, repo=%s/%s)\n", tag, ref, owner, repo)

	if !opts.NoPush {
		pushTag := !useDispatch
		sha, syncErr := syncAndPushReleaseAtomic(repoRoot, version, tag, opts.Bump, opts.AllowDirty, pushTag)
		if syncErr != nil {
			fmt.Fprintf(os.Stderr, "[release ship] 原子同步远端失败: %v\n", syncErr)
			return 1
		}
		if pushTag {
			fmt.Printf("[release ship] 已原子推送提交 %s 与标签 %s，云端三端发版流水线已启动。\n", shortSHA(sha), tag)
			fmt.Printf("  Actions: https://github.com/%s/%s/actions/workflows/release.yml\n", owner, repo)
			fmt.Printf("  Release: https://github.com/%s/%s/releases/tag/%s\n", owner, repo, tag)
			if opts.Watch {
				watchLatestReleaseRun(repoRoot, owner, repo)
			}
			return 0
		}
		fmt.Printf("[release ship] 已推送分支提交 %s\n", shortSHA(sha))
	}

	token := resolveGitHubPublishToken(repoRoot, opts.Token)
	if token == "" {
		fmt.Fprintln(os.Stderr, "[release ship] 未检测到 GitHub 凭据，请设置 GITHUB_TOKEN / GH_TOKEN、登录 `gh auth login` 或配置 local.properties")
		return 1
	}
	apiClient, _ := newGitHubHTTPClients()
	inputs := map[string]string{
		"draft":        strconv.FormatBool(opts.Draft),
		"prerelease":   strconv.FormatBool(opts.Prerelease),
		"force_update": strconv.FormatBool(opts.ForceUpdate),
		"dry_run":      strconv.FormatBool(opts.DryRun),
	}
	if err := dispatchGitHubWorkflow(apiClient, owner, repo, token, "release.yml", ref, inputs); err != nil {
		fmt.Fprintf(os.Stderr, "[release ship] 触发云端 release.yml 失败: %v\n", err)
		return 1
	}
	fmt.Printf("[release ship] 已触发云端三端发版流水线 (ref=%s, dry_run=%v, draft=%v)\n", ref, opts.DryRun, opts.Draft)
	fmt.Printf("  Actions: https://github.com/%s/%s/actions/workflows/release.yml\n", owner, repo)
	if !opts.DryRun {
		fmt.Printf("  Release: https://github.com/%s/%s/releases/tag/%s\n", owner, repo, tag)
	}
	if opts.Watch {
		watchLatestReleaseRun(repoRoot, owner, repo)
	}
	return 0
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func watchLatestReleaseRun(repoRoot, owner, repo string) {
	if cliutil.ResolveBinary("gh") == "gh" {
		// gh 不在 PATH 中则跳过跟盯
		return
	}
	fmt.Println("[release ship] 等待云端 Run 创建并实时跟盯进度...")
	time.Sleep(3 * time.Second)
	res, err := cliutil.RunCapture(repoRoot, nil, "gh", "run", "list", "--repo", owner+"/"+repo, "--workflow", "release.yml", "--limit", "1", "--json", "databaseId", "--jq", ".[0].databaseId")
	if err != nil || res.ExitCode != 0 {
		return
	}
	runID := strings.TrimSpace(res.Stdout)
	if runID == "" {
		return
	}
	_ = cliutil.RunStreaming(repoRoot, nil, "gh", "run", "watch", runID, "--repo", owner+"/"+repo, "--exit-status")
}

// PrepareReleaseOptions 定义 CI Wave-1 原子 Draft Release 准备命令参数。
type PrepareReleaseOptions struct {
	Version           string
	Tag               string
	RepoOwner         string
	RepoName          string
	Token             string
	Draft             bool
	Prerelease        bool
	DryRun            bool
	RequireUpdaterKey bool
	GitHubOutputPath  string
}

// PrepareReleaseCommand 在 CI Wave-1 校验版本与标签一致性，并幂等创建/复用 Draft Release（若已被本机发版公开则保留非草稿态避免下架）。
func PrepareReleaseCommand(repoRoot string, opts PrepareReleaseOptions) int {
	version, err := changelog.ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[release prepare] %v\n", err)
		return 1
	}
	if explicitVer := strings.TrimPrefix(strings.TrimSpace(opts.Version), "v"); explicitVer != "" && explicitVer != version {
		fmt.Fprintf(os.Stderr, "[release prepare] 指定版本 v%s 与 version.properties (v%s) 不一致\n", explicitVer, version)
		return 1
	}
	tag := strings.TrimSpace(opts.Tag)
	if tag == "" {
		tag = "v" + version
	} else if tag != "v"+version {
		fmt.Fprintf(os.Stderr, "[release prepare] Tag %s 与 version.properties (v%s) 不一致，请先执行 changelog bump 并原子推送提交与标签\n", tag, version)
		return 1
	}
	if opts.RequireUpdaterKey && strings.TrimSpace(os.Getenv(pkgbuild.MygoUpdateKeyEnv)) == "" {
		fmt.Fprintf(os.Stderr, "[release prepare] 缺少仓库 Secret %s\n", pkgbuild.MygoUpdateKeyEnv)
		return 1
	}

	outKV := map[string]string{
		"version":    version,
		"tag":        tag,
		"release_id": "0",
		"upload_url": "",
		"was_draft":  "true",
	}

	if !opts.DryRun {
		owner, repo := resolveRepoOwnerName(repoRoot, opts.RepoOwner, opts.RepoName)
		token := resolveGitHubPublishToken(repoRoot, opts.Token)
		if token == "" {
			fmt.Fprintln(os.Stderr, "[release prepare] 缺少 GITHUB_TOKEN 凭据")
			return 1
		}
		notes := extractChangelogNotesForVersion(repoRoot, version)
		body := buildReleaseBody(notes)
		apiClient, _ := newGitHubHTTPClients()
		// 默认创建 Draft Release 保证原子性；若该 Tag 已被本机应急发布设为正式版，则 preservePublished=true 保持正式态并由云端补全三端资产。
		rel, upErr := upsertGitHubReleaseEx(apiClient, owner, repo, token, tag, "MoteHalo "+tag, body, strings.TrimSpace(os.Getenv("GITHUB_SHA")), true, opts.Prerelease, true)
		if upErr != nil {
			fmt.Fprintf(os.Stderr, "[release prepare] 创建/复用 Draft Release 失败: %v\n", upErr)
			return 1
		}
		outKV["release_id"] = strconv.FormatInt(rel.ID, 10)
		outKV["upload_url"] = rel.UploadURL
		outKV["was_draft"] = strconv.FormatBool(rel.Draft)
		fmt.Printf("[release prepare] Release 就绪: id=%d tag=%s draft=%v url=%s\n", rel.ID, tag, rel.Draft, rel.HTMLURL)
	} else {
		fmt.Printf("[release prepare] Dry-Run 校验通过: version=%s tag=%s\n", version, tag)
	}

	if outPath := strings.TrimSpace(opts.GitHubOutputPath); outPath != "" {
		if err := appendGitHubOutputKV(outPath, outKV); err != nil {
			fmt.Fprintf(os.Stderr, "[release prepare] 写入 GITHUB_OUTPUT 失败: %v\n", err)
			return 1
		}
	}
	return 0
}

func appendGitHubOutputKV(path string, kv map[string]string) error {
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, k := range keys {
		if _, err := fmt.Fprintf(f, "%s=%s\n", k, kv[k]); err != nil {
			return err
		}
	}
	return nil
}

// ReleaseAssetChecksum 记录单个发布资产的名称、字节数与 SHA-256 摘要，用于在 CI Job 间轻量传递（零 220MB 重复下载）。
type ReleaseAssetChecksum struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// UploadAssetsOptions 定义 CI Wave-2 并发资产上传与轻量校验清单输出参数。
type UploadAssetsOptions struct {
	ReleaseID    int64
	UploadURL    string
	RepoOwner    string
	RepoName     string
	Token        string
	ChecksumsOut string
	DryRun       bool
	Overwrite    bool
	Files        []string
}

// UploadAssetsCommand 计算资产 SHA-256、写出轻量 JSON 清单，并在非 DryRun 时并发上传至目标 Draft Release。
func UploadAssetsCommand(repoRoot string, opts UploadAssetsOptions) int {
	expanded, err := expandAssetPatterns(repoRoot, opts.Files)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[release upload-assets] %v\n", err)
		return 1
	}
	if len(expanded) == 0 {
		fmt.Fprintln(os.Stderr, "[release upload-assets] 未匹配到任何待上传资产文件")
		return 1
	}

	records := make([]ReleaseAssetChecksum, 0, len(expanded))
	for _, p := range expanded {
		st, statErr := os.Stat(p)
		if statErr != nil {
			fmt.Fprintf(os.Stderr, "[release upload-assets] 读取文件信息失败 (%s): %v\n", p, statErr)
			return 1
		}
		sum, hErr := cliutil.Sha256File(p)
		if hErr != nil {
			fmt.Fprintf(os.Stderr, "[release upload-assets] 计算 SHA-256 失败 (%s): %v\n", p, hErr)
			return 1
		}
		records = append(records, ReleaseAssetChecksum{
			Name:   filepath.Base(p),
			Size:   st.Size(),
			SHA256: sum,
		})
	}

	if outPath := strings.TrimSpace(opts.ChecksumsOut); outPath != "" {
		if !filepath.IsAbs(outPath) {
			outPath = filepath.Join(repoRoot, outPath)
		}
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "[release upload-assets] 创建输出目录失败: %v\n", err)
			return 1
		}
		raw, _ := json.MarshalIndent(records, "", "  ")
		if err := os.WriteFile(outPath, append(raw, '\n'), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "[release upload-assets] 写入校验清单失败: %v\n", err)
			return 1
		}
		fmt.Printf("[release upload-assets] 已输出 %d 份资产 SHA-256 -> %s\n", len(records), outPath)
	}

	if opts.DryRun {
		fmt.Printf("[release upload-assets] Dry-Run 模式，已校验 %d 份资产（跳过上传）\n", len(records))
		return 0
	}
	if opts.ReleaseID <= 0 || strings.TrimSpace(opts.UploadURL) == "" {
		fmt.Fprintln(os.Stderr, "[release upload-assets] 缺少 --release-id 或 --upload-url")
		return 1
	}
	owner, repo := resolveRepoOwnerName(repoRoot, opts.RepoOwner, opts.RepoName)
	token := resolveGitHubPublishToken(repoRoot, opts.Token)
	if token == "" {
		fmt.Fprintln(os.Stderr, "[release upload-assets] 缺少 GITHUB_TOKEN 凭据")
		return 1
	}
	apiClient, uploadClient := newGitHubHTTPClients()
	if err := uploadGitHubReleaseAssetsConcurrent(apiClient, uploadClient, owner, repo, opts.ReleaseID, opts.UploadURL, token, expanded, opts.Overwrite, 4); err != nil {
		fmt.Fprintf(os.Stderr, "[release upload-assets] %v\n", err)
		return 1
	}
	fmt.Printf("[release upload-assets] 已并发上传 %d 份资产至 Release #%d\n", len(expanded), opts.ReleaseID)
	return 0
}

func expandAssetPatterns(repoRoot string, patterns []string) ([]string, error) {
	seen := make(map[string]bool)
	var files []string
	for _, raw := range patterns {
		pat := strings.TrimSpace(raw)
		if pat == "" {
			continue
		}
		if !filepath.IsAbs(pat) {
			if _, statErr := os.Stat(pat); statErr != nil {
				pat = filepath.Join(repoRoot, pat)
			}
		}
		matches, globErr := filepath.Glob(pat)
		if globErr != nil {
			return nil, fmt.Errorf("无效文件模式 %q: %w", raw, globErr)
		}
		if len(matches) == 0 && cliutil.FileExists(pat) {
			matches = []string{pat}
		}
		sort.Strings(matches)
		for _, m := range matches {
			if !cliutil.FileExists(m) {
				continue
			}
			abs, _ := filepath.Abs(m)
			if !seen[abs] {
				seen[abs] = true
				files = append(files, abs)
			}
		}
	}
	return files, nil
}

// AtomicPublishOptions 定义 CI Wave-3 零下载汇总与原子发布参数。
type AtomicPublishOptions struct {
	Version       string
	ReleaseID     int64
	UploadURL     string
	RepoOwner     string
	RepoName      string
	Token         string
	ChecksumsGlob string // 逗号分隔的 checksums JSON 路径或通配符
	ManifestDir   string // 含 5 份 update-*.json 的轻量目录
	OutDir        string // 写出最终 SHA256SUMS.txt 与 motehalo.rb 的目录
	ExpectedCount int    // 期望至少包含的非清单二进制/安装包数量
	Publish       bool   // false 仅生成 SHA256SUMS.txt + motehalo.rb（便于先做 SLSA 证明）；true 执行清单上传 + 原子转正
	KeepDraft     bool
	Prerelease    bool
	DryRun        bool
}

// AtomicPublishCommand 汇总三端轻量 JSON 校验清单生成合并 SHA256SUMS.txt 与真实哈希 motehalo.rb，并在 --publish 时上传全部清单并原子转正 Draft Release。
func AtomicPublishCommand(repoRoot string, opts AtomicPublishOptions) int {
	ver := strings.TrimPrefix(strings.TrimSpace(opts.Version), "v")
	if ver == "" {
		v, err := changelog.ReadVersionName(repoRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[release atomic-publish] %v\n", err)
			return 1
		}
		ver = v
	}
	outDir := strings.TrimSpace(opts.OutDir)
	if outDir == "" {
		outDir = filepath.Join(repoRoot, "dist", "final-manifests")
	} else if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(repoRoot, outDir)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[release atomic-publish] 创建输出目录失败: %v\n", err)
		return 1
	}

	byName, err := loadReleaseChecksumsByGlob(repoRoot, opts.ChecksumsGlob)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[release atomic-publish] %v\n", err)
		return 1
	}
	if opts.ExpectedCount > 0 && len(byName) < opts.ExpectedCount {
		fmt.Fprintf(os.Stderr, "[release atomic-publish] 资产数量不足: 仅收集到 %d 份，期望至少 %d 份，拒绝发布残缺版本\n", len(byName), opts.ExpectedCount)
		return 1
	}
	sumsPath, caskPath, err := writeAtomicPublishManifests(outDir, ver, byName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[release atomic-publish] %v\n", err)
		return 1
	}
	fmt.Printf("[release atomic-publish] 已零下载汇总 %d 份三端制品 SHA-256 并生成 SHA256SUMS.txt + motehalo.rb -> %s\n", len(byName), outDir)

	if !opts.Publish || opts.DryRun {
		return 0
	}
	return publishAtomicReleaseFiles(repoRoot, opts, len(byName), sumsPath, caskPath)
}

func loadReleaseChecksumsByGlob(repoRoot, checksumsGlob string) (map[string]ReleaseAssetChecksum, error) {
	var patterns []string
	for _, p := range strings.Split(checksumsGlob, ",") {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			patterns = append(patterns, trimmed)
		}
	}
	jsonFiles, err := expandAssetPatterns(repoRoot, patterns)
	if err != nil {
		return nil, err
	}
	if len(jsonFiles) == 0 {
		return nil, fmt.Errorf("未找到任何校验清单 JSON (%s)", checksumsGlob)
	}
	byName := make(map[string]ReleaseAssetChecksum)
	for _, jf := range jsonFiles {
		raw, rErr := os.ReadFile(jf)
		if rErr != nil {
			return nil, fmt.Errorf("读取 %s 失败: %w", jf, rErr)
		}
		var recs []ReleaseAssetChecksum
		if uErr := json.Unmarshal(raw, &recs); uErr != nil {
			return nil, fmt.Errorf("解析 %s 失败: %w", jf, uErr)
		}
		for _, rec := range recs {
			if rec.Name == "" || rec.SHA256 == "" || isReleaseManifestAsset(rec.Name) {
				continue
			}
			byName[rec.Name] = rec
		}
	}
	return byName, nil
}

func writeAtomicPublishManifests(outDir, ver string, byName map[string]ReleaseAssetChecksum) (string, string, error) {
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)

	var lines []string
	var arm64SHA, amd64SHA string
	for _, n := range names {
		rec := byName[n]
		sumLower := strings.ToLower(rec.SHA256)
		lines = append(lines, fmt.Sprintf("%s  %s", sumLower, rec.Name))
		if strings.HasSuffix(rec.Name, "-darwin-arm64.dmg") {
			arm64SHA = sumLower
		} else if strings.HasSuffix(rec.Name, "-darwin-amd64.dmg") {
			amd64SHA = sumLower
		}
	}
	sumsPath := filepath.Join(outDir, "SHA256SUMS.txt")
	if err := os.WriteFile(sumsPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return "", "", fmt.Errorf("写入 SHA256SUMS.txt 失败: %w", err)
	}
	caskPath := filepath.Join(outDir, "motehalo.rb")
	if err := os.WriteFile(caskPath, []byte(pkgbuild.RenderHomebrewCask(ver, arm64SHA, amd64SHA)), 0o644); err != nil {
		return "", "", fmt.Errorf("写入 motehalo.rb 失败: %w", err)
	}
	return sumsPath, caskPath, nil
}

func publishAtomicReleaseFiles(repoRoot string, opts AtomicPublishOptions, assetCount int, sumsPath, caskPath string) int {
	if opts.ReleaseID <= 0 || strings.TrimSpace(opts.UploadURL) == "" {
		fmt.Fprintln(os.Stderr, "[release atomic-publish] --publish 缺少 --release-id 或 --upload-url")
		return 1
	}
	owner, repo := resolveRepoOwnerName(repoRoot, opts.RepoOwner, opts.RepoName)
	token := resolveGitHubPublishToken(repoRoot, opts.Token)
	if token == "" {
		fmt.Fprintln(os.Stderr, "[release atomic-publish] 缺少 GITHUB_TOKEN 凭据")
		return 1
	}
	toUpload := []string{sumsPath, caskPath}
	if mDir := strings.TrimSpace(opts.ManifestDir); mDir != "" {
		if !filepath.IsAbs(mDir) {
			mDir = filepath.Join(repoRoot, mDir)
		}
		if mFiles, gErr := filepath.Glob(filepath.Join(mDir, "update-*.json")); gErr == nil {
			sort.Strings(mFiles)
			toUpload = append(toUpload, mFiles...)
		}
	}
	apiClient, uploadClient := newGitHubHTTPClients()
	if err := uploadGitHubReleaseAssetsConcurrent(apiClient, uploadClient, owner, repo, opts.ReleaseID, opts.UploadURL, token, toUpload, true, 4); err != nil {
		fmt.Fprintf(os.Stderr, "[release atomic-publish] 上传最终清单失败: %v\n", err)
		return 1
	}
	if opts.KeepDraft {
		fmt.Printf("[release atomic-publish] 已按要求保持 Draft 态（%d 份清单上传完毕）\n", len(toUpload))
		return 0
	}
	pubResp, pubErr := publishGitHubRelease(apiClient, owner, repo, token, opts.ReleaseID, opts.Prerelease)
	if pubErr != nil {
		fmt.Fprintf(os.Stderr, "[release atomic-publish] 原子转正 Draft Release 失败: %v\n", pubErr)
		return 1
	}
	fmt.Printf("[release atomic-publish] 原子发布成功 (%d 份三端制品 + %d 份清单): %s\n", assetCount, len(toUpload), pubResp.HTMLURL)
	return 0
}
