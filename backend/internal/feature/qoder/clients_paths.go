package qoder

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/feature/qoder/codec"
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
	if runtime.GOOS == "darwin" {
		roots := []string{filepath.Join(p.svc.Host.HomeDir(), "Applications")}
		if !p.svc.Host.IsolatedHost() {
			roots = append([]string{"/Applications"}, roots...)
		}
		for _, root := range roots {
			cand := filepath.Join(root, "Qoder CN IDE.app")
			if hostenv.AppTargetExists(cand) {
				bid := codec.ReadMacBundleID(cand)
				if bid == "" || strings.EqualFold(bid, codec.CNMacIDEBundleID) {
					return spi.ExecutableTarget{InstallKind: "exe", ExePath: cand}
				}
			}
		}
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	if runtime.GOOS == "windows" {
		local := p.svc.Host.LocalAppDir()
		for _, cand := range []string{
			filepath.Join(local, "Programs", "Qoder CN IDE", "Qoder CN IDE.exe"),
			filepath.Join(local, "Programs", "Qoder CN", "Qoder CN IDE.exe"),
			filepath.Join(local, "Qoder CN IDE", "Qoder CN IDE.exe"),
		} {
			if hostenv.FileExistsRegular(cand) {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: cand}
			}
		}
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
		return fmt.Errorf("未检测到 %s CLI（请在设置中配置 CLI 路径）", specForChannel(ch).DisplayName)
	}
	return p.svc.Host.Launcher().LaunchInTerminal(workDir, `"`+bin+`"`, nil)
}
