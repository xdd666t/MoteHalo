package changelog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PrintNextVersion 输出基于当前 version.properties 计算出的下一版本号。
func PrintNextVersion(repoRoot string) int {
	current, err := ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 读取当前版本失败: %v\n", err)
		return 1
	}
	nextVer, err := IncrementReleaseVersion(current)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 计算下一版本失败: %v\n", err)
		return 1
	}
	fmt.Println(nextVer)
	return 0
}

func normalizeChangelogBullets(rawEntries []string) []string {
	var bullets []string
	seen := make(map[string]struct{})
	for _, raw := range rawEntries {
		normalized := strings.ReplaceAll(raw, "\r\n", "\n")
		for _, line := range strings.Split(normalized, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			body := trimmed
			if strings.HasPrefix(body, "- ") || strings.HasPrefix(body, "* ") {
				body = strings.TrimSpace(body[2:])
			} else if strings.HasPrefix(body, "-") || strings.HasPrefix(body, "*") {
				body = strings.TrimSpace(body[1:])
			}
			if body == "" {
				continue
			}
			bullet := "- " + body
			if _, dup := seen[bullet]; dup {
				continue
			}
			seen[bullet] = struct{}{}
			bullets = append(bullets, bullet)
		}
	}
	return bullets
}

func appendBulletsToSection(rawText string, version string, today string, bullets []string) (string, int) {
	header := fmt.Sprintf("## v%s (%s)", version, today)
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(rawText), "\r\n", "\n"), "\n")
	existingLines := make([]string, 0, len(lines))
	existingSet := make(map[string]struct{}, len(lines))
	if len(lines) > 1 {
		for _, line := range lines[1:] {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			existingLines = append(existingLines, trimmed)
			existingSet[trimmed] = struct{}{}
		}
	}
	added := 0
	for _, b := range bullets {
		if _, exists := existingSet[b]; exists {
			continue
		}
		existingLines = append(existingLines, b)
		existingSet[b] = struct{}{}
		added++
	}
	if len(existingLines) == 0 {
		return header, 0
	}
	return header + "\n" + strings.Join(existingLines, "\n"), added
}

func writeChangelogSections(changelogPath string, preamble string, sections []ChangelogSection) error {
	var buf strings.Builder
	buf.WriteString(strings.TrimSpace(preamble))
	buf.WriteString("\n\n")
	for i, sec := range sections {
		if i > 0 {
			buf.WriteString("\n\n")
		}
		buf.WriteString(strings.TrimSpace(sec.RawText))
	}
	buf.WriteString("\n")
	return os.WriteFile(changelogPath, []byte(buf.String()), 0o644)
}

// FindChangelogSectionBody 查找指定版本在 docs/changelog/CHANGELOG.md 中的正文条目。
func FindChangelogSectionBody(repoRoot string, version string) (string, bool) {
	target, err := ParseSemVer(version)
	if err != nil {
		return "", false
	}
	rawBytes, err := os.ReadFile(ActiveChangelogPath(repoRoot))
	if err != nil {
		return "", false
	}
	_, sections := SplitChangelogSections(string(rawBytes))
	for _, sec := range sections {
		if sec.Version.Compare(target) == 0 {
			lines := strings.Split(strings.ReplaceAll(sec.RawText, "\r\n", "\n"), "\n")
			if len(lines) > 1 {
				body := strings.TrimSpace(strings.Join(lines[1:], "\n"))
				if body != "" {
					return body, true
				}
			}
		}
	}
	return "", false
}

// ExtractChangelogNotesForVersion 返回指定版本的更新说明；找不到时回退默认说明。
func ExtractChangelogNotesForVersion(repoRoot string, version string) string {
	if body, ok := FindChangelogSectionBody(repoRoot, version); ok {
		return body
	}
	return "- 常规体验优化与问题修复"
}

// RecordChangelogEntry 向「下一个待发版本」章节追加一条更新说明（不递增 version.properties）。
func RecordChangelogEntry(repoRoot string, entryText string) int {
	return RecordChangelogEntries(repoRoot, []string{entryText})
}

