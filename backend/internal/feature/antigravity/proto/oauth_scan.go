package proto

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/core/process"
)

var (
	reGoogleClientID     = regexp.MustCompile(`\d{10,15}-[a-z0-9]{20,40}\.apps\.googleusercontent\.com`)
	reGoogleClientSecret = regexp.MustCompile(`GOCSPX-[A-Za-z0-9_-]{28}`)
)

func InstallRootsForOS(goos, home, localApp string, isolated bool, customPaths map[string]string) []string {
	seen := make(map[string]struct{})
	var roots []string
	add := func(dir string) {
		c := filepath.Clean(strings.TrimSpace(dir))
		if c == "" || c == "." {
			return
		}
		k := strings.ToLower(c)
		if _, dup := seen[k]; dup {
			return
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			seen[k] = struct{}{}
			roots = append(roots, c)
		}
	}
	for _, k := range []string{PlatformID, "antigravity_ide"} {
		exe := strings.TrimSpace(customPaths[k])
		if exe == "" {
			continue
		}
		if strings.HasSuffix(strings.ToLower(exe), ".app") {
			add(exe)
			continue
		}
		if st, err := os.Stat(exe); err == nil && st.IsDir() {
			add(exe)
		}
		add(filepath.Dir(exe))
		add(filepath.Dir(filepath.Dir(exe)))
	}
	switch goos {
	case "darwin":
		if !isolated {
			add("/Applications/Antigravity.app")
			add("/Applications/Antigravity IDE.app")
		}
		if strings.TrimSpace(home) != "" {
			add(filepath.Join(home, "Applications", "Antigravity.app"))
			add(filepath.Join(home, "Applications", "Antigravity IDE.app"))
		}
	case "linux":
		if !isolated {
			add("/opt/Antigravity")
			add("/usr/share/antigravity")
			add("/opt/Antigravity IDE")
			add("/usr/share/antigravity-ide")
		}
		if strings.TrimSpace(home) != "" {
			add(filepath.Join(home, ".local", "share", "Antigravity"))
		}
	case "windows":
		if strings.TrimSpace(localApp) != "" {
			add(filepath.Join(localApp, "Programs", "Antigravity"))
			add(filepath.Join(localApp, "Antigravity"))
			add(filepath.Join(localApp, "Programs", "Antigravity IDE"))
		}
		if !isolated {
			if pf := os.Getenv("PROGRAMFILES"); pf != "" {
				add(filepath.Join(pf, "Antigravity"))
			}
		}
	}
	return roots
}

func FindOAuthScanBinaries(resDir string) []string {
	subDirs := []string{
		filepath.Join(resDir, "bin"),
		filepath.Join(resDir, "app", "extensions", "antigravity", "bin"),
		filepath.Join(resDir, "app", "bin"),
	}
	var primary, extra []string
	seen := make(map[string]struct{})
	for _, d := range subDirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if !strings.HasPrefix(low, "language_server") {
				continue
			}
			full := filepath.Join(d, e.Name())
			key := strings.ToLower(filepath.Clean(full))
			if _, dup := seen[key]; dup || !hostenv.FileExistsRegular(full) {
				continue
			}
			seen[key] = struct{}{}
			if low == "language_server" || low == "language_server.exe" {
				primary = append(primary, full)
			} else {
				extra = append(extra, full)
			}
		}
	}
	return append(primary, extra...)
}

func ExtractClientIDFromAsar(path string) string {
	st, err := os.Stat(path)
	if err != nil || st.Size() <= 0 || st.Size() > 32<<20 {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	locs := reGoogleClientID.FindAllIndex(data, 64)
	if len(locs) == 0 {
		return ""
	}
	marker := strings.Index(string(data), AICodeScopeMarker)
	if marker < 0 {
		return string(data[locs[0][0]:locs[0][1]])
	}
	bestIdx, bestDist := 0, 1<<30
	for i, loc := range locs {
		d := marker - loc[1]
		if d < 0 {
			d = -d + 4096
		}
		if d < bestDist {
			bestDist, bestIdx = d, i
		}
	}
	return string(data[locs[bestIdx][0]:locs[bestIdx][1]])
}

func ScanBinaryForOAuth(path string) (cids, secs []string, sz, mod int64) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, 0, 0
	}
	defer f.Close()
	if st, sErr := f.Stat(); sErr == nil {
		sz, mod = st.Size(), st.ModTime().Unix()
	}
	seenC, seenS := map[string]bool{}, map[string]bool{}
	buf := make([]byte, 1<<20)
	var tail []byte
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		n, rErr := r.Read(buf)
		if n > 0 {
			win := append(append([]byte(nil), tail...), buf[:n]...)
			cids = appendUniqueMatches(cids, seenC, reGoogleClientID.FindAll(win, 32))
			secs = appendUniqueMatches(secs, seenS, reGoogleClientSecret.FindAll(win, 32))
			if len(win) > 512 {
				tail = append(tail[:0], win[len(win)-512:]...)
			} else {
				tail = append(tail[:0], win...)
			}
		}
		if rErr != nil {
			break
		}
	}
	return
}

