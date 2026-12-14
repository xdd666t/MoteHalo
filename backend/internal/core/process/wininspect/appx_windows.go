//go:build windows

package wininspect

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// StoreAppInfo 描述 Windows Store / MSIX 安装包元数据。
type StoreAppInfo struct {
	AppUserModelID  string
	PackageName     string
	PackageFamily   string
	Version         string
	InstallLocation string
	MainExePath     string
}

type cachedStoreDetect struct {
	at    time.Time
	info  StoreAppInfo
	found bool
}

var (
	storeDetectMu                sync.Mutex
	storeDetectCache             = map[string]cachedStoreDetect{}
	storeKernel32DLL             = windows.NewLazySystemDLL("kernel32.dll")
	procGetPackagePathByFullName = storeKernel32DLL.NewProc("GetPackagePathByFullName")
)

const (
	storeDetectCacheTTL = 45 * time.Second
	appxPackagesRegPath = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
)

// DetectStoreApp 检测 Windows Store/MSIX 安装包（带短期缓存）。
func DetectStoreApp(packageNames []string, appIDPrefixes []string, subExeNames []string) (StoreAppInfo, bool) {
	if len(packageNames) == 0 && len(appIDPrefixes) == 0 {
		return StoreAppInfo{}, false
	}
	cacheKey := strings.Join(packageNames, ",") + "|" + strings.Join(appIDPrefixes, ",") + "|" + strings.Join(subExeNames, ",")
	storeDetectMu.Lock()
	if hit, ok := storeDetectCache[cacheKey]; ok && time.Since(hit.at) < storeDetectCacheTTL {
		storeDetectMu.Unlock()
		return hit.info, hit.found
	}
	storeDetectMu.Unlock()

	info, found := DetectStoreAppNative(packageNames, appIDPrefixes, subExeNames)
	storeDetectMu.Lock()
	storeDetectCache[cacheKey] = cachedStoreDetect{at: time.Now(), info: info, found: found}
	storeDetectMu.Unlock()
	return info, found
}

type parsedAppxEntry struct {
	fullName    string
	pkgName     string
	version     string
	familyName  string
	installPath string
}

func selectBestAppxEntry(subNames, exactNames, prefixes []string) *parsedAppxEntry {
	var bestExact, bestPrefix *parsedAppxEntry
	for _, fullName := range subNames {
		pkgName, version, familyName, ok := ParseAppxFullName(fullName)
		if !ok {
			continue
		}
		lowName, lowFamily := strings.ToLower(pkgName), strings.ToLower(familyName)
		cand := parsedAppxEntry{fullName: fullName, pkgName: pkgName, version: version, familyName: familyName}
		if matchesExactName(lowName, exactNames) {
			if bestExact == nil || CompareDottedVersion(cand.version, bestExact.version) > 0 {
				bestExact = &cand
			}
			continue
		}
		if bestExact == nil && matchesAnyPrefix(lowName, lowFamily, prefixes) {
			if bestPrefix == nil || CompareDottedVersion(cand.version, bestPrefix.version) > 0 {
				bestPrefix = &cand
			}
		}
	}
	if bestExact != nil {
		return bestExact
	}
	return bestPrefix
}

func matchesExactName(lowName string, exactNames []string) bool {
	for _, want := range exactNames {
		if lowName == want {
			return true
		}
	}
	return false
}

func matchesAnyPrefix(lowName, lowFamily string, prefixes []string) bool {
	for _, pf := range prefixes {
		if strings.HasPrefix(lowName, pf) || strings.HasPrefix(lowFamily, pf) {
			return true
		}
	}
	return false
}

