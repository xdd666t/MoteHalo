//go:build darwin

package appdiscover

import (
	"os"
	"path/filepath"
	"strings"
)

func invalidateCachePlatform() {}

func findInstalledPlatform(homeDir string, isolated bool, q Query) string {
	if len(q.MacAppNames) == 0 {
		return ""
	}
	var roots []string
	if !isolated {
		roots = append(roots, "/Applications")
	}
	if strings.TrimSpace(homeDir) != "" {
		roots = append(roots, filepath.Join(homeDir, "Applications"))
	}
	for _, root := range roots {
		if hit := probeMacAppsInDir(root, q); hit != "" {
			return hit
		}
	}
	// 支持用户在 /Applications/<子分类>/ 或 ~/Applications/<子分类>/ 自定义摆放 .app
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasSuffix(strings.ToLower(e.Name()), ".app") {
				continue
			}
			if hit := probeMacAppsInDir(filepath.Join(root, e.Name()), q); hit != "" {
				return hit
			}
		}
	}
	return ""
}

func probeMacAppsInDir(dir string, q Query) string {
	for _, app := range q.MacAppNames {
		name := strings.TrimSpace(app)
		if name == "" {
			continue
		}
		if !strings.HasSuffix(strings.ToLower(name), ".app") {
			name += ".app"
		}
		cand := filepath.Join(dir, name)
		if matchesQuery(cand, q) {
			return cand
		}
	}
	return ""
}
