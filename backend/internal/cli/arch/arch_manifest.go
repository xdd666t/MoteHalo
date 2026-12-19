package arch

import (
	"motehalo/backend/internal/cli/cliutil"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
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
	// backend/internal/cli/arch_manifest.go -> repo root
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
		return []string{fmt.Sprintf("缺少或无法解析平台唯一真相源 config/platforms.manifest.json: %v", err)}
	}
	var errs []string
	if len(cm.aiPlatformIDsAll) == 0 {
		return []string{"config/platforms.manifest.json 必须声明至少一个 AI 平台"}
	}

	seen := make(map[string]bool, len(cm.raw.AIPlatforms))
	for _, entry := range cm.raw.AIPlatforms {
		id := strings.TrimSpace(strings.ToLower(entry.ID))
		if id == "" {
			errs = append(errs, "config/platforms.manifest.json 存在空的平台 ID")
			continue
		}
		if seen[id] {
			errs = append(errs, fmt.Sprintf("config/platforms.manifest.json 平台 ID 重复: %s", id))
		}
		seen[id] = true
		if entry.Tier != "heavy" && entry.Tier != "standard" {
			errs = append(errs, fmt.Sprintf("config/platforms.manifest.json 平台 %s 的 tier 必须为 heavy 或 standard，当前为 %q", id, entry.Tier))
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
			errs = append(errs, fmt.Sprintf("platforms.manifest.json 声明的平台 %s 缺少后端目录 backend/internal/feature/%s", id, id))
		}
		if !cliutil.DirExists(filepath.Join(repoRoot, "web", "packages", "feature", id+"-ui")) {
			errs = append(errs, fmt.Sprintf("platforms.manifest.json 声明的平台 %s 缺少前端目录 web/packages/feature/%s-ui", id, id))
		}
		if !strings.Contains(goRootText, id+".New()") {
			errs = append(errs, fmt.Sprintf("platforms.manifest.json 平台 %s 未在 backend/internal/app/background/feature_contracts.go 中注册", id))
		}
		if !strings.Contains(webRegText, `"@motehalo/feature-`+id+`-ui"`) {
			errs = append(errs, fmt.Sprintf("platforms.manifest.json 平台 %s 未在 web/packages/desktop-app/src/featureRegistry.ts 中注册", id))
		}
		if !strings.Contains(tsconfigText, `"./packages/feature/`+id+`-ui"`) {
			errs = append(errs, fmt.Sprintf("platforms.manifest.json 平台 %s 未登记到 web/tsconfig.json references", id))
		}
		if !strings.Contains(desktopPkgText, `"@motehalo/feature-`+id+`-ui"`) {
			errs = append(errs, fmt.Sprintf("platforms.manifest.json 平台 %s 未登记到 web/packages/desktop-app/package.json dependencies", id))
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
				errs = append(errs, fmt.Sprintf("发现未在 config/platforms.manifest.json 登记的后端功能目录: backend/internal/feature/%s", e.Name()))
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
				errs = append(errs, fmt.Sprintf("发现未在 config/platforms.manifest.json 登记的前端功能目录: web/packages/feature/%s", e.Name()))
			}
		}
	}

	return errs
}
