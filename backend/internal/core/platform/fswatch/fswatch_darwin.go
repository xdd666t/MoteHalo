//go:build darwin

package fswatch

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// FileWatcher 基于 macOS kqueue(EVFILT_VNODE) 的零依赖目录事件监听器（空闲 0% CPU）。
type FileWatcher struct {
	debouncer *watchDebouncer

	mu      sync.Mutex
	closed  bool
	kq      int
	stopR   int
	stopW   int
	fdMeta  map[int]WatchTarget
	started bool
	done    chan struct{}
}

func NewFileWatcher(debounce time.Duration, onBatch func(paths []string)) (*FileWatcher, error) {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, err
	}
	var p [2]int
	if err := unix.Pipe(p[:]); err != nil {
		_ = unix.Close(kq)
		return nil, err
	}
	unix.CloseOnExec(kq)
	unix.CloseOnExec(p[0])
	unix.CloseOnExec(p[1])
	_, _ = unix.Kevent(kq, []unix.Kevent_t{{
		Ident:  uint64(p[0]),
		Filter: unix.EVFILT_READ,
		Flags:  unix.EV_ADD | unix.EV_ENABLE,
	}}, nil, nil)
	fw := &FileWatcher{
		debouncer: newWatchDebouncer(debounce, onBatch),
		kq:        kq,
		stopR:     p[0],
		stopW:     p[1],
		fdMeta:    make(map[int]WatchTarget),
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
	return !w.closed && len(w.fdMeta) > 0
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
	for fd := range w.fdMeta {
		_ = unix.Close(fd)
	}
	w.fdMeta = make(map[int]WatchTarget)

	addDir := func(dir string, spec WatchTarget) {
		fd, err := unix.Open(dir, unix.O_EVTONLY|unix.O_CLOEXEC, 0)
		if err != nil || fd < 0 {
			return
		}
		_, kErr := unix.Kevent(w.kq, []unix.Kevent_t{{
			Ident:  uint64(fd),
			Filter: unix.EVFILT_VNODE,
			Flags:  unix.EV_ADD | unix.EV_ENABLE | unix.EV_CLEAR,
			Fflags: unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_ATTRIB | unix.NOTE_RENAME,
		}}, nil, nil)
		if kErr != nil {
			_ = unix.Close(fd)
			return
		}
		cp := spec
		cp.Dir = dir
		w.fdMeta[fd] = cp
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
	w.mu.Lock()
	for fd := range w.fdMeta {
		_ = unix.Close(fd)
	}
	w.fdMeta = nil
	w.mu.Unlock()
	_ = unix.Close(w.kq)
	_ = unix.Close(w.stopR)
	_ = unix.Close(w.stopW)
	w.debouncer.Close()
	return nil
}

func (w *FileWatcher) loop() {
	defer close(w.done)
	events := make([]unix.Kevent_t, 16)
	for {
		n, err := unix.Kevent(w.kq, nil, events, nil)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}
		for i := 0; i < n; i++ {
			ev := events[i]
			if int(ev.Ident) == w.stopR {
				return
			}
			w.mu.Lock()
			spec, ok := w.fdMeta[int(ev.Ident)]
			w.mu.Unlock()
			if ok {
				w.debouncer.Add(spec.Dir)
			}
		}
	}
}