// RecordChangelogEntries 向「下一个待发版本」章节追加一条或多条更新说明，不修改当前已发版本号；
// 同一待发版本支持多次调用持续累积，直到正式发版或执行 changelog bump 时统一推进版本号。
func RecordChangelogEntries(repoRoot string, rawEntries []string) int {
	bullets := normalizeChangelogBullets(rawEntries)
	if len(bullets) == 0 {
		fmt.Fprintln(os.Stderr, "[changelog] 变更说明不能为空")
		return 1
	}
	current, err := ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] %v\n", err)
		return 1
	}
	nextVer, err := IncrementReleaseVersion(current)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] %v\n", err)
		return 1
	}

	changelogPath := ActiveChangelogPath(repoRoot)
	var preamble string
	var sections []ChangelogSection
	if rawBytes, readErr := os.ReadFile(changelogPath); readErr == nil {
		preamble, sections = SplitChangelogSections(string(rawBytes))
	}
	if preamble == "" {
		preamble = defaultRootPreamble()
	}

	today := time.Now().Format("2006-01-02")
	targetSemVer, _ := ParseSemVer(nextVer)
	addedCount := len(bullets)
	matched := false
	for i := range sections {
		if sections[i].Version.Compare(targetSemVer) == 0 {
			updatedRaw, added := appendBulletsToSection(sections[i].RawText, nextVer, today, bullets)
			sections[i].RawText = updatedRaw
			addedCount = added
			matched = true
			break
		}
	}
	if !matched {
		newSectionRaw := fmt.Sprintf("## v%s (%s)\n%s", nextVer, today, strings.Join(bullets, "\n"))
		sections = append([]ChangelogSection{{Version: targetSemVer, RawText: newSectionRaw}}, sections...)
	}

	if err := os.MkdirAll(filepath.Dir(changelogPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 创建目录失败: %v\n", err)
		return 1
	}
	if err := writeChangelogSections(changelogPath, preamble, sections); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 写入 %s 失败: %v\n", ActiveChangelogRelPath, err)
		return 1
	}
	if err := NormalizeAndArchiveRootChangelog(repoRoot); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 归档整理失败: %v\n", err)
		return 1
	}
	fmt.Printf("[changelog] 已向待发版本 v%s 追加 %d 条更新说明（当前版本 %s 保持不变，发版时统一封版推进）\n", nextVer, addedCount, current)
	return 0
}

// BumpReleaseVersion 将版本正式推进至下一个发布版本并同步 version.properties / mygo.config.ts / web/package.json。
// 若 docs/changelog/CHANGELOG.md 已有该版本的待发累积章节，则保留全部已有条目并刷新日期（显式提供 extraNotes 时一并追加）；
// 若尚未创建待发章节，则写入 extraNotes（为空时回退为默认提示文案）。
func BumpReleaseVersion(repoRoot string, extraNotes string) (string, int) {
	current, err := ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] %v\n", err)
		return "", 1
	}
	nextVer, err := IncrementReleaseVersion(current)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] %v\n", err)
		return "", 1
	}

	extraBullets := normalizeChangelogBullets([]string{extraNotes})
	_, hasPending := FindChangelogSectionBody(repoRoot, nextVer)
	if !hasPending && len(extraBullets) == 0 {
		extraBullets = []string{"- 常规体验优化与问题修复"}
	}

	changelogPath := ActiveChangelogPath(repoRoot)
	var preamble string
	var sections []ChangelogSection
	if rawBytes, readErr := os.ReadFile(changelogPath); readErr == nil {
		preamble, sections = SplitChangelogSections(string(rawBytes))
	}
	if preamble == "" {
		preamble = defaultRootPreamble()
	}

	today := time.Now().Format("2006-01-02")
	targetSemVer, _ := ParseSemVer(nextVer)
	matched := false
	for i := range sections {
		if sections[i].Version.Compare(targetSemVer) == 0 {
			updatedRaw, _ := appendBulletsToSection(sections[i].RawText, nextVer, today, extraBullets)
			sections[i].RawText = updatedRaw
			matched = true
			break
		}
	}
	if !matched {
		newSectionRaw := fmt.Sprintf("## v%s (%s)\n%s", nextVer, today, strings.Join(extraBullets, "\n"))
		sections = append([]ChangelogSection{{Version: targetSemVer, RawText: newSectionRaw}}, sections...)
	}

	if err := os.MkdirAll(filepath.Dir(changelogPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 创建目录失败: %v\n", err)
		return "", 1
	}
	if err := writeChangelogSections(changelogPath, preamble, sections); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 写入 %s 失败: %v\n", ActiveChangelogRelPath, err)
		return "", 1
	}
	if err := WriteVersionName(repoRoot, nextVer); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 写入 version.properties 失败: %v\n", err)
		return "", 1
	}
	if err := NormalizeAndArchiveRootChangelog(repoRoot); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 归档整理失败: %v\n", err)
		return "", 1
	}
	fmt.Printf("[changelog] 已封版推进版本 %s -> %s 并同步 version.properties / mygo.config.ts / web/package.json / %s\n", current, nextVer, ActiveChangelogRelPath)
	return nextVer, 0
}

