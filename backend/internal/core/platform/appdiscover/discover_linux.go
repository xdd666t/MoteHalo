//go:build linux

package appdiscover

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

func invalidateCachePlatform() {}

func findInstalledPlatform(homeDir string, isolated bool, q Query) string {
	if strings.TrimSpace(homeDir) != "" {
		for _, bin := range q.LinuxBins {
			b := strings.TrimSpace(bin)
			if b == "" {
				continue
			}
			if cand := filepath.Join(homeDir, ".local", "bin", b); matchesQuery(cand, q) {
				return cand
			}
		}
	}
	if isolated {
		return ""
	}
	pathEntries := filepath.SplitList(os.Getenv("PATH"))
	if hit := FindInPathEntries(pathEntries, q.LinuxBins, nil, func(cand string) bool {
		return matchesQuery(cand, q)
	}); hit != "" {
		return hit
	}
	for _, extra := range q.LinuxExtraPaths {
		if matchesQuery(os.ExpandEnv(extra), q) {
			return os.ExpandEnv(extra)
		}
	}
	return findInLinuxDesktopEntries(homeDir, q)
}

func findInLinuxDesktopEntries(homeDir string, q Query) string {
	if len(q.LinuxBins) == 0 {
		return ""
	}
	var dirs []string
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		dirs = append(dirs, filepath.Join(xdg, "applications"))
	} else if strings.TrimSpace(homeDir) != "" {
		dirs = append(dirs, filepath.Join(homeDir, ".local", "share", "applications"))
	}
	dirs = append(dirs, "/usr/local/share/applications", "/usr/share/applications")

	wantBins := make(map[string]struct{}, len(q.LinuxBins))
	for _, b := range q.LinuxBins {
		if low := strings.ToLower(strings.TrimSpace(b)); low != "" {
			wantBins[low] = struct{}{}
		}
	}
	for _, dir := range dirs {
		if hit := scanDesktopDir(dir, wantBins, q); hit != "" {
			return hit
		}
	}
	return ""
}

func scanDesktopDir(dir string, wantBins map[string]struct{}, q Query) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".desktop") {
			continue
		}
		execPath := parseDesktopFileExec(filepath.Join(dir, e.Name()))
		if execPath == "" {
			continue
		}
		if _, ok := wantBins[strings.ToLower(filepath.Base(execPath))]; ok && matchesQuery(execPath, q) {
			return execPath
		}
	}
	return ""
}

func parseDesktopFileExec(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "Exec=") {
			continue
		}
		return ExtractCommandExecutable(strings.TrimPrefix(line, "Exec="))
	}
	return ""
}
