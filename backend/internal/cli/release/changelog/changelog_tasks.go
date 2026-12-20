package changelog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "motehalo/backend/internal/cli/release/locales"
	"motehalo/backend/internal/core/i18n"
)

// PrintNextVersion 输出基于当前 version.properties 计算出的下一版本号。
func PrintNextVersion(repoRoot string) int {
	current, err := ReadVersionName(repoRoot)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.readCurrentFailed", err))
		return 1
	}
	nextVer, err := IncrementReleaseVersion(current)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.calcNextFailed", err))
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
	// @i18n-ignore: CHANGELOG.md body stays Chinese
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
		fmt.Fprintln(os.Stderr, i18n.T("cliRelease.changelog.emptyNotes"))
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
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.mkdirFailed", err))
		return 1
	}
	if err := writeChangelogSections(changelogPath, preamble, sections); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.writeFileFailed", ActiveChangelogRelPath, err))
		return 1
	}
	if err := NormalizeAndArchiveRootChangelog(repoRoot); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.archiveFailed", err))
		return 1
	}
	fmt.Print(i18n.T("cliRelease.changelog.addedEntries", nextVer, addedCount, current))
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
		// @i18n-ignore: CHANGELOG.md body stays Chinese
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
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.mkdirFailed", err))
		return "", 1
	}
	if err := writeChangelogSections(changelogPath, preamble, sections); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.writeFileFailed", ActiveChangelogRelPath, err))
		return "", 1
	}
	if err := WriteVersionName(repoRoot, nextVer); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.writeVersionFailed", err))
		return "", 1
	}
	if err := NormalizeAndArchiveRootChangelog(repoRoot); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.archiveFailed", err))
		return "", 1
	}
	fmt.Print(i18n.T("cliRelease.changelog.bumped", current, nextVer, ActiveChangelogRelPath))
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
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.forbiddenDigit4", ver))
		return 1
	}
	nextVer, err := IncrementReleaseVersion(ver)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.calcNextFailed", err))
		return 1
	}
	changelogPath := ActiveChangelogPath(repoRoot)
	rawBytes, err := os.ReadFile(changelogPath)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.readFileFailed", ActiveChangelogRelPath, err))
		return 1
	}
	_, sections := SplitChangelogSections(string(rawBytes))
	if len(sections) == 0 {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.noSections", ActiveChangelogRelPath))
		return 1
	}
	if len(sections) > rootChangelogMaxSections {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.tooManySections", ActiveChangelogRelPath, len(sections), rootChangelogMaxSections))
		return 1
	}

	seen := make(map[string]struct{}, len(sections))
	for i, sec := range sections {
		secVer := sec.Version.String()
		if strings.Contains(secVer, "4") {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.sectionDigit4", secVer))
			return 1
		}
		if _, dup := seen[secVer]; dup {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.duplicateSection", secVer))
			return 1
		}
		seen[secVer] = struct{}{}
		if i > 0 && sections[i-1].Version.Compare(sec.Version) <= 0 {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.unsortedSection", sections[i-1].Version.String(), secVer))
			return 1
		}
		lines := strings.Split(sec.RawText, "\n")
		body := ""
		if len(lines) > 1 {
			body = strings.TrimSpace(strings.Join(lines[1:], "\n"))
		}
		if body == "" {
			fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.emptySection", secVer))
			return 1
		}
	}

	topVer := sections[0].Version.String()
	if topVer != ver && topVer != nextVer {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.topVersionMismatch", topVer, ver, nextVer))
		return 1
	}
	if err := validateSecondaryVersionFiles(repoRoot, ver); err != nil {
		fmt.Fprintf(os.Stderr, "[changelog] %v\n", err)
		return 1
	}
	if topVer == nextVer {
		fmt.Print(i18n.T("cliRelease.changelog.checkOkPending", ver, nextVer, len(sections)))
	} else {
		fmt.Print(i18n.T("cliRelease.changelog.checkOk", ver, len(sections)))
	}
	return 0
}

func validateSecondaryVersionFiles(repoRoot string, expected string) error {
	mygoPath := filepath.Join(repoRoot, "mygo.config.ts")
	if raw, err := os.ReadFile(mygoPath); err == nil {
		if m := mygoVersionRegex.FindString(string(raw)); m != "" {
			want := fmt.Sprintf(`version: "%s"`, expected)
			if m != want {
				return fmt.Errorf("%s", i18n.T("cliRelease.changelog.mygoVersionMismatch", m, want))
			}
		}
	}
	webPkgPath := filepath.Join(repoRoot, "web", "package.json")
	if raw, err := os.ReadFile(webPkgPath); err == nil {
		if loc := pkgJSONVersionRegex.FindIndex(raw); loc != nil {
			got := string(raw[loc[0]:loc[1]])
			want := fmt.Sprintf(`"version": "%s"`, expected)
			if got != want {
				return fmt.Errorf("%s", i18n.T("cliRelease.changelog.webPkgVersionMismatch", got, want))
			}
		}
	}
	return nil
}

// NormalizeChangelogCommand 执行 CHANGELOG.md 整理与归档。
func NormalizeChangelogCommand(repoRoot string) int {
	if err := NormalizeAndArchiveRootChangelog(repoRoot); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("cliRelease.changelog.normalizeFailed", err))
		return 1
	}
	fmt.Println(i18n.T("cliRelease.changelog.normalizeDone"))
	return 0
}
