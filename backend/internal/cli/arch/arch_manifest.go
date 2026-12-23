package arch

import (
	"motehalo/backend/internal/cli/cliutil"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"motehalo/backend/internal/core/i18n"
)

type aiPlatformManifestEntry struct {
	ID          string `json:"id"`
	Tier        string `json:"tier"`
	Unambiguous bool   `json:"unambiguous"`
}

type platformManifest struct {
	SchemaVersion         int                       `json:"schemaVersion"`
	AIPlatforms           []aiPlatformManifestEntry `json:"aiPlatforms"`
	NonAIWorkshops        []string                  `json:"nonAIWorkshops"`
	SystemBackendFeatures []string                  `json:"systemBackendFeatures"`
	SystemWebFeatures     []string                  `json:"systemWebFeatures"`
}

type compiledPlatformManifest struct {
	raw                        platformManifest
	aiPlatformIDsAll           []string
	aiPlatformUnambiguousIDs   []string
	tsUnambigPlatRe            *regexp.Regexp
	autonomousWorkshopIDs      map[string]bool
	aiSidebarFeaturePackages   map[string]bool
	autonomousWorkshopRPCPrefx map[string][]string
}

var (
	repoManifestOnce sync.Once
	repoManifestData *compiledPlatformManifest
)

func resolveDefaultManifestPath() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}
	// backend/internal/cli/arch/arch_manifest.go -> repo root
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "config", "platforms.manifest.json")
}

func compilePlatformManifest(m platformManifest) *compiledPlatformManifest {
	cm := &compiledPlatformManifest{
		raw:                        m,
		aiPlatformIDsAll:           make([]string, 0, len(m.AIPlatforms)),
		aiPlatformUnambiguousIDs:   make([]string, 0, len(m.AIPlatforms)),
		autonomousWorkshopIDs:      make(map[string]bool, len(m.AIPlatforms)+len(m.NonAIWorkshops)),
		aiSidebarFeaturePackages:   map[string]bool{"ai-overview-ui": true},
		autonomousWorkshopRPCPrefx: map[string][]string{"ai-overview-ui": {"ai"}},
	}
	var unambigEscaped []string
	for _, entry := range m.AIPlatforms {
		id := strings.TrimSpace(strings.ToLower(entry.ID))
		if id == "" {
			continue
		}
		cm.aiPlatformIDsAll = append(cm.aiPlatformIDsAll, id)
		if entry.Unambiguous {
			cm.aiPlatformUnambiguousIDs = append(cm.aiPlatformUnambiguousIDs, id)
			unambigEscaped = append(unambigEscaped, regexp.QuoteMeta(id))
		}
		cm.autonomousWorkshopIDs[id] = true
		uiPkg := id + "-ui"
		cm.aiSidebarFeaturePackages[uiPkg] = true
		cm.autonomousWorkshopRPCPrefx[uiPkg] = []string{"ai", id}
	}
	for _, nonAI := range m.NonAIWorkshops {
		id := strings.TrimSpace(strings.ToLower(nonAI))
		if id == "" {
			continue
		}
		cm.autonomousWorkshopIDs[id] = true
		cm.autonomousWorkshopRPCPrefx[id+"-ui"] = []string{id}
	}
	if len(unambigEscaped) > 0 {
		cm.tsUnambigPlatRe = regexp.MustCompile(`(?i)\b[a-z0-9_]*(?:` + strings.Join(unambigEscaped, "|") + `)[a-z0-9_]*\b`)
	} else {
		cm.tsUnambigPlatRe = regexp.MustCompile(`a^`)
	}
	return cm
}

func loadManifestFromPath(path string) (*compiledPlatformManifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m platformManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return compilePlatformManifest(m), nil
}

func activePlatformManifest(repoRoot string) *compiledPlatformManifest {
	if strings.TrimSpace(repoRoot) != "" {
		candidate := filepath.Join(repoRoot, "config", "platforms.manifest.json")
		if cm, err := loadManifestFromPath(candidate); err == nil {
			return cm
		}
	}
	repoManifestOnce.Do(func() {
		if p := resolveDefaultManifestPath(); p != "" {
			if cm, err := loadManifestFromPath(p); err == nil {
				repoManifestData = cm
			}
		}
		if repoManifestData == nil {
			repoManifestData = compilePlatformManifest(platformManifest{})
		}
	})
	return repoManifestData
}

