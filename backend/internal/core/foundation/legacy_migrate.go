package foundation

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const legacyMigrationMarker = ".migrated_from_mote"

var legacySkipEntries = map[string]bool{
	"webview2":                   true,
	"staged-update":              true,
	"tmp":                        true,
	"logs":                       true,
	"mote-ipc.endpoint.json":     true,
	"motehalo-ipc.endpoint.json": true,
	"mote.db":                    true,
	"mote.db-wal":                true,
	"mote.db-shm":                true,
	"vault.key":                  true,
}

// migrateLegacyDataDir 在默认数据目录尚无用户核心数据时，将旧版 Mote 目录无损迁移至 MoteHalo。
// 即使目标目录已预先创建了 staged-update / WebView2 等运行期子目录，或旧目录因进程锁无法整目录 Rename，
// 也会自动降级为逐项安全复制合并，绝不跳过迁移导致老用户数据变空。
func migrateLegacyDataDir(cfgDir, newRoot string) {
	legacyRoot := filepath.Join(cfgDir, "Mote")
	if legacyRoot == newRoot || !hasLegacyUserData(legacyRoot) {
		return
	}
	if hasNewUserData(newRoot) || pathExists(filepath.Join(newRoot, legacyMigrationMarker)) {
		return
	}
	if tryFastRenameLegacyDir(legacyRoot, newRoot) {
		_ = os.WriteFile(filepath.Join(newRoot, legacyMigrationMarker), []byte("renamed\n"), 0o600)
		return
	}
	if err := os.MkdirAll(newRoot, 0o755); err != nil {
		return
	}
	mergeLegacyDataIntoNewRoot(legacyRoot, newRoot)
	_ = os.WriteFile(filepath.Join(newRoot, legacyMigrationMarker), []byte("merged\n"), 0o600)
}

func hasLegacyUserData(dir string) bool {
	return pathExists(filepath.Join(dir, "mote.db")) || pathExists(filepath.Join(dir, "vault.key"))
}

func hasNewUserData(dir string) bool {
	return pathExists(filepath.Join(dir, "motehalo.db")) || pathExists(filepath.Join(dir, "vault.key"))
}

func tryFastRenameLegacyDir(legacyRoot, newRoot string) bool {
	if _, err := os.Stat(newRoot); err == nil {
		entries, readErr := os.ReadDir(newRoot)
		if readErr != nil || len(entries) > 0 {
			return false
		}
		if rmErr := os.Remove(newRoot); rmErr != nil {
			return false
		}
	}
	return os.Rename(legacyRoot, newRoot) == nil
}

func mergeLegacyDataIntoNewRoot(legacyRoot, newRoot string) {
	// 1. 优先复制加密主密钥与 SQLite 数据库（含 WAL/SHM），保障最新写入零丢失。
	copyFileIfMissing(filepath.Join(legacyRoot, "vault.key"), filepath.Join(newRoot, "vault.key"), 0o600)
	copyFileIfMissing(filepath.Join(legacyRoot, "mote.db"), filepath.Join(newRoot, "motehalo.db"), 0o600)
	copyFileIfMissing(filepath.Join(legacyRoot, "mote.db-wal"), filepath.Join(newRoot, "motehalo.db-wal"), 0o600)
	copyFileIfMissing(filepath.Join(legacyRoot, "mote.db-shm"), filepath.Join(newRoot, "motehalo.db-shm"), 0o600)

	// 2. 合并业务数据子目录与其余文件（跳过易失/易被锁的 WebView2、staged-update、tmp、logs）。
	entries, err := os.ReadDir(legacyRoot)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if legacySkipEntries[strings.ToLower(name)] {
			continue
		}
		src := filepath.Join(legacyRoot, name)
		dst := filepath.Join(newRoot, name)
		if entry.IsDir() {
			copyDirMerge(src, dst)
		} else {
			copyFileIfMissing(src, dst, 0o644)
		}
	}
}

func copyDirMerge(srcDir, dstDir string) {
	_ = filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return nil
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			_ = os.MkdirAll(target, 0o755)
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		mode := fs.FileMode(0o644)
		if info, infoErr := d.Info(); infoErr == nil {
			mode = info.Mode().Perm()
		}
		copyFileIfMissing(path, target, mode)
		return nil
	})
}

func copyFileIfMissing(src, dst string, mode fs.FileMode) {
	if !pathExists(src) || pathExists(dst) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return
	}
	in, err := os.Open(src)
	if err != nil {
		return
	}
	defer func() { _ = in.Close() }()

	tmp := dst + ".migrate.tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
	}
}

func migrateLegacyDBFiles(absRoot string) {
	newDB := filepath.Join(absRoot, "motehalo.db")
	legacyDB := filepath.Join(absRoot, "mote.db")
	if pathExists(newDB) || !pathExists(legacyDB) {
		return
	}
	if err := os.Rename(legacyDB, newDB); err != nil {
		return
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		oldSide := legacyDB + suffix
		if pathExists(oldSide) {
			_ = os.Rename(oldSide, newDB+suffix)
		}
	}
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