func appendUniqueMatches(dst []string, seen map[string]bool, matches [][]byte) []string {
	for _, m := range matches {
		if s := string(m); !seen[s] {
			seen[s] = true
			dst = append(dst, s)
		}
	}
	return dst
}

func IsPermanentAuthError(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	for _, kw := range []string{"invalid_grant", "unauthorized_client", "invalid_client", "access_denied", "revoked", "http 400", "http 401", "http 403"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func IsLoopbackDebugAddress(val string) bool {
	trimmed := strings.TrimSpace(val)
	if strings.EqualFold(trimmed, "localhost") {
		return true
	}
	ipStr := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
	ip := net.ParseIP(ipStr)
	return ip != nil && ip.IsLoopback()
}

// ExtractSafeLoopbackDebugArgs 从命令行解析受信任的回环远程调试参数（#3404）。
func ExtractSafeLoopbackDebugArgs(args []string, isDesktop bool) []string {
	var switches []string
	for _, a := range args {
		if a == "--" {
			break
		}
		switches = append(switches, a)
	}
	if isDesktop && hasComposerLoopbackPair(switches) {
		return nil
	}
	var portVal, addrVal string
	for i := 0; i < len(switches); i++ {
		name, val, hasEq := splitSwitchFlag(switches[i])
		switch strings.ToLower(name) {
		case "type", "utility-sub-type", "node-ipc", "crashpad-handler", "remote-debugging-pipe":
			return nil
		case "remote-debugging-port":
			if !hasEq && i+1 < len(switches) {
				i++
				val = switches[i]
			}
			p, err := strconv.Atoi(strings.TrimSpace(val))
			if err != nil || p < 0 || p > 65535 || portVal != "" {
				return nil
			}
			portVal = strconv.Itoa(p)
		case "remote-debugging-address":
			if !hasEq && i+1 < len(switches) {
				i++
				val = switches[i]
			}
			if !IsLoopbackDebugAddress(val) || addrVal != "" {
				return nil
			}
			addrVal = strings.TrimSpace(val)
		}
	}
	if portVal == "" {
		return nil
	}
	out := []string{"--remote-debugging-port=" + portVal}
	if addrVal != "" {
		out = append(out, "--remote-debugging-address="+addrVal)
	}
	return out
}

func hasComposerLoopbackPair(switches []string) bool {
	for i := 0; i+1 < len(switches); i++ {
		if switches[i] == "--remote-debugging-address=127.0.0.1" && strings.HasPrefix(switches[i+1], "--remote-debugging-port=") {
			return true
		}
	}
	return false
}

func splitSwitchFlag(raw string) (name, val string, hasEq bool) {
	name = strings.TrimLeft(raw, "-/")
	if eq := strings.IndexByte(name, '='); eq >= 0 {
		return name[:eq], name[eq+1:], true
	}
	return name, "", false
}

func SplitCmdlineArgs(cmdline string) []string {
	var out []string
	var cur strings.Builder
	inQuote := byte(0)
	for i := 0; i < len(cmdline); i++ {
		c := cmdline[i]
		if inQuote != 0 {
			if c == inQuote {
				inQuote = 0
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			continue
		}
		if c == ' ' || c == '\t' {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func HasRemoteDebugPortArg(args []string) bool {
	for _, raw := range args {
		name := strings.ToLower(strings.TrimLeft(strings.TrimSpace(raw), "-/"))
		if name == "remote-debugging-port" || strings.HasPrefix(name, "remote-debugging-port=") {
			return true
		}
	}
	return false
}

func ExtractJWTEmailClaim(idToken string) string {
	parts := strings.Split(strings.TrimSpace(idToken), ".")
	if len(parts) < 2 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		raw, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return ""
		}
	}
	var claims map[string]any
	if json.Unmarshal(raw, &claims) != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(hostenv.FirstString(claims, "email")))
}

func ScheduleForeignFocusRestore(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	go func() {
		for _, delay := range []time.Duration{350 * time.Millisecond, 900 * time.Millisecond} {
			time.Sleep(delay)
			process.RestoreForegroundWindowIfAlive(hwnd)
		}
	}()
}