// checkPlatformManifestAlignment 校验 config/platforms.manifest.json 与前后端组合根、包目录及工作区配置 1:1 对齐。
func checkPlatformManifestAlignment(repoRoot string) []string {
	manifestPath := filepath.Join(repoRoot, "config", "platforms.manifest.json")
	cm, err := loadManifestFromPath(manifestPath)
	if err != nil {
		return []string{i18n.T("cliArch.manifest.missingOrInvalid", err)}
	}
	var errs []string
	if len(cm.aiPlatformIDsAll) == 0 {
		return []string{i18n.T("cliArch.manifest.emptyPlatforms")}
	}

	seen := make(map[string]bool, len(cm.raw.AIPlatforms))
	for _, entry := range cm.raw.AIPlatforms {
		id := strings.TrimSpace(strings.ToLower(entry.ID))
		if id == "" {
			errs = append(errs, i18n.T("cliArch.manifest.emptyPlatformID"))
			continue
		}
		if seen[id] {
			errs = append(errs, i18n.T("cliArch.manifest.duplicatePlatformID", id))
		}
		seen[id] = true
		if entry.Tier != "heavy" && entry.Tier != "standard" {
			errs = append(errs, i18n.T("cliArch.manifest.invalidTier", id, entry.Tier))
		}
	}

	// 读取 4 处组合根与构建清单，验证与 SSOT 一致
	goRootRaw, _ := os.ReadFile(filepath.Join(repoRoot, "backend", "internal", "app", "background", "feature_contracts.go"))
	webRegRaw, _ := os.ReadFile(filepath.Join(repoRoot, "web", "packages", "desktop-app", "src", "featureRegistry.ts"))
	tsconfigRaw, _ := os.ReadFile(filepath.Join(repoRoot, "web", "tsconfig.json"))
	desktopPkgRaw, _ := os.ReadFile(filepath.Join(repoRoot, "web", "packages", "desktop-app", "package.json"))

	goRootText := string(goRootRaw)
	webRegText := string(webRegRaw)
	tsconfigText := string(tsconfigRaw)
	desktopPkgText := string(desktopPkgRaw)

	for _, id := range cm.aiPlatformIDsAll {
		if !cliutil.DirExists(filepath.Join(repoRoot, "backend", "internal", "feature", id)) {
			errs = append(errs, i18n.T("cliArch.manifest.missingBackendDir", id, id))
		}
		if !cliutil.DirExists(filepath.Join(repoRoot, "web", "packages", "feature", id+"-ui")) {
			errs = append(errs, i18n.T("cliArch.manifest.missingFrontendDir", id, id))
		}
		if !strings.Contains(goRootText, id+".New()") {
			errs = append(errs, i18n.T("cliArch.manifest.missingBackendContract", id))
		}
		if !strings.Contains(webRegText, `"@motehalo/feature-`+id+`-ui"`) {
			errs = append(errs, i18n.T("cliArch.manifest.missingFrontendRegistry", id))
		}
		if !strings.Contains(tsconfigText, `"./packages/feature/`+id+`-ui"`) {
			errs = append(errs, i18n.T("cliArch.manifest.missingTsconfigRef", id))
		}
		if !strings.Contains(desktopPkgText, `"@motehalo/feature-`+id+`-ui"`) {
			errs = append(errs, i18n.T("cliArch.manifest.missingDesktopAppDep", id))
		}
	}

	// 反向检查：禁止存在未登记到 platforms.manifest.json 的游离 feature 目录
	knownBackend := make(map[string]bool)
	for _, id := range cm.aiPlatformIDsAll {
		knownBackend[id] = true
	}
	for _, id := range cm.raw.NonAIWorkshops {
		knownBackend[id] = true
	}
	for _, id := range cm.raw.SystemBackendFeatures {
		knownBackend[id] = true
	}
	if entries, rErr := os.ReadDir(filepath.Join(repoRoot, "backend", "internal", "feature")); rErr == nil {
		for _, e := range entries {
			if e.IsDir() && !knownBackend[e.Name()] {
				errs = append(errs, i18n.T("cliArch.manifest.unregisteredBackendDir", e.Name()))
			}
		}
	}

	knownWeb := make(map[string]bool)
	for _, id := range cm.aiPlatformIDsAll {
		knownWeb[id+"-ui"] = true
	}
	for _, id := range cm.raw.NonAIWorkshops {
		knownWeb[id+"-ui"] = true
	}
	for _, pkg := range cm.raw.SystemWebFeatures {
		knownWeb[pkg] = true
	}
	if entries, rErr := os.ReadDir(filepath.Join(repoRoot, "web", "packages", "feature")); rErr == nil {
		for _, e := range entries {
			if e.IsDir() && !knownWeb[e.Name()] {
				errs = append(errs, i18n.T("cliArch.manifest.unregisteredFrontendDir", e.Name()))
			}
		}
	}

	return errs
}
