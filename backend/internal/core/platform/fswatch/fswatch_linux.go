//go:build linux

package fswatch

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// FileWatcher 基于 Linux inotify 的零依赖内核文件监听器（空闲 0% CPU）。
type FileWatcher struct {
	debouncer *watchDebouncer

	mu      sync.Mutex
	closed  bool
	fd      int
	stopR   int
	stopW   int
	wdMeta  map[int]WatchTarget
	started bool
	done    chan struct{}
}

func NewFileWatcher(debounce time.Duration, onBatch func(paths []string)) (*FileWatcher, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	var p [2]int
	if err := unix.Pipe2(p[:], unix.O_CLOEXEC|unix.O_NONBLOCK); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	fw := &FileWatcher{
		debouncer: newWatchDebouncer(debounce, onBatch),
		fd:        fd,
		stopR:     p[0],
		stopW:     p[1],
		wdMeta:    make(map[int]WatchTarget),
		done:      make(chan struct{}),
	}
	fw.started = true
	go fw.loop()
	return fw, nil
}

func (w *FileWatcher) Active() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.closed && len(w.wdMeta) > 0
}

func (w *FileWatcher) SetTargets(targets []WatchTarget) error {
	if w == nil {
		return nil
	}
	norm := normalizeWatchTargets(targets)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	for wd := range w.wdMeta {
		_, _ = unix.InotifyRmWatch(w.fd, uint32(wd))
	}
	w.wdMeta = make(map[int]WatchTarget)

	const mask = unix.IN_MODIFY | unix.IN_CLOSE_WRITE | unix.IN_MOVED_TO | unix.IN_CREATE
	addDir := func(dir string, spec WatchTarget) {
		wd, err := unix.InotifyAddWatch(w.fd, dir, mask)
		if err == nil && wd >= 0 {
			cp := spec
			cp.Dir = dir
			w.wdMeta[wd] = cp
		}
	}
	for _, t := range norm {
		st, err := os.Stat(t.Dir)
		if err != nil || !st.IsDir() {
			continue
		}
		if !t.Recursive {
			addDir(t.Dir, t)
			continue
		}
		_ = filepath.WalkDir(t.Dir, func(path string, d os.DirEntry, wErr error) error {
			if wErr == nil && d.IsDir() {
				addDir(path, t)
			}
			return nil
		})
	}
	return nil
}

func (w *FileWatcher) Close() error {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	w.mu.Unlock()

	_, _ = unix.Write(w.stopW, []byte{1})
	if w.started {
		<-w.done
	}
	_ = unix.Close(w.fd)
	_ = unix.Close(w.stopR)
	_ = unix.Close(w.stopW)
	w.debouncer.Close()
	return nil
}

func (w *FileWatcher) loop() {
	defer close(w.done)
	buf := make([]byte, 32*1024)
	fds := []unix.PollFd{
		{Fd: int32(w.stopR), Events: unix.POLLIN},
		{Fd: int32(w.fd), Events: unix.POLLIN},
	}
	for {
		n, err := unix.Poll(fds, -1)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}
		if n <= 0 {
			continue
		}
		if fds[0].Revents&unix.POLLIN != 0 {
			return
		}
		if fds[1].Revents&unix.POLLIN == 0 {
			continue
		}
		readN, rErr := unix.Read(w.fd, buf)
		if rErr != nil || readN <= 0 {
			continue
		}
		offset := 0
		for offset+unix.SizeofInotifyEvent <= readN {
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[offset]))
			nameLen := int(ev.Len)
			offset += unix.SizeofInotifyEvent
			if offset+nameLen > readN {
				break
			}
			rawName := buf[offset : offset+nameLen]
			offset += nameLen
			name := strings.TrimRight(string(rawName), "\x00")
			if name == "" {
				continue
			}
			w.mu.Lock()
			spec, ok := w.wdMeta[int(ev.Wd)]
			w.mu.Unlock()
			if ok && matchesWatchSuffix(name, spec.Suffixes) {
				w.debouncer.Add(filepath.Join(spec.Dir, name))
			}
		}
	}
}
