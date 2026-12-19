package qoder

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/feature/qoder/codec"
)

func (p *Plugin) resolveIDEExecutableForChannel(ch string, customPaths map[string]string) spi.ExecutableTarget {
	spec := specForChannel(ch)
	if !spec.IsCN {
		return p.resolveChannelExecutable(ChannelGlobal, customPaths)
	}
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths["qoder_cn_ide"]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	if p.svc.Host == nil {
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	if found := hostenv.DiscoverDesktopApp(p.svc.Host, hostenv.DesktopAppSpec{
		WindowsExes:    []string{"Qoder CN IDE.exe"},
		WindowsFolders: []string{"Qoder CN IDE", "Qoder CN"},
		DisplayNames:   []string{"Qoder CN IDE"},
		MacAppNames:    []string{"Qoder CN IDE.app"},
		Validate: func(cand string) bool {
			if runtime.GOOS != "darwin" {
				return true
			}
			bid := codec.ReadMacBundleID(cand)
			return bid == "" || strings.EqualFold(bid, codec.CNMacIDEBundleID)
		},
	}); found != "" {
		return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
	}
	if runtime.GOOS == "darwin" {
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	return p.resolveChannelExecutable(ChannelCN, customPaths)
}

func (p *Plugin) detectCLIBinaryForChannel(ch string, customPaths map[string]string) string {
	spec := specForChannel(ch)
	key := "qoder_cli"
	if spec.IsCN {
		key = "qoder_cn_cli"
	}
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[key]); c != "" && hostenv.FileExistsRegular(c) {
			return c
		}
	}
	var names []string
	switch {
	case spec.IsCN && runtime.GOOS == "windows":
		names = []string{"qoderclicn.exe", "qoderclicn.cmd"}
	case spec.IsCN:
		names = []string{"qoderclicn", "qodercn"}
	case runtime.GOOS == "windows":
		names = []string{"qodercli.exe", "qodercli.cmd"}
	default:
		names = []string{"qodercli", "qoder"}
	}
	var dirs []string
	if p.svc.Host != nil && p.svc.Host.HomeDir() != "" {
		home := p.svc.Host.HomeDir()
		dirs = append(dirs,
			filepath.Join(home, spec.CLIDir, "entry"),
			filepath.Join(home, spec.CLIDir, "bin"),
		)
		// #3352: 扫描 ~/.qoder-versions/<ver> 与 ~/.qoder-cn-versions/<ver>（按版本倒序优先最新）
		verRootName := ".qoder-versions"
		if spec.IsCN {
			verRootName = ".qoder-cn-versions"
		}
		if entries, err := os.ReadDir(filepath.Join(home, verRootName)); err == nil && len(entries) > 0 {
			var vers []string
			for _, e := range entries {
				if e.IsDir() {
					vers = append(vers, e.Name())
				}
			}
			sort.Slice(vers, func(i, j int) bool { return vers[i] > vers[j] })
			for _, v := range vers {
				dirs = append(dirs,
					filepath.Join(home, verRootName, v, "bin"),
					filepath.Join(home, verRootName, v),
				)
			}
		}
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	if runtime.GOOS != "windows" {
		home := ""
		isolated := false
		if p.svc.Host != nil {
			home = p.svc.Host.HomeDir()
			isolated = p.svc.Host.IsolatedHost()
		}
		dirs = append(dirs, hostenv.ResolveUnixCLICandidateDirs(home, isolated)...)
	} else if p.svc.Host == nil || !p.svc.Host.IsolatedHost() {
		dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
	}
	for _, d := range dirs {
		if strings.TrimSpace(d) == "" {
			continue
		}
		for _, n := range names {
			cand := filepath.Join(d, n)
			if hostenv.FileExistsRegular(cand) {
				return cand
			}
		}
	}
	return ""
}

func (p *Plugin) launchCLIChannel(ch string, customPaths map[string]string, workDir string) error {
	bin := p.detectCLIBinaryForChannel(ch, customPaths)
	if bin == "" {
		return hostenv.MissingClientPathError(specForChannel(ch).DisplayName + " CLI")
	}
	return p.svc.Host.Launcher().LaunchInTerminal(workDir, `"`+bin+`"`, nil)
}
