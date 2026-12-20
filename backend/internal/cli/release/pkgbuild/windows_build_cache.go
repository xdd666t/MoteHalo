package pkgbuild

import (
	"motehalo/backend/internal/cli/cliutil"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"motehalo/backend/internal/core/i18n"
)

const webBuildStampRelPath = ".tsbuild/motehalo-web-build-stamp.json"

type webBuildStamp struct {
	SourceHash       string `json:"sourceHash"`
	DistManifestHash string `json:"distManifestHash"`
	DistFileCount    int    `json:"distFileCount"`
}

// SyncDirStats 记录目录差量同步后的文件变更统计。
type SyncDirStats struct {
	Copied  int
	Skipped int
	Removed int
}

var webRootConfigFiles = []string{
	"index.html",
	"package.json",
	"pnpm-lock.yaml",
	"pnpm-workspace.yaml",
	"vite.config.ts",
	"tsconfig.json",
	"tsconfig.base.json",
	"tsconfig.app.json",
	"tailwind.config.ts",
	"postcss.config.js",
}

var webSourceDirs = []string{
	"src",
	"packages",
	"scripts",
	"public",
}

var webIgnoredDirs = map[string]bool{
	"node_modules": true,
	"dist":         true,
	".tsbuild":     true,
	".vite":        true,
	"__tests__":    true,
	"coverage":     true,
}

func isIgnoredWebTestFile(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".test.ts") ||
		strings.HasSuffix(lower, ".test.tsx") ||
		strings.HasSuffix(lower, ".spec.ts") ||
		strings.HasSuffix(lower, ".spec.tsx")
}

func collectWebInputFiles(webDir string) ([]string, error) {
	var files []string
	for _, name := range webRootConfigFiles {
		p := filepath.Join(webDir, name)
		if cliutil.FileExists(p) {
			files = append(files, name)
		}
	}

	for _, dirName := range webSourceDirs {
		base := filepath.Join(webDir, dirName)
		if !cliutil.DirExists(base) {
			continue
		}
		err := filepath.WalkDir(base, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, relErr := filepath.Rel(webDir, p)
			if relErr != nil {
				return relErr
			}
			slashRel := filepath.ToSlash(rel)
			if d.IsDir() {
				if webIgnoredDirs[d.Name()] {
					return filepath.SkipDir
				}
				// public/cmaps 与 public/standard_fonts 由 sync-office-assets.mjs 按 pnpm-lock.yaml 确定性同步，避免缓存抖动。
				if slashRel == "public/cmaps" || slashRel == "public/standard_fonts" {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || isIgnoredWebTestFile(d.Name()) {
				return nil
			}
			files = append(files, slashRel)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	sort.Strings(files)
	return files, nil
}

// ComputeWebSourceFingerprint 并发计算 web/ 构建相关源码与配置文件的内容 SHA-256 指纹。
func ComputeWebSourceFingerprint(webDir string) (string, error) {
	files, err := collectWebInputFiles(webDir)
	if err != nil {
		return "", err
	}
	digests := make([]string, len(files))
	workerCount := runtime.NumCPU()
	if workerCount > 8 {
		workerCount = 8
	}
	if workerCount < 1 {
		workerCount = 1
	}

	jobs := make(chan int, len(files))
	for i := range files {
		jobs <- i
	}
	close(jobs)

	var (
		wg       sync.WaitGroup
		firstErr error
		errOnce  sync.Once
	)
	for w := 0; w < workerCount; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				fullPath := filepath.Join(webDir, filepath.FromSlash(files[idx]))
				h, hErr := cliutil.Sha256File(fullPath)
				if hErr != nil {
					errOnce.Do(func() { firstErr = hErr })
					return
				}
				digests[idx] = h
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return "", firstErr
	}

	total := sha256.New()
	for i, rel := range files {
		_, _ = io.WriteString(total, rel)
		_, _ = total.Write([]byte{0})
		_, _ = io.WriteString(total, digests[i])
		_, _ = total.Write([]byte{'\n'})
	}
	return hex.EncodeToString(total.Sum(nil)), nil
}

func computeDirManifestHash(dir string) (string, int, error) {
	if !cliutil.DirExists(dir) {
		return "", 0, os.ErrNotExist
	}
	type entryMeta struct {
		rel     string
		size    int64
		modNano int64
	}
	var entries []entryMeta
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(dir, p)
		if relErr != nil {
			return relErr
		}
		entries = append(entries, entryMeta{
			rel:     filepath.ToSlash(rel),
			size:    info.Size(),
			modNano: info.ModTime().UnixNano(),
		})
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].rel < entries[j].rel
	})
	h := sha256.New()
	for _, e := range entries {
		_, _ = io.WriteString(h, e.rel)
		_, _ = h.Write([]byte{0})
		_, _ = io.WriteString(h, strconv.FormatInt(e.size, 10))
		_, _ = h.Write([]byte{0})
		_, _ = io.WriteString(h, strconv.FormatInt(e.modNano, 10))
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), len(entries), nil
}

