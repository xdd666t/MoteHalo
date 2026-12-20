package changelog

import (
	"motehalo/backend/internal/cli/cliutil"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"motehalo/backend/internal/core/i18n"
)

const (
	rootChangelogMaxSections = 10
	// ActiveChangelogRelPath 为活动更新日志相对于仓库根目录的路径。
	ActiveChangelogRelPath = "docs/changelog/CHANGELOG.md"
)

// ActiveChangelogPath 返回活动更新日志的绝对路径。
func ActiveChangelogPath(repoRoot string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(ActiveChangelogRelPath))
}

var (
	semverHeaderRegex   = regexp.MustCompile(`(?m)^##\s+v(\d+\.\d+\.\d+)\b`)
	semverExactRegex    = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)$`)
	sectionSplitRegex   = regexp.MustCompile(`(?m)^##\s+v\d+\.\d+\.\d+\b.*$`)
	mygoVersionRegex    = regexp.MustCompile(`version:\s*"[^"]+"`)
	pkgJSONVersionRegex = regexp.MustCompile(`"version":\s*"[^"]+"`)
)

// SemVer 表示三段式语义版本号。
type SemVer struct {
	Major int
	Minor int
	Patch int
}

func (v SemVer) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Compare 比较两个 SemVer：-1 表示 v < other，0 表示相等，1 表示 v > other。
func (v SemVer) Compare(other SemVer) int {
	if v.Major != other.Major {
		if v.Major < other.Major {
			return -1
		}
		return 1
	}
	if v.Minor != other.Minor {
		if v.Minor < other.Minor {
			return -1
		}
		return 1
	}
	if v.Patch != other.Patch {
		if v.Patch < other.Patch {
			return -1
		}
		return 1
	}
	return 0
}

// ParseSemVer 解析 X.Y.Z 格式的版本字符串。
func ParseSemVer(raw string) (SemVer, error) {
	cleaned := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	m := semverExactRegex.FindStringSubmatch(cleaned)
	if len(m) != 4 {
		return SemVer{}, fmt.Errorf("%s", i18n.T("cliRelease.changelog.invalidVersionFormat", raw))
	}
	maj, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	pat, _ := strconv.Atoi(m[3])
	return SemVer{Major: maj, Minor: min, Patch: pat}, nil
}

// IncrementReleaseVersion 计算下一个发布版本号（满百进位、满十进位，并跳过所有含数字 4 的版本号）。
func IncrementReleaseVersion(version string) (string, error) {
	v, err := ParseSemVer(version)
	if err != nil {
		return "", err
	}
	major, minor, patch := v.Major, v.Minor, v.Patch
	for {
		patch++
		if patch > 100 {
			patch = 0
			minor++
		}
		if minor > 10 {
			minor = 0
			major++
		}
		candidate := fmt.Sprintf("%d.%d.%d", major, minor, patch)
		if !strings.Contains(candidate, "4") {
			return candidate, nil
		}
	}
}

// ReadVersionName 从仓根 version.properties 读取当前版本号（优先 version=，兼容 versionName=）。
func ReadVersionName(repoRoot string) (string, error) {
	props, err := cliutil.ReadPropertiesFile(filepath.Join(repoRoot, "version.properties"))
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("cliRelease.changelog.readVersionPropsFailed"), err)
	}
	ver := strings.TrimSpace(props["version"])
	if ver == "" {
		ver = strings.TrimSpace(props["versionName"])
	}
	if ver == "" {
		return "", fmt.Errorf("%s", i18n.T("cliRelease.changelog.missingVersionField"))
	}
	if _, err := ParseSemVer(ver); err != nil {
		return "", err
	}
	return strings.TrimPrefix(ver, "v"), nil
}

// ReadForceUpdateFlag 从 version.properties 读取 forceUpdate 强制更新标记（true/1/yes 返回 true）。
func ReadForceUpdateFlag(repoRoot string) bool {
	props, err := cliutil.ReadPropertiesFile(filepath.Join(repoRoot, "version.properties"))
	if err != nil {
		return false
	}
	raw := strings.ToLower(strings.TrimSpace(props["forceUpdate"]))
	return raw == "true" || raw == "1" || raw == "yes"
}

