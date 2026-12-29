package pkgupgrade

import (
	"runtime"
	"strconv"
	"strings"
)

// CompareSemver 比较两个语义化版本号（返回 1 / 0 / -1；正式版高于同号预发布版）。
func CompareSemver(a, b string) int {
	pa, preA, okA := parseSemverParts(a)
	pb, preB, okB := parseSemverParts(b)
	if !okA && !okB {
		return 0
	}
	if !okA {
		return -1
	}
	if !okB {
		return 1
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	if preA == preB {
		return 0
	}
	if preA == "" {
		return 1
	}
	if preB == "" {
		return -1
	}
	return strings.Compare(preA, preB)
}

func parseSemverParts(raw string) ([3]int, string, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if s == "" {
		return [3]int{}, "", false
	}
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	pre := ""
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return [3]int{}, "", false
	}
	var out [3]int
	for i := 0; i < min(3, len(parts)); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return [3]int{}, "", false
		}
		out[i] = n
	}
	return out, pre, true
}

// NpmPlatformSuffix 返回当前系统架构对应的 @openai/codex 平台包后缀。
func NpmPlatformSuffix() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "win32-x64"
	case "windows/arm64":
		return "win32-arm64"
	case "darwin/arm64":
		return "darwin-arm64"
	case "darwin/amd64":
		return "darwin-x64"
	case "linux/amd64":
		return "linux-x64"
	case "linux/arm64":
		return "linux-arm64"
	default:
		return ""
	}
}

// GitHubAssetName 返回当前系统架构对应的 GitHub Release 压缩包文件名。
func GitHubAssetName() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "codex-x86_64-pc-windows-msvc.exe.tar.gz"
	case "windows/arm64":
		return "codex-aarch64-pc-windows-msvc.exe.tar.gz"
	case "darwin/arm64":
		return "codex-aarch64-apple-darwin.tar.gz"
	case "darwin/amd64":
		return "codex-x86_64-apple-darwin.tar.gz"
	case "linux/amd64":
		return "codex-x86_64-unknown-linux-musl.tar.gz"
	case "linux/arm64":
		return "codex-aarch64-unknown-linux-musl.tar.gz"
	default:
		return ""
	}
}