func webBuildStampPath(webDir string) string {
	return filepath.Join(webDir, filepath.FromSlash(webBuildStampRelPath))
}

// CheckWebBuildCache 校验 web/ 源码指纹与 web/dist 产物清单是否完整匹配，命中时可跳过 pnpm build。
func CheckWebBuildCache(webDir string) (string, bool, error) {
	sourceHash, err := ComputeWebSourceFingerprint(webDir)
	if err != nil {
		return "", false, err
	}
	raw, err := os.ReadFile(webBuildStampPath(webDir))
	if err != nil {
		return sourceHash, false, nil
	}
	var stamp webBuildStamp
	if err := json.Unmarshal(raw, &stamp); err != nil {
		return sourceHash, false, nil
	}
	if stamp.SourceHash == "" || stamp.SourceHash != sourceHash {
		return sourceHash, false, nil
	}
	distDir := filepath.Join(webDir, "dist")
	if !cliutil.FileExists(filepath.Join(distDir, "index.html")) {
		return sourceHash, false, nil
	}
	distHash, distCount, err := computeDirManifestHash(distDir)
	if err != nil || distCount == 0 {
		return sourceHash, false, nil
	}
	if stamp.DistManifestHash != distHash || stamp.DistFileCount != distCount {
		return sourceHash, false, nil
	}
	return sourceHash, true, nil
}

// WriteWebBuildStamp 记录本次前端构建的源码指纹与 dist 产物清单，供后续打包增量复用。
func WriteWebBuildStamp(webDir, sourceHash string) error {
	if strings.TrimSpace(sourceHash) == "" {
		var err error
		sourceHash, err = ComputeWebSourceFingerprint(webDir)
		if err != nil {
			return err
		}
	}
	distHash, distCount, err := computeDirManifestHash(filepath.Join(webDir, "dist"))
	if err != nil {
		return err
	}
	stamp := webBuildStamp{
		SourceHash:       sourceHash,
		DistManifestHash: distHash,
		DistFileCount:    distCount,
	}
	data, err := json.MarshalIndent(stamp, "", "  ")
	if err != nil {
		return err
	}
	stampPath := webBuildStampPath(webDir)
	if err := os.MkdirAll(filepath.Dir(stampPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(stampPath, append(data, '\n'), 0o644)
}

// WriteFileIfChanged 仅在目标文件不存在或内容不一致时写入，避免无效刷盘与时间戳抖动。
func WriteFileIfChanged(path string, data []byte, perm os.FileMode) (bool, error) {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, data, perm); err != nil {
		return false, err
	}
	return true, nil
}

// SyncDirIncremental 按大小与修改时间对 srcDir -> dstDir 执行增量差量同步，并清理 dstDir 中的陈旧文件与空目录。
func SyncDirIncremental(srcDir, dstDir string) (SyncDirStats, error) {
	var stats SyncDirStats
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return stats, err
	}
	expectedFiles := make(map[string]struct{})
	expectedDirs := make(map[string]struct{})
	expectedDirs["."] = struct{}{}

	err := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(srcDir, p)
		if relErr != nil {
			return relErr
		}
		slashRel := filepath.ToSlash(rel)
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			expectedDirs[slashRel] = struct{}{}
			return os.MkdirAll(target, 0o755)
		}
		srcInfo, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		if !srcInfo.Mode().IsRegular() {
			return nil
		}
		expectedFiles[slashRel] = struct{}{}

		if dstInfo, statErr := os.Stat(target); statErr == nil &&
			dstInfo.Mode().IsRegular() &&
			dstInfo.Size() == srcInfo.Size() &&
			dstInfo.ModTime().Equal(srcInfo.ModTime()) {
			stats.Skipped++
			return nil
		}
		if err := cliutil.CopyFile(p, target); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cliRelease.pkgbuild.copyFileFailed", slashRel), err)
		}
		_ = os.Chtimes(target, srcInfo.ModTime(), srcInfo.ModTime())
		stats.Copied++
		return nil
	})
	if err != nil {
		return stats, err
	}

	var staleFiles []string
	var staleDirs []string
	err = filepath.WalkDir(dstDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(dstDir, p)
		if relErr != nil || rel == "." {
			return relErr
		}
		slashRel := filepath.ToSlash(rel)
		if d.IsDir() {
			if _, ok := expectedDirs[slashRel]; !ok {
				staleDirs = append(staleDirs, p)
			}
			return nil
		}
		if _, ok := expectedFiles[slashRel]; !ok {
			staleFiles = append(staleFiles, p)
		}
		return nil
	})
	if err != nil {
		return stats, err
	}

	for _, f := range staleFiles {
		if rmErr := os.Remove(f); rmErr == nil {
			stats.Removed++
		}
	}
	sort.Slice(staleDirs, func(i, j int) bool {
		return len(staleDirs[i]) > len(staleDirs[j])
	})
	for _, d := range staleDirs {
		_ = os.RemoveAll(d)
	}
	return stats, nil
}