// WriteVersionName 将新版本号写入根 version.properties，并同步更新 mygo.config.ts 与 web/package.json。
func WriteVersionName(repoRoot string, version string) error {
	cleanedVer := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if _, err := ParseSemVer(cleanedVer); err != nil {
		return err
	}
	rootPropPath := filepath.Join(repoRoot, "version.properties")
	if err := updateVersionInPropsFile(rootPropPath, cleanedVer); err != nil {
		return err
	}
	syncSecondaryVersionFiles(repoRoot, cleanedVer)
	return nil
}

func syncSecondaryVersionFiles(repoRoot string, version string) {
	mygoPath := filepath.Join(repoRoot, "mygo.config.ts")
	if raw, err := os.ReadFile(mygoPath); err == nil {
		updated := mygoVersionRegex.ReplaceAllString(string(raw), fmt.Sprintf(`version: "%s"`, version))
		_ = os.WriteFile(mygoPath, []byte(updated), 0o644)
	}
	webPkgPath := filepath.Join(repoRoot, "web", "package.json")
	if raw, err := os.ReadFile(webPkgPath); err == nil {
		// 仅替换首处顶层 package version，避免误伤依赖字段
		loc := pkgJSONVersionRegex.FindIndex(raw)
		if loc != nil {
			updated := string(raw[:loc[0]]) + fmt.Sprintf(`"version": "%s"`, version) + string(raw[loc[1]:])
			_ = os.WriteFile(webPkgPath, []byte(updated), 0o644)
		}
	}
}

func updateVersionInPropsFile(path string, version string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		content := fmt.Sprintf("version=%s\nforceUpdate=false\n", version)
		return os.WriteFile(path, []byte(content), 0o644)
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	updated := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "version=") {
			lines[i] = fmt.Sprintf("version=%s", version)
			updated = true
		} else if strings.HasPrefix(trimmed, "versionName=") {
			lines[i] = fmt.Sprintf("versionName=%s", version)
			updated = true
		}
	}
	if !updated {
		lines = append([]string{fmt.Sprintf("version=%s", version)}, lines...)
	}
	output := strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
	return os.WriteFile(path, []byte(output), 0o644)
}

// ChangelogSection 表示 CHANGELOG 中的单个版本章节。
type ChangelogSection struct {
	Version SemVer
	RawText string
}

// SplitChangelogSections 将 CHANGELOG 拆分为头部说明与版本章节列表。
func SplitChangelogSections(content string) (string, []ChangelogSection) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	locs := sectionSplitRegex.FindAllStringIndex(normalized, -1)
	if len(locs) == 0 {
		return strings.TrimSpace(normalized), nil
	}
	preamble := strings.TrimSpace(normalized[:locs[0][0]])
	sections := make([]ChangelogSection, 0, len(locs))
	for i, loc := range locs {
		start := loc[0]
		end := len(normalized)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		chunk := strings.TrimSpace(normalized[start:end])
		headerMatch := semverHeaderRegex.FindStringSubmatch(chunk)
		if len(headerMatch) >= 2 {
			if ver, err := ParseSemVer(headerMatch[1]); err == nil {
				sections = append(sections, ChangelogSection{
					Version: ver,
					RawText: chunk,
				})
			}
		}
	}
	return preamble, sections
}

func archiveFileName(v SemVer) string {
	return fmt.Sprintf("CHANGELOG-v%d.%d.md", v.Major, v.Minor)
}

func defaultRootPreamble() string {
	// @i18n-ignore: CHANGELOG.md header stays Chinese
	return "# Changelog\n\n`docs/changelog/CHANGELOG.md` 仅保留最新 10 个版本记录；更早版本按 `v<major>.<minor>` 分卷归档在同目录（`docs/changelog/`）。"
}

