package systools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

type PathEntry struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	Scope  string `json:"scope,omitempty"` // "user" | "system"
}

type EnvVarItem struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Scope string `json:"scope,omitempty"` // "user" | "system"
}

type EnvSnapshot struct {
	UserPathEntries   []PathEntry  `json:"userPathEntries"`
	SystemPathEntries []PathEntry  `json:"systemPathEntries"`
	UserVariables     []EnvVarItem `json:"userVariables"`
	SystemVariables   []EnvVarItem `json:"systemVariables"`
	UserDeadCount     int          `json:"userDeadCount"`
	SystemDeadCount   int          `json:"systemDeadCount"`
	DualTrackReady    bool         `json:"dualTrackReady"`
	PathEntries       []PathEntry  `json:"pathEntries"`
	Variables         []EnvVarItem `json:"variables"`
	DeadCount         int          `json:"deadCount"`
}

// InspectEnvironment 在 Windows 上严格分离读取 HKCU(用户级) 与 HKLM(系统级) 注册表 PATH 与环境变量。
func InspectEnvironment() EnvSnapshot {
	userPathRaw, sysPathRaw, userVars, sysVars, dualOK := readPlatformDualEnv()
	if dualOK {
		uPaths, uDead := parsePathEntries(userPathRaw, "user")
		sPaths, sDead := parsePathEntries(sysPathRaw, "system")
		for i := range userVars {
			userVars[i].Scope = "user"
		}
		for i := range sysVars {
			sysVars[i].Scope = "system"
		}
		allPaths := append(append([]PathEntry{}, uPaths...), sPaths...)
		allVars := append(append([]EnvVarItem{}, userVars...), sysVars...)
		return EnvSnapshot{
			UserPathEntries:   uPaths,
			SystemPathEntries: sPaths,
			UserVariables:     userVars,
			SystemVariables:   sysVars,
			UserDeadCount:     uDead,
			SystemDeadCount:   sDead,
			DualTrackReady:    true,
			PathEntries:       allPaths,
			Variables:         allVars,
			DeadCount:         uDead + sDead,
		}
	}

	rawPath := os.Getenv("PATH")
	if rawPath == "" {
		rawPath = os.Getenv("Path")
	}
	uPaths, uDead := parsePathEntries(rawPath, "user")
	rawEnvs := os.Environ()
	vars := make([]EnvVarItem, 0, len(rawEnvs))
	for _, kv := range rawEnvs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || strings.EqualFold(k, "PATH") {
			continue
		}
		vars = append(vars, EnvVarItem{Key: k, Value: v, Scope: "user"})
	}
	sort.Slice(vars, func(i, j int) bool {
		return strings.ToLower(vars[i].Key) < strings.ToLower(vars[j].Key)
	})

	return EnvSnapshot{
		UserPathEntries:   uPaths,
		SystemPathEntries: []PathEntry{},
		UserVariables:     vars,
		SystemVariables:   []EnvVarItem{},
		UserDeadCount:     uDead,
		SystemDeadCount:   0,
		DualTrackReady:    false,
		PathEntries:       uPaths,
		Variables:         vars,
		DeadCount:         uDead,
	}
}

func parsePathEntries(rawPath, scope string) ([]PathEntry, int) {
	sep := string(os.PathListSeparator)
	parts := strings.Split(rawPath, sep)
	out := make([]PathEntry, 0, len(parts))
	dead := 0
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		expanded := expandWinEnvVars(trimmed)
		info, err := os.Stat(expanded)
		exists := err == nil && info.IsDir()
		if !exists {
			dead++
		}
		out = append(out, PathEntry{Path: trimmed, Exists: exists, Scope: scope})
	}
	return out, dead
}

func expandWinEnvVars(raw string) string {
	if !strings.Contains(raw, "%") {
		return os.ExpandEnv(raw)
	}
	var b strings.Builder
	for i := 0; i < len(raw); {
		if raw[i] == '%' {
			end := strings.IndexByte(raw[i+1:], '%')
			if end > 0 {
				varName := raw[i+1 : i+1+end]
				if val, ok := os.LookupEnv(varName); ok {
					b.WriteString(val)
				} else {
					b.WriteString(raw[i : i+2+end])
				}
				i += end + 2
				continue
			}
		}
		b.WriteByte(raw[i])
		i++
	}
	return b.String()
}

// SaveUserPath 变更前自动备份当前双轨快照，并严格仅写入 HKCU\Environment\Path。
func (r *Runtime) SaveUserPath(_ context.Context, entries []string) (string, error) {
	cleaned := make([]string, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		t := strings.TrimSpace(e)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, t)
	}

	bakPath := r.backupEnvSnapshot()
	if err := writePlatformUserPath(cleaned); err != nil {
		return bakPath, err
	}
	return bakPath, nil
}

// UpsertUserEnvVar 新增或修改单条用户级环境变量（变更前自动备份快照）。
func (r *Runtime) UpsertUserEnvVar(_ context.Context, key, value string) (string, error) {
	name := strings.TrimSpace(key)
	if name == "" || strings.EqualFold(name, "PATH") {
		return "", fmt.Errorf("%s", i18n.T("systools.invalidEnvName"))
	}
	bakPath := r.backupEnvSnapshot()
	if err := writePlatformUserEnvVar(name, value); err != nil {
		return bakPath, err
	}
	return bakPath, nil
}

// DeleteUserEnvVar 删除单条用户级环境变量（变更前自动备份快照）。
func (r *Runtime) DeleteUserEnvVar(_ context.Context, key string) (string, error) {
	name := strings.TrimSpace(key)
	if name == "" || strings.EqualFold(name, "PATH") {
		return "", fmt.Errorf("%s", i18n.T("systools.forbidDeletePath"))
	}
	bakPath := r.backupEnvSnapshot()
	if err := deletePlatformUserEnvVar(name); err != nil {
		return bakPath, err
	}
	return bakPath, nil
}

func (r *Runtime) backupEnvSnapshot() string {
	snapBytes, _ := json.MarshalIndent(InspectEnvironment(), "", "  ")
	bakPath := filepath.Join(r.paths.BackupsDir, "env", fmt.Sprintf("env-%s.json", time.Now().Format("20060102-150405")))
	_ = persistence.AtomicWriteFile(bakPath, snapBytes, 0o600)
	return bakPath
}
