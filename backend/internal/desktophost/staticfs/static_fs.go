package staticfs

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	maxStaticSnapshotBytes = 64 << 20 // 64 MiB 安全上限，防异常目录撑爆常驻内存
	maxStaticSnapshotFiles = 4096
)

// PinnedStaticFS 为桌面前端目录（web-dist）提供零启动开销的读写代理，并支持在原地热更新替换磁盘目录前
// 一键冻结为不可变内存快照，确保运行中的旧版本 WebView2 仍可完整加载本版本的动态导入 chunk。
type PinnedStaticFS struct {
	dir    string
	mu     sync.RWMutex
	active fs.FS
	frozen bool
}

var (
	_ fs.FS         = (*PinnedStaticFS)(nil)
	_ fs.StatFS     = (*PinnedStaticFS)(nil)
	_ fs.ReadFileFS = (*PinnedStaticFS)(nil)
	_ fs.ReadDirFS  = (*PinnedStaticFS)(nil)
)

// NewPinnedStaticFS 创建指向指定 web-dist 目录的可冻结静态文件系统。
func NewPinnedStaticFS(dir string) *PinnedStaticFS {
	cleanDir := filepath.Clean(dir)
	return &PinnedStaticFS{
		dir:    cleanDir,
		active: os.DirFS(cleanDir),
	}
}

func (p *PinnedStaticFS) currentFS() fs.FS {
	p.mu.RLock()
	fsys := p.active
	p.mu.RUnlock()
	return fsys
}

// IsFrozen 报告当前是否已冻结为内存快照。
func (p *PinnedStaticFS) IsFrozen() bool {
	p.mu.RLock()
	frozen := p.frozen
	p.mu.RUnlock()
	return frozen
}

// Freeze 将当前磁盘上的前端产物目录冻结为不可变内存快照。
// 该方法是幂等的：一旦冻结，后续再次调用不会覆盖已冻结的当前运行版本快照。
func (p *PinnedStaticFS) Freeze() error {
	p.mu.RLock()
	if p.frozen {
		p.mu.RUnlock()
		return nil
	}
	p.mu.RUnlock()

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.frozen {
		return nil
	}
	snap, err := snapshotDirToMemFS(p.dir, maxStaticSnapshotBytes, maxStaticSnapshotFiles)
	if err != nil {
		return err
	}
	p.active = snap
	p.frozen = true
	return nil
}

func (p *PinnedStaticFS) Open(name string) (fs.File, error) {
	return p.currentFS().Open(name)
}

func (p *PinnedStaticFS) Stat(name string) (fs.FileInfo, error) {
	return fs.Stat(p.currentFS(), name)
}

func (p *PinnedStaticFS) ReadFile(name string) ([]byte, error) {
	return fs.ReadFile(p.currentFS(), name)
}

func (p *PinnedStaticFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return fs.ReadDir(p.currentFS(), name)
}

type memEntry struct {
	name    string
	data    []byte
	mode    fs.FileMode
	modTime time.Time
	isDir   bool
}

func (e *memEntry) Name() string       { return e.name }
func (e *memEntry) Size() int64        { return int64(len(e.data)) }
func (e *memEntry) Mode() fs.FileMode  { return e.mode }
func (e *memEntry) ModTime() time.Time { return e.modTime }
func (e *memEntry) IsDir() bool        { return e.isDir }
func (e *memEntry) Sys() any           { return nil }

type memDirEntry struct {
	entry *memEntry
}

func (d memDirEntry) Name() string               { return d.entry.name }
func (d memDirEntry) IsDir() bool                { return d.entry.isDir }
func (d memDirEntry) Type() fs.FileMode          { return d.entry.mode.Type() }
func (d memDirEntry) Info() (fs.FileInfo, error) { return d.entry, nil }

type memStaticFS struct {
	entries map[string]*memEntry
	dirs    map[string][]fs.DirEntry
}

var (
	_ fs.FS         = (*memStaticFS)(nil)
	_ fs.StatFS     = (*memStaticFS)(nil)
	_ fs.ReadFileFS = (*memStaticFS)(nil)
	_ fs.ReadDirFS  = (*memStaticFS)(nil)
)

type staticSnapshotBuilder struct {
	rootDir     string
	maxBytes    int64
	maxFiles    int
	entries     map[string]*memEntry
	dirChildren map[string][]fs.DirEntry
	totalBytes  int64
	fileCount   int
}

func snapshotDirToMemFS(rootDir string, maxBytes int64, maxFiles int) (*memStaticFS, error) {
	rootInfo, err := os.Stat(rootDir)
	if err != nil {
		return nil, fmt.Errorf("stat static dir %q: %w", rootDir, err)
	}
	if !rootInfo.IsDir() {
		return nil, fmt.Errorf("static path %q is not a directory", rootDir)
	}

	b := &staticSnapshotBuilder{
		rootDir:  rootDir,
		maxBytes: maxBytes,
		maxFiles: maxFiles,
		entries: map[string]*memEntry{
			".": {name: ".", mode: fs.ModeDir | 0o555, modTime: rootInfo.ModTime(), isDir: true},
		},
		dirChildren: map[string][]fs.DirEntry{},
	}
	if err := filepath.WalkDir(rootDir, b.visit); err != nil {
		return nil, err
	}
	if idx, ok := b.entries["index.html"]; !ok || idx.isDir {
		return nil, fmt.Errorf("static dir %q missing index.html", rootDir)
	}
	for dirKey, list := range b.dirChildren {
		sort.Slice(list, func(i, j int) bool {
			return list[i].Name() < list[j].Name()
		})
		b.dirChildren[dirKey] = list
	}
	return &memStaticFS{entries: b.entries, dirs: b.dirChildren}, nil
}