// DetectStoreAppNative 直接枚举本机用户 Appx 注册表仓库并解析 AppxManifest.xml。
func DetectStoreAppNative(packageNames []string, appIDPrefixes []string, subExeNames []string) (StoreAppInfo, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, appxPackagesRegPath, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return StoreAppInfo{}, false
	}
	defer func() { _ = k.Close() }()

	subNames, err := k.ReadSubKeyNames(-1)
	if err != nil || len(subNames) == 0 {
		return StoreAppInfo{}, false
	}
	exactNames := normalizeLowerNonEmpty(packageNames)
	prefixes := normalizeLowerNonEmpty(appIDPrefixes)
	chosen := selectBestAppxEntry(subNames, exactNames, prefixes)
	if chosen == nil {
		return StoreAppInfo{}, false
	}
	chosen.installPath = readAppxInstallLocation(chosen.fullName)
	appID := ResolveAppxApplicationID(chosen.installPath)
	aumid := ""
	if chosen.familyName != "" {
		if appID == "" {
			appID = "App"
		}
		aumid = chosen.familyName + "!" + appID
	}
	info := StoreAppInfo{
		AppUserModelID:  aumid,
		PackageName:     chosen.pkgName,
		PackageFamily:   chosen.familyName,
		Version:         chosen.version,
		InstallLocation: chosen.installPath,
	}
	if info.InstallLocation != "" {
		info.MainExePath = findStoreMainExe(info.InstallLocation, subExeNames)
	}
	if info.AppUserModelID == "" && info.InstallLocation == "" {
		return StoreAppInfo{}, false
	}
	return info, true
}

func normalizeLowerNonEmpty(list []string) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		if t := strings.ToLower(strings.TrimSpace(item)); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ParseAppxFullName 解析标准 Windows PackageFullName：<Name>_<Version>_<Arch>_<ResourceId>_<PublisherId>。
func ParseAppxFullName(fullName string) (pkgName, version, familyName string, ok bool) {
	parts := strings.Split(fullName, "_")
	if len(parts) < 5 {
		return "", "", "", false
	}
	pkgName = strings.TrimSpace(parts[0])
	version = strings.TrimSpace(parts[1])
	pubID := strings.TrimSpace(parts[len(parts)-1])
	if pkgName == "" || pubID == "" {
		return "", "", "", false
	}
	return pkgName, version, pkgName + "_" + pubID, true
}

// CompareDottedVersion 按点分数字比较版本号。
func CompareDottedVersion(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	n := max(len(pa), len(pb))
	for i := 0; i < n; i++ {
		var va, vb int
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if va != vb {
			if va > vb {
				return 1
			}
			return -1
		}
	}
	return strings.Compare(a, b)
}

func readAppxInstallLocation(fullName string) string {
	if sub, err := registry.OpenKey(registry.CURRENT_USER, appxPackagesRegPath+`\`+fullName, registry.QUERY_VALUE); err == nil {
		val, _, vErr := sub.GetStringValue("PackageRootFolder")
		_ = sub.Close()
		if vErr == nil && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val)
		}
	}
	return readAppxPathViaKernel32(fullName)
}

func readAppxPathViaKernel32(fullName string) string {
	if procGetPackagePathByFullName.Find() != nil {
		return ""
	}
	fn16, err := syscall.UTF16PtrFromString(fullName)
	if err != nil {
		return ""
	}
	var length uint32
	r1, _, _ := procGetPackagePathByFullName.Call(uintptr(unsafe.Pointer(fn16)), uintptr(unsafe.Pointer(&length)), 0)
	const errInsufficientBuffer = 122
	if r1 != errInsufficientBuffer || length == 0 || length > 4096 {
		return ""
	}
	buf := make([]uint16, length)
	r2, _, _ := procGetPackagePathByFullName.Call(uintptr(unsafe.Pointer(fn16)), uintptr(unsafe.Pointer(&length)), uintptr(unsafe.Pointer(&buf[0])))
	if r2 != 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

// ResolveAppxApplicationID 从 AppxManifest.xml 读取第一个 Application Id。
func ResolveAppxApplicationID(installLocation string) string {
	if strings.TrimSpace(installLocation) == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(installLocation, "AppxManifest.xml"))
	if err != nil || len(raw) == 0 {
		return ""
	}
	var manifest struct {
		Applications struct {
			Application []struct {
				ID string `xml:"Id,attr"`
			} `xml:"Application"`
		} `xml:"Applications"`
	}
	if xml.Unmarshal(raw, &manifest) != nil {
		return ""
	}
	for _, app := range manifest.Applications.Application {
		if id := strings.TrimSpace(app.ID); id != "" {
			return id
		}
	}
	return ""
}

func findStoreMainExe(installLocation string, subExeNames []string) string {
	for _, dir := range []string{filepath.Join(installLocation, "app"), installLocation} {
		for _, name := range subExeNames {
			cand := filepath.Join(dir, name)
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
	}
	return ""
}
