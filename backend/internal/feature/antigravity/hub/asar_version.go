package hub

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type cachedASARVersion struct {
	size        int64
	modUnixNano int64
	version     string
	ok          bool
}

var (
	asarCacheMu sync.RWMutex
	asarCache   = map[string]cachedASARVersion{}
)

const (
	maxASARHeaderBytes  = 4 * 1024 * 1024
	maxASARPackageBytes = 64 * 1024
)

// ReadDesktopVersionFromASAR 纯 Go 解析 Electron app.asar 中的 package.json 版本号（按 path+mtime+size 缓存，避免重复读取 4MB 头）。
func ReadDesktopVersionFromASAR(asarPath string) (string, bool) {
	st, err := os.Stat(asarPath)
	if err != nil || st.IsDir() || st.Size() < 16 {
		return "", false
	}
	cacheKey := strings.ToLower(filepath.Clean(asarPath))
	size := st.Size()
	modNano := st.ModTime().UnixNano()
	asarCacheMu.RLock()
	if hit, ok := asarCache[cacheKey]; ok && hit.size == size && hit.modUnixNano == modNano {
		asarCacheMu.RUnlock()
		return hit.version, hit.ok
	}
	asarCacheMu.RUnlock()

	f, err := os.Open(asarPath)
	if err != nil {
		return "", false
	}
	defer f.Close()
	fileLen := uint64(size)

	var prefix [16]byte
	if _, err = io.ReadFull(f, prefix[:]); err != nil {
		return "", false
	}
	word0 := binary.LittleEndian.Uint32(prefix[0:4])
	headerSize := binary.LittleEndian.Uint32(prefix[4:8])
	headerPayloadSize := binary.LittleEndian.Uint32(prefix[8:12])
	jsonSize := binary.LittleEndian.Uint32(prefix[12:16])
	dataStart := uint64(8) + uint64(headerSize)
	if word0 != 4 ||
		headerSize > maxASARHeaderBytes ||
		uint64(headerPayloadSize)+4 != uint64(headerSize) ||
		uint64(jsonSize)+4 > uint64(headerPayloadSize) ||
		dataStart > fileLen {
		return "", false
	}

	headerBuf := make([]byte, jsonSize)
	if _, err = io.ReadFull(f, headerBuf); err != nil {
		return "", false
	}
	var meta struct {
		Files map[string]struct {
			Size   uint64 `json:"size"`
			Offset string `json:"offset"`
		} `json:"files"`
	}
	if err = json.Unmarshal(headerBuf, &meta); err != nil {
		return "", false
	}
	pkgEntry, ok := meta.Files["package.json"]
	if !ok || pkgEntry.Size == 0 || pkgEntry.Size > maxASARPackageBytes {
		return "", false
	}
	offset, err := strconv.ParseUint(strings.TrimSpace(pkgEntry.Offset), 10, 64)
	if err != nil {
		return "", false
	}
	start := dataStart + offset
	if start < dataStart || start+pkgEntry.Size < start || start+pkgEntry.Size > fileLen {
		return "", false
	}
	if _, err = f.Seek(int64(start), io.SeekStart); err != nil {
		return "", false
	}
	pkgBuf := make([]byte, pkgEntry.Size)
	if _, err = io.ReadFull(f, pkgBuf); err != nil {
		return "", false
	}
	var pkg struct {
		ProductName string `json:"productName"`
		Name        string `json:"name"`
		Version     string `json:"version"`
	}
	if err = json.Unmarshal(pkgBuf, &pkg); err != nil {
		return "", false
	}
	prod := strings.TrimSpace(pkg.ProductName)
	if prod == "" {
		prod = strings.TrimSpace(pkg.Name)
	}
	if !strings.EqualFold(prod, "Antigravity") && !strings.EqualFold(prod, "Antigravity IDE") {
		return "", false
	}
	ver := strings.TrimSpace(pkg.Version)
	okVer := ver != ""
	asarCacheMu.Lock()
	asarCache[cacheKey] = cachedASARVersion{size: size, modUnixNano: modNano, version: ver, ok: okVer}
	asarCacheMu.Unlock()
	return ver, okVer
}

// ResolveInstalledDesktopVersion 从可执行路径附近或系统标准目录读取 Electron app.asar 版本号。
func ResolveInstalledDesktopVersion(exePath string) string {
	var cands []string
	trimmed := strings.TrimSpace(exePath)
	if trimmed != "" {
		if strings.HasSuffix(strings.ToLower(trimmed), ".app") {
			cands = append(cands, filepath.Join(trimmed, "Contents", "Resources", "app.asar"))
		} else {
			dir := filepath.Dir(trimmed)
			cands = append(cands,
				filepath.Join(dir, "resources", "app.asar"),
				filepath.Join(filepath.Dir(dir), "resources", "app.asar"),
			)
		}
	}
	cands = append(cands,
		"/usr/share/antigravity/resources/app.asar",
		"/opt/Antigravity/resources/app.asar",
	)
	for _, c := range cands {
		if ver, ok := ReadDesktopVersionFromASAR(c); ok {
			return ver
		}
	}
	return ""
}