func (b *staticSnapshotBuilder) visit(fullPath string, d fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if d.Type()&os.ModeSymlink != 0 {
		if d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	}
	rel, err := filepath.Rel(b.rootDir, fullPath)
	if err != nil {
		return err
	}
	relSlash := filepath.ToSlash(rel)
	if relSlash == "." || !fs.ValidPath(relSlash) {
		return nil
	}
	info, err := d.Info()
	if err != nil {
		return err
	}
	parent := path.Dir(relSlash)
	if d.IsDir() {
		me := &memEntry{name: path.Base(relSlash), mode: fs.ModeDir | (info.Mode().Perm() & 0o555), modTime: info.ModTime(), isDir: true}
		b.entries[relSlash] = me
		b.dirChildren[parent] = append(b.dirChildren[parent], memDirEntry{entry: me})
		return nil
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	return b.addRegularFile(fullPath, relSlash, parent, info)
}

func (b *staticSnapshotBuilder) addRegularFile(fullPath, relSlash, parent string, info fs.FileInfo) error {
	b.fileCount++
	if b.maxFiles > 0 && b.fileCount > b.maxFiles {
		return fmt.Errorf("static dir %q exceeds file limit (%d)", b.rootDir, b.maxFiles)
	}
	if b.maxBytes > 0 && b.totalBytes+info.Size() > b.maxBytes {
		return fmt.Errorf("static dir %q exceeds byte limit (%d)", b.rootDir, b.maxBytes)
	}
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return err
	}
	b.totalBytes += int64(len(raw))
	if b.maxBytes > 0 && b.totalBytes > b.maxBytes {
		return fmt.Errorf("static dir %q exceeds byte limit (%d)", b.rootDir, b.maxBytes)
	}
	me := &memEntry{name: path.Base(relSlash), data: raw, mode: info.Mode().Perm() & 0o444, modTime: info.ModTime(), isDir: false}
	b.entries[relSlash] = me
	b.dirChildren[parent] = append(b.dirChildren[parent], memDirEntry{entry: me})
	return nil
}

func (m *memStaticFS) lookup(op, name string) (*memEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	e, ok := m.entries[name]
	if !ok {
		return nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
	}
	return e, nil
}

func (m *memStaticFS) Open(name string) (fs.File, error) {
	e, err := m.lookup("open", name)
	if err != nil {
		return nil, err
	}
	if e.isDir {
		return &memDirFile{
			entry:   e,
			entries: m.dirs[name],
		}, nil
	}
	return &memReadSeekerFile{
		entry:  e,
		reader: bytes.NewReader(e.data),
	}, nil
}

func (m *memStaticFS) Stat(name string) (fs.FileInfo, error) {
	e, err := m.lookup("stat", name)
	if err != nil {
		return nil, err
	}
	return e, nil
}

func (m *memStaticFS) ReadFile(name string) ([]byte, error) {
	e, err := m.lookup("readfile", name)
	if err != nil {
		return nil, err
	}
	if e.isDir {
		return nil, &fs.PathError{Op: "readfile", Path: name, Err: fs.ErrInvalid}
	}
	out := make([]byte, len(e.data))
	copy(out, e.data)
	return out, nil
}

func (m *memStaticFS) ReadDir(name string) ([]fs.DirEntry, error) {
	e, err := m.lookup("readdir", name)
	if err != nil {
		return nil, err
	}
	if !e.isDir {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	list := m.dirs[name]
	out := make([]fs.DirEntry, len(list))
	copy(out, list)
	return out, nil
}

type memReadSeekerFile struct {
	entry  *memEntry
	reader *bytes.Reader
}

var (
	_ fs.File       = (*memReadSeekerFile)(nil)
	_ io.ReadSeeker = (*memReadSeekerFile)(nil)
	_ io.ReaderAt   = (*memReadSeekerFile)(nil)
)

func (f *memReadSeekerFile) Stat() (fs.FileInfo, error) { return f.entry, nil }
func (f *memReadSeekerFile) Read(p []byte) (int, error) { return f.reader.Read(p) }
func (f *memReadSeekerFile) Seek(offset int64, whence int) (int64, error) {
	return f.reader.Seek(offset, whence)
}
func (f *memReadSeekerFile) ReadAt(p []byte, off int64) (int, error) {
	return f.reader.ReadAt(p, off)
}
func (f *memReadSeekerFile) Close() error { return nil }

type memDirFile struct {
	entry   *memEntry
	entries []fs.DirEntry
	offset  int
}

var _ fs.ReadDirFile = (*memDirFile)(nil)

func (d *memDirFile) Stat() (fs.FileInfo, error) { return d.entry, nil }
func (d *memDirFile) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.entry.name, Err: fs.ErrInvalid}
}
func (d *memDirFile) Close() error { return nil }
func (d *memDirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if n <= 0 {
		rem := d.entries[d.offset:]
		d.offset = len(d.entries)
		out := make([]fs.DirEntry, len(rem))
		copy(out, rem)
		return out, nil
	}
	if d.offset >= len(d.entries) {
		return nil, io.EOF
	}
	end := d.offset + n
	if end > len(d.entries) {
		end = len(d.entries)
	}
	out := make([]fs.DirEntry, end-d.offset)
	copy(out, d.entries[d.offset:end])
	d.offset = end
	return out, nil
}