// ValidateChangelogConsistency 校验 version.properties、副版本文件与活动 CHANGELOG.md 的结构与版本一致性。
// 允许 CHANGELOG.md 顶部章节等于当前版本（已发版态）或下一个待发版本（日常累积态）。
func ValidateChangelogConsistency(repoRoot string) int {
	ver, err := ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] %v\n", err)
		return 1
	}
	if strings.Contains(ver, "4") {
		fmt.Fprintf(os.Stderr, "[changelog] version.properties 版本号包含禁用数字 4: %s\n", ver)
		return 1
	}
	nextVer, err := IncrementReleaseVersion(ver)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 计算下一版本失败: %v\n", err)
		return 1
	}
	changelogPath := ActiveChangelogPath(repoRoot)
	rawBytes, err := os.ReadFile(changelogPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] 读取 %s 失败: %v\n", ActiveChangelogRelPath, err)
		return 1
	}
	_, sections := SplitChangelogSections(string(rawBytes))
	if len(sections) == 0 {
		fmt.Fprintf(os.Stderr, "[changelog] %s 未找到任何版本章节\n", ActiveChangelogRelPath)
		return 1
	}
	if len(sections) > rootChangelogMaxSections {
		fmt.Fprintf(os.Stderr, "[changelog] %s 版本章节数 (%d) 超过上限 %d\n", ActiveChangelogRelPath, len(sections), rootChangelogMaxSections)
		return 1
	}

	seen := make(map[string]struct{}, len(sections))
	for i, sec := range sections {
		secVer := sec.Version.String()
		if strings.Contains(secVer, "4") {
			fmt.Fprintf(os.Stderr, "[changelog] CHANGELOG.md 包含禁用数字 4 的版本章节: v%s\n", secVer)
			return 1
		}
		if _, dup := seen[secVer]; dup {
			fmt.Fprintf(os.Stderr, "[changelog] CHANGELOG.md 存在重复版本章节: v%s\n", secVer)
			return 1
		}
		seen[secVer] = struct{}{}
		if i > 0 && sections[i-1].Version.Compare(sec.Version) <= 0 {
			fmt.Fprintf(os.Stderr, "[changelog] CHANGELOG.md 版本章节未按严格降序排列: v%s 位于 v%s 之前\n", sections[i-1].Version.String(), secVer)
			return 1
		}
		lines := strings.Split(sec.RawText, "\n")
		body := ""
		if len(lines) > 1 {
			body = strings.TrimSpace(strings.Join(lines[1:], "\n"))
		}
		if body == "" {
			fmt.Fprintf(os.Stderr, "[changelog] CHANGELOG.md 版本章节 v%s 内容为空\n", secVer)
			return 1
		}
	}

	topVer := sections[0].Version.String()
	if topVer != ver && topVer != nextVer {
		fmt.Fprintf(os.Stderr, "[changelog] 顶部版本不一致: CHANGELOG.md 为 v%s, 期望为当前版本 v%s 或待发版本 v%s\n", topVer, ver, nextVer)
		return 1
	}
	if err := validateSecondaryVersionFiles(repoRoot, ver); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] %v\n", err)
		return 1
	}
	if topVer == nextVer {
		fmt.Printf("[changelog] 校验通过: 当前版本 v%s，待发章节 v%s 累积中 (CHANGELOG 共 %d 个版本章节)\n", ver, nextVer, len(sections))
	} else {
		fmt.Printf("[changelog] 校验通过: 当前版本 v%s (CHANGELOG 共 %d 个版本章节)\n", ver, len(sections))
	}
	return 0
}

func validateSecondaryVersionFiles(repoRoot string, expected string) error {
	mygoPath := filepath.Join(repoRoot, "mygo.config.ts")
	if raw, err := os.ReadFile(mygoPath); err == nil {
		if m := mygoVersionRegex.FindString(string(raw)); m != "" {
			want := fmt.Sprintf(`version: "%s"`, expected)
			if m != want {
				return fmt.Errorf("mygo.config.ts 版本号不一致: 发现 %s, 期望 %s", m, want)
			}
		}
	}
	webPkgPath := filepath.Join(repoRoot, "web", "package.json")
	if raw, err := os.ReadFile(webPkgPath); err == nil {
		if loc := pkgJSONVersionRegex.FindIndex(raw); loc != nil {
			got := string(raw[loc[0]:loc[1]])
			want := fmt.Sprintf(`"version": "%s"`, expected)
			if got != want {
				return fmt.Errorf("web/package.json 顶层版本号不一致: 发现 %s, 期望 %s", got, want)
			}
		}
	}
	return nil
}

// NormalizeChangelogCommand 执行 CHANGELOG.md 整理与归档。
func NormalizeChangelogCommand(repoRoot string) int {
	if err := NormalizeAndArchiveRootChangelog(repoRoot); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] normalize 失败: %v\n", err)
		return 1
	}
	fmt.Println("[changelog] 整理与归档完成")
	return 0
}
