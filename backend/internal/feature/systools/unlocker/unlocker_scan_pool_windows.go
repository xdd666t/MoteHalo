//go:build windows

package unlocker

import (
	"context"
	"encoding/binary"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type ntPIDJob struct {
	pid     int
	handles []systemHandleTableEntryEx
}

type ntWorkerOutput struct {
	hits          map[int][]LockedHandleInfo
	protectedPIDs []int
}

func scanNTHandlesParallel(
	ctx context.Context,
	byPID map[int][]systemHandleTableEntryEx,
	target string,
	isDir bool,
	elevated bool,
	procMap map[int]*LockingProcessInfo,
) {
	if len(byPID) == 0 {
		return
	}
	workers := min(max(2, runtime.NumCPU()), 8)
	if len(byPID) < workers {
		workers = len(byPID)
	}

	jobs := make(chan ntPIDJob, len(byPID))
	for pid, handles := range byPID {
		jobs <- ntPIDJob{pid: pid, handles: handles}
	}
	close(jobs)

	outputs := make([]ntWorkerOutput, workers)
	curProc := windows.CurrentProcess()
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(idx int) {
			defer wg.Done()
			outputs[idx] = runNTHandleScanWorker(ctx, jobs, curProc, target, isDir, elevated)
		}(w)
	}
	wg.Wait()
	mergeNTHandleScanOutputs(outputs, procMap)
}

func runNTHandleScanWorker(
	ctx context.Context,
	jobs <-chan ntPIDJob,
	curProc windows.Handle,
	target string,
	isDir, elevated bool,
) ntWorkerOutput {
	localHits := make(map[int][]LockedHandleInfo)
	var localProtected []int
	var pathBuf [512]uint16
	for job := range jobs {
		if ctx.Err() != nil {
			break
		}
		hits, protected := scanSinglePIDHandles(curProc, job, target, isDir, elevated, pathBuf[:])
		if protected {
			localProtected = append(localProtected, job.pid)
			continue
		}
		if len(hits) > 0 {
			localHits[job.pid] = append(localHits[job.pid], hits...)
		}
	}
	return ntWorkerOutput{hits: localHits, protectedPIDs: localProtected}
}

func scanSinglePIDHandles(
	curProc windows.Handle,
	job ntPIDJob,
	target string,
	isDir, elevated bool,
	pathBuf []uint16,
) ([]LockedHandleInfo, bool) {
	hProc, openErr := windows.OpenProcess(windows.PROCESS_DUP_HANDLE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(job.pid))
	if openErr != nil {
		return nil, !elevated
	}
	defer windows.CloseHandle(hProc)

	objPathCache := make(map[uintptr]string, 32)
	var hits []LockedHandleInfo
	for _, h := range job.handles {
		resolved := resolveNTHandlePath(hProc, curProc, h, objPathCache, pathBuf)
		if resolved != "" && matchesLockTarget(resolved, target, isDir) {
			hits = append(hits, LockedHandleInfo{
				HandleValue:      uint64(h.HandleValue),
				ObjectPath:       resolved,
				AccessMask:       h.GrantedAccess,
				CanCloseDirectly: true,
			})
		}
	}
	return hits, false
}

func resolveNTHandlePath(
	hProc, curProc windows.Handle,
	h systemHandleTableEntryEx,
	objPathCache map[uintptr]string,
	pathBuf []uint16,
) string {
	if h.Object != 0 {
		if resolved, seen := objPathCache[h.Object]; seen {
			return resolved
		}
	}
	var dup windows.Handle
	if windows.DuplicateHandle(hProc, windows.Handle(h.HandleValue), curProc, &dup, 0, false, windows.DUPLICATE_SAME_ACCESS) != nil {
		return ""
	}
	defer windows.CloseHandle(dup)

	ft, _, _ := procGetFileType.Call(uintptr(dup))
	if ft != fileTypeDisk {
		if h.Object != 0 {
			objPathCache[h.Object] = ""
		}
		return ""
	}
	resolved := getFinalPathByHandleBuf(dup, pathBuf)
	if h.Object != 0 {
		objPathCache[h.Object] = resolved
	}
	return resolved
}

func mergeNTHandleScanOutputs(outputs []ntWorkerOutput, procMap map[int]*LockingProcessInfo) {
	for _, out := range outputs {
		for _, pid := range out.protectedPIDs {
			if existing, ok := procMap[pid]; ok {
				existing.RequiresAdmin = true
				existing.CanUnlockWithoutAdmin = false
			}
		}
		for pid, handles := range out.hits {
			entry := getOrCreateLockProc(procMap, pid)
			if entry.Source == "rm" {
				entry.Source = "nt+rm"
			} else if entry.Source == "" {
				entry.Source = "nt"
			}
			entry.Handles = append(entry.Handles, handles...)
		}
	}
}

