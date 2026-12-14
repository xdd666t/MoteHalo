//go:build windows

package fswatch

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type winDirWatch struct {
	target    WatchTarget
	dirHandle windows.Handle
	stopEvent windows.Handle
	done      chan struct{}
}

// FileWatcher 基于 Win32 ReadDirectoryChangesW + Overlapped I/O 的零依赖内核文件监听器（空闲 0% CPU）。
type FileWatcher struct {
	debouncer *watchDebouncer

	mu      sync.Mutex
	closed  bool
	watches map[string]*winDirWatch
}

func NewFileWatcher(debounce time.Duration, onBatch func(paths []string)) (*FileWatcher, error) {
	return &FileWatcher{
		debouncer: newWatchDebouncer(debounce, onBatch),
		watches:   make(map[string]*winDirWatch),
	}, nil
}

func (w *FileWatcher) Active() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.closed && len(w.watches) > 0
}

func (w *FileWatcher) SetTargets(targets []WatchTarget) error {
	if w == nil {
		return nil
	}
	norm := normalizeWatchTargets(targets)
	want := make(map[string]WatchTarget, len(norm))
	for _, t := range norm {
		want[watchTargetKey(t)] = t
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	var toStop []*winDirWatch
	for k, existing := range w.watches {
		if _, keep := want[k]; !keep {
			toStop = append(toStop, existing)
			delete(w.watches, k)
		}
	}
	var toStart []WatchTarget
	for k, t := range want {
		if _, exists := w.watches[k]; !exists {
			toStart = append(toStart, t)
		}
	}
	w.mu.Unlock()

	for _, dw := range toStop {
		dw.stop()
	}

	for _, t := range toStart {
		st, err := os.Stat(t.Dir)
		if err != nil || !st.IsDir() {
			continue
		}
		dw, err := startWinDirWatch(t, w.debouncer)
		if err != nil {
			continue
		}
		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			dw.stop()
			return nil
		}
		w.watches[watchTargetKey(t)] = dw
		w.mu.Unlock()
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
	all := make([]*winDirWatch, 0, len(w.watches))
	for _, dw := range w.watches {
		all = append(all, dw)
	}
	w.watches = nil
	w.mu.Unlock()

	for _, dw := range all {
		dw.stop()
	}
	w.debouncer.Close()
	return nil
}

func watchTargetKey(t WatchTarget) string {
	rec := "0"
	if t.Recursive {
		rec = "1"
	}
	return filepath.Clean(t.Dir) + "|" + rec + "|" + joinSuffixes(t.Suffixes)
}

func joinSuffixes(s []string) string {
	if len(s) == 0 {
		return "*"
	}
	out := ""
	for i, item := range s {
		if i > 0 {
			out += ","
		}
		out += item
	}
	return out
}

func startWinDirWatch(target WatchTarget, debouncer *watchDebouncer) (*winDirWatch, error) {
	dirPtr, err := windows.UTF16PtrFromString(target.Dir)
	if err != nil {
		return nil, err
	}
	dirHandle, err := windows.CreateFile(
		dirPtr,
		windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		return nil, err
	}
	stopEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(dirHandle)
		return nil, err
	}
	dw := &winDirWatch{
		target:    target,
		dirHandle: dirHandle,
		stopEvent: stopEvent,
		done:      make(chan struct{}),
	}
	armed := make(chan struct{})
	go dw.loop(debouncer, armed)
	<-armed
	return dw, nil
}

func (dw *winDirWatch) stop() {
	if dw == nil {
		return
	}
	_ = windows.SetEvent(dw.stopEvent)
	_ = windows.CancelIoEx(dw.dirHandle, nil)
	<-dw.done
	_ = windows.CloseHandle(dw.dirHandle)
	_ = windows.CloseHandle(dw.stopEvent)
}

func (dw *winDirWatch) loop(debouncer *watchDebouncer, armed chan struct{}) {
	defer close(dw.done)
	armedClosed := false
	signalArmed := func() {
		if !armedClosed {
			armedClosed = true
			close(armed)
		}
	}
	defer signalArmed()

	ioEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(ioEvent) }()

	const filter = windows.FILE_NOTIFY_CHANGE_LAST_WRITE |
		windows.FILE_NOTIFY_CHANGE_SIZE |
		windows.FILE_NOTIFY_CHANGE_FILE_NAME
	buf := make([]byte, 32*1024)
	handles := []windows.Handle{dw.stopEvent, ioEvent}

	for {
		_ = windows.ResetEvent(ioEvent)
		var ov windows.Overlapped
		ov.HEvent = ioEvent
		err := windows.ReadDirectoryChanges(
			dw.dirHandle,
			&buf[0],
			uint32(len(buf)),
			dw.target.Recursive,
			filter,
			nil,
			&ov,
			0,
		)
		if err != nil && err != syscall.ERROR_IO_PENDING {
			return
		}
		signalArmed()
		waitRes, wErr := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
		if wErr != nil || waitRes == windows.WAIT_OBJECT_0 {
			_ = windows.CancelIoEx(dw.dirHandle, &ov)
			return
		}
		var n uint32
		if gErr := windows.GetOverlappedResult(dw.dirHandle, &ov, &n, false); gErr != nil {
			if gErr == windows.ERROR_OPERATION_ABORTED {
				return
			}
			continue
		}
		if n == 0 {
			continue
		}
		parseWinNotifyBuffer(buf[:n], dw.target, debouncer)
	}
}

func parseWinNotifyBuffer(raw []byte, target WatchTarget, debouncer *watchDebouncer) {
	offset := uint32(0)
	maxLen := uint32(len(raw))
	const headerSize = uint32(unsafe.Offsetof(windows.FileNotifyInformation{}.FileName))
	for offset+headerSize <= maxLen {
		info := (*windows.FileNotifyInformation)(unsafe.Pointer(&raw[offset]))
		nameBytes := info.FileNameLength
		if nameBytes > 0 && offset+headerSize+nameBytes <= maxLen {
			u16Count := nameBytes / 2
			u16Slice := unsafe.Slice(&info.FileName, u16Count)
			relName := syscall.UTF16ToString(u16Slice)
			if relName != "" && matchesWatchSuffix(relName, target.Suffixes) {
				debouncer.Add(filepath.Join(target.Dir, relName))
			}
		}
		if info.NextEntryOffset == 0 {
			break
		}
		next := offset + info.NextEntryOffset
		if next <= offset || next >= maxLen {
			break
		}
		offset = next
	}
}