// NormalizeAndArchiveRootChangelog 整理活动 CHANGELOG.md 并将超出 10 个的旧章节分卷归档到 docs/changelog/。
func NormalizeAndArchiveRootChangelog(repoRoot string) error {
	changelogPath := ActiveChangelogPath(repoRoot)
	rawBytes, err := os.ReadFile(changelogPath)
	if err != nil {
		return err
	}
	preamble, sections := SplitChangelogSections(string(rawBytes))
	if preamble == "" {
		preamble = defaultRootPreamble()
	}

	sortedSections := dedupeAndSortChangelogSections(sections)
	keep := sortedSections
	var overflow []ChangelogSection
	if len(sortedSections) > rootChangelogMaxSections {
		keep = sortedSections[:rootChangelogMaxSections]
		overflow = sortedSections[rootChangelogMaxSections:]
	}
	if len(overflow) > 0 {
		if err := archiveOverflowChangelogSections(repoRoot, overflow); err != nil {
			return err
		}
	}
	return os.WriteFile(changelogPath, []byte(formatChangelogDocument(preamble, keep)), 0o644)
}

func dedupeAndSortChangelogSections(sections []ChangelogSection) []ChangelogSection {
	mergedMap := make(map[string]ChangelogSection)
	order := make([]SemVer, 0, len(sections))
	for _, sec := range sections {
		key := sec.Version.String()
		if existing, ok := mergedMap[key]; ok {
			lines := strings.Split(sec.RawText, "\n")
			if len(lines) > 1 {
				body := strings.TrimSpace(strings.Join(lines[1:], "\n"))
				if body != "" && !strings.Contains(existing.RawText, body) {
					existing.RawText = strings.TrimSpace(existing.RawText) + "\n" + body
					mergedMap[key] = existing
				}
			}
			continue
		}
		mergedMap[key] = sec
		order = append(order, sec.Version)
	}
	sort.Slice(order, func(i, j int) bool {
		return order[i].Compare(order[j]) > 0
	})
	sortedSections := make([]ChangelogSection, 0, len(order))
	for _, v := range order {
		sortedSections = append(sortedSections, mergedMap[v.String()])
	}
	return sortedSections
}

func archiveOverflowChangelogSections(repoRoot string, overflow []ChangelogSection) error {
	archiveDir := filepath.Join(repoRoot, "docs", "changelog")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return err
	}
	byArchive := make(map[string][]ChangelogSection)
	for _, sec := range overflow {
		name := archiveFileName(sec.Version)
		byArchive[name] = append(byArchive[name], sec)
	}
	for fileName, newSecs := range byArchive {
		if err := mergeChangelogArchiveFile(filepath.Join(archiveDir, fileName), fileName, newSecs); err != nil {
			return err
		}
	}
	return nil
}

func mergeChangelogArchiveFile(archPath, fileName string, newSecs []ChangelogSection) error {
	archPreamble := fmt.Sprintf("# Changelog Archive (%s)", strings.TrimSuffix(strings.TrimPrefix(fileName, "CHANGELOG-"), ".md"))
	var existingSecs []ChangelogSection
	if archRaw, readErr := os.ReadFile(archPath); readErr == nil {
		p, parsed := SplitChangelogSections(string(archRaw))
		if p != "" {
			archPreamble = p
		}
		existingSecs = parsed
	}
	allArchMap := make(map[string]ChangelogSection)
	var allArchVer []SemVer
	for _, s := range append(existingSecs, newSecs...) {
		k := s.Version.String()
		if _, exists := allArchMap[k]; !exists {
			allArchMap[k] = s
			allArchVer = append(allArchVer, s.Version)
		}
	}
	sort.Slice(allArchVer, func(i, j int) bool {
		return allArchVer[i].Compare(allArchVer[j]) > 0
	})
	merged := make([]ChangelogSection, 0, len(allArchVer))
	for _, v := range allArchVer {
		merged = append(merged, allArchMap[v.String()])
	}
	return os.WriteFile(archPath, []byte(formatChangelogDocument(archPreamble, merged)), 0o644)
}

func formatChangelogDocument(preamble string, sections []ChangelogSection) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(preamble))
	b.WriteString("\n\n")
	for idx, sec := range sections {
		if idx > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(strings.TrimSpace(sec.RawText))
	}
	b.WriteString("\n")
	return b.String()
}