type ntIOStatusBlock struct {
	Status      uintptr
	Information uintptr
}

// queryFileLockingPIDsNative 对单文件调用 NtQueryInformationFile(FileProcessIdsUsingFileInformation=47)，
// 直接向内核询问占用该文件的精确 PID 集合，免除无占用或少占用时扫描全机 4 万个句柄。
func queryFileLockingPIDsNative(absPath string) (map[int]struct{}, bool) {
	if procNtQueryInformationFile.Find() != nil {
		return nil, false
	}
	p16, err := syscall.UTF16PtrFromString(absPath)
	if err != nil {
		return nil, false
	}
	const fileReadAttributes = 0x0080
	h, err := syscall.CreateFile(
		p16,
		fileReadAttributes,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return nil, false
	}
	defer syscall.CloseHandle(h)

	const fileProcessIDsUsingFileInfo = 47
	buf := make([]byte, 4096)
	var iosb ntIOStatusBlock
	for attempt := 0; attempt < 3; attempt++ {
		st, _, _ := procNtQueryInformationFile.Call(
			uintptr(h),
			uintptr(unsafe.Pointer(&iosb)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			fileProcessIDsUsingFileInfo,
		)
		if uint32(st) == statusInfoLengthMismatch {
			buf = make([]byte, len(buf)*2)
			continue
		}
		if st != 0 {
			return nil, false
		}
		if len(buf) < 8 {
			return nil, false
		}
		count := int(binary.LittleEndian.Uint32(buf[0:4]))
		ptrSize := int(unsafe.Sizeof(uintptr(0)))
		out := make(map[int]struct{}, count)
		selfPID := os.Getpid()
		for i := 0; i < count; i++ {
			off := ptrSize + i*ptrSize
			if off+ptrSize > len(buf) {
				break
			}
			var pid int
			if ptrSize == 8 {
				pid = int(binary.LittleEndian.Uint64(buf[off : off+8]))
			} else {
				pid = int(binary.LittleEndian.Uint32(buf[off : off+4]))
			}
			if pid > 4 && pid != selfPID {
				out[pid] = struct{}{}
			}
		}
		return out, true
	}
	return nil, false
}

func runDualEngineScan(ctx context.Context, absPath, canonicalTarget string, isDir, elevated bool) map[int]*LockingProcessInfo {
	var rmHits []LockingProcessInfo
	ntMap := make(map[int]*LockingProcessInfo)
	selfPID := os.Getpid()

	if !isDir {
		// 单文件快速通道：并行运行 Restart Manager + 内核定向 PID 查询，再仅针对命中 PID 提取精确句柄号
		var ntPIDs map[int]struct{}
		var ntPIDOK bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			rmHits = scanWithRestartManager(absPath, false)
		}()
		go func() {
			defer wg.Done()
			ntPIDs, ntPIDOK = queryFileLockingPIDsNative(absPath)
		}()
		wg.Wait()

		if ntPIDOK {
			targetPIDs := make(map[int]struct{}, len(ntPIDs)+len(rmHits))
			for pid := range ntPIDs {
				targetPIDs[pid] = struct{}{}
			}
			for _, h := range rmHits {
				if h.PID > 4 && h.PID != selfPID {
					targetPIDs[h.PID] = struct{}{}
				}
			}
			if len(targetPIDs) > 0 {
				scanWithNTHandles(ctx, canonicalTarget, false, elevated, ntMap, targetPIDs)
			}
		} else {
			scanWithNTHandles(ctx, canonicalTarget, false, elevated, ntMap, nil)
		}
	} else {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			rmHits = scanWithRestartManager(absPath, true)
		}()
		go func() {
			defer wg.Done()
			scanWithNTHandles(ctx, canonicalTarget, true, elevated, ntMap, nil)
		}()
		wg.Wait()
	}

	procMap := make(map[int]*LockingProcessInfo, len(rmHits)+len(ntMap))
	for _, h := range rmHits {
		if h.PID <= 0 || h.PID == selfPID {
			continue
		}
		entry := getOrCreateLockProc(procMap, h.PID)
		if entry.DisplayName == "" {
			entry.DisplayName = h.DisplayName
		}
		if entry.Name == "" {
			entry.Name = h.Name
		}
		if entry.AppType == "" || entry.AppType == "application" {
			entry.AppType = h.AppType
		}
		entry.Source = "rm"
	}
	for pid, ntEntry := range ntMap {
		entry := getOrCreateLockProc(procMap, pid)
		if entry.Source == "rm" {
			entry.Source = "nt+rm"
		} else {
			entry.Source = ntEntry.Source
		}
		entry.Handles = append(entry.Handles, ntEntry.Handles...)
		if ntEntry.RequiresAdmin {
			entry.RequiresAdmin = true
			entry.CanUnlockWithoutAdmin = false
		}
	}
	return procMap
}
