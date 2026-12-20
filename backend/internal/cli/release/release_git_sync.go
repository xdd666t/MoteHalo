package release

import (
	"motehalo/backend/internal/cli/cliutil"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/core/i18n"
)

// releaseBumpPaths 为封版（changelog bump）会改动的全部文件/目录。
var releaseBumpPaths = []string{
	"version.properties",
	"mygo.config.ts",
	"web/package.json",
	"docs/changelog",
}

// syncReleaseBumpToRemote 仅提交封版涉及的文件并推送当前分支，返回已在远端存在的 HEAD 完整 SHA。
// 若封版文件无改动（例如已手动提交），只推送并返回 HEAD。
func syncReleaseBumpToRemote(repoRoot, version string) (string, error) {
	return syncAndPushReleaseAtomic(repoRoot, version, "", true, true, false)
}

// syncAndPushReleaseAtomic 校验工作树（可选）、仅提交封版文件，并原子推送分支与可选 Tag，返回远端 HEAD 完整 SHA。
// 当 pushTag=true 时使用 `git push --atomic origin HEAD +refs/tags/<tag>`，保证提交与标签在远端原子一致，
// 从根源杜绝 tag 落点落后于 version.properties 的失配失败。
func syncAndPushReleaseAtomic(repoRoot, version, tag string, commitBump, allowDirty, pushTag bool) (string, error) {
	git := func(args ...string) (cliutil.RunCaptureResult, error) {
		res, err := cliutil.RunCapture(repoRoot, nil, "git", args...)
		out := strings.TrimSpace(res.Stderr + "\n" + res.Stdout)
		if err != nil || res.ExitCode != 0 {
			hint := ""
			if strings.Contains(out, "Author identity unknown") || strings.Contains(out, "empty ident name") {
				hint = i18n.T("cliRelease.release.gitConfigHint")
			}
			if err != nil {
				return res, fmt.Errorf("%s: %w", i18n.T("cliRelease.release.gitExit", strings.Join(args, " "), res.ExitCode, out, hint), err)
			}
			return res, fmt.Errorf("%s", i18n.T("cliRelease.release.gitExit", strings.Join(args, " "), res.ExitCode, out, hint))
		}
		return res, nil
	}

	if !allowDirty {
		dirtyRes, err := git("status", "--porcelain")
		if err != nil {
			return "", err
		}
		if lines := nonBumpDirtyLines(dirtyRes.Stdout); len(lines) > 0 {
			return "", fmt.Errorf("%s", i18n.T("cliRelease.release.dirtyNonBump", len(lines), lines[0]))
		}
	}

	if commitBump {
		// 仅纳入实际存在的路径，避免 git pathspec 不匹配导致 128。
		paths := make([]string, 0, len(releaseBumpPaths))
		for _, p := range releaseBumpPaths {
			if _, statErr := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(p))); statErr == nil {
				paths = append(paths, p)
			}
		}
		if len(paths) == 0 {
			return "", fmt.Errorf("%s", i18n.T("cliRelease.release.noBumpFiles"))
		}

		if _, err := git(append([]string{"add", "-A", "--"}, paths...)...); err != nil {
			return "", err
		}
		diff, diffErr := cliutil.RunCapture(repoRoot, nil, "git", append([]string{"diff", "--cached", "--quiet", "--"}, paths...)...)
		if diffErr != nil && diff.ExitCode != 1 { // cliutil.RunCapture 对非 0 退出码返回 err；diff --quiet 的 1 表示有差异
			return "", fmt.Errorf("git diff --cached: %w %s", diffErr, strings.TrimSpace(diff.Stderr))
		}
		if diff.ExitCode != 0 { // 1 表示存在已暂存改动
			commitArgs := append([]string{"commit", "-q", "-m", "chore(release): bump version to v" + version, "--"}, paths...)
			if _, err := git(commitArgs...); err != nil {
				return "", err
			}
		}
	}

	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(head.Stdout)
	if sha == "" {
		return "", fmt.Errorf("%s", i18n.T("cliRelease.release.resolveHeadFailed"))
	}

	cleanTag := strings.TrimSpace(tag)
	if pushTag && cleanTag != "" {
		if _, err := git("tag", "-f", cleanTag, sha); err != nil {
			return "", err
		}
		if _, err := git("push", "--atomic", "origin", "HEAD", "+refs/tags/"+cleanTag); err != nil {
			return "", err
		}
		return sha, nil
	}

	if _, err := git("push", "origin", "HEAD"); err != nil {
		return "", err
	}
	return sha, nil
}

func nonBumpDirtyLines(porcelain string) []string {
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(porcelain, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \t")
		if len(line) < 4 {
			continue
		}
		pathPart := strings.TrimSpace(line[3:])
		if idx := strings.LastIndex(pathPart, " -> "); idx >= 0 {
			pathPart = strings.TrimSpace(pathPart[idx+4:])
		}
		pathPart = filepath.ToSlash(strings.Trim(pathPart, `"`))
		if isReleaseBumpPath(pathPart) {
			continue
		}
		out = append(out, pathPart)
	}
	return out
}

func isReleaseBumpPath(slashPath string) bool {
	for _, p := range releaseBumpPaths {
		if slashPath == p || strings.HasPrefix(slashPath, p+"/") {
			return true
		}
	}
	return false
}
