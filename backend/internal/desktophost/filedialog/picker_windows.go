//go:build windows

package filedialog

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"motehalo/backend/internal/core/i18n"
)

var (
	modOle32   = syscall.NewLazyDLL("ole32.dll")
	modShell32 = syscall.NewLazyDLL("shell32.dll")

	procCoInitializeEx              = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize              = modOle32.NewProc("CoUninitialize")
	procCoCreateInstance            = modOle32.NewProc("CoCreateInstance")
	procCoTaskMemAlloc              = modOle32.NewProc("CoTaskMemAlloc")
	procCoTaskMemFree               = modOle32.NewProc("CoTaskMemFree")
	procSHCreateItemFromParsingName = modShell32.NewProc("SHCreateItemFromParsingName")
)

const (
	coinitApartmentThreaded = 0x2
	coinitDisableOle1DDE    = 0x4
	clsctxInprocServer      = 0x1

	hrOK          uintptr = 0x00000000
	hrNotImpl     uintptr = 0x80004001
	hrNoInterface uintptr = 0x80004002
	hrCancelled   uintptr = 0x800704C7

	fdShow          = 3
	fdAdvise        = 7
	fdUnadvise      = 8
	fdSetOptions    = 9
	fdGetOptions    = 10
	fdSetFolder     = 12
	fdGetFolder     = 13
	fdSetFileName   = 15
	fdSetTitle      = 17
	fdGetResult     = 20
	fdClose         = 23
	fodGetSelected  = 28
	fdcAddPushBtn   = 5
	siGetDisplay    = 5
	siaGetCount     = 7
	siaGetItemAt    = 8

	fosForceFileSystem = 0x00000040
	fosPathMustExist   = 0x00000800
	fosFileMustExist   = 0x00001000

	sigdnFileSysPath = 0x80058000

	btnPickFolderID uint32 = 1001
)

var (
	clsidFileOpenDialog       = windows.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde, Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	iidIUnknown               = windows.GUID{Data1: 0x00000000, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIFileOpenDialog        = windows.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768, Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
	iidIFileDialogCustomize   = windows.GUID{Data1: 0xe6fdd21a, Data2: 0x163f, Data3: 0x4975, Data4: [8]byte{0x9c, 0x8c, 0xa6, 0x9f, 0x1b, 0xa3, 0x70, 0x34}}
	iidIFileDialogEvents      = windows.GUID{Data1: 0x973510db, Data2: 0x7d7f, Data3: 0x452b, Data4: [8]byte{0x89, 0x75, 0x74, 0xa8, 0x58, 0x28, 0xd3, 0x54}}
	iidIFileDialogControlEvts = windows.GUID{Data1: 0x36116642, Data2: 0xd713, Data3: 0x4b97, Data4: [8]byte{0x9b, 0x83, 0x74, 0x84, 0xa9, 0xd0, 0x04, 0x33}}
	iidIShellItem             = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
)

type nativeComObj struct {
	vtbl      uintptr
	sessionID uintptr
}

type nativeSinkBlock struct {
	eventsObj nativeComObj
	ctrlObj   nativeComObj
}

type pickerSession struct {
	id            uintptr
	dlg           uintptr
	blockAddr     uintptr
	eventsObjAddr uintptr
	ctrlObjAddr   uintptr
	refCount      atomic.Int32
	mu            sync.Mutex
	pickedFolder  string
}

var (
	vtblOnce          sync.Once
	eventsVtblAddr    uintptr
	ctrlVtblAddr      uintptr
	nextSessionID     atomic.Uintptr
	sessionsMu        sync.RWMutex
	activeSessions    = map[uintptr]*pickerSession{}
)

func initComVtables() {
	vtblOnce.Do(func() {
		qi := syscall.NewCallback(sinkQueryInterface)
		addRef := syscall.NewCallback(sinkAddRef)
		rel := syscall.NewCallback(sinkRelease)
		notImpl2 := syscall.NewCallback(sinkNotImpl2)
		notImpl3 := syscall.NewCallback(sinkNotImpl3)
		notImpl4 := syscall.NewCallback(sinkNotImpl4)
		onBtn := syscall.NewCallback(sinkOnButtonClicked)

		eventsSlots := []uintptr{
			qi, addRef, rel,
			notImpl2, // OnFileOk
			notImpl3, // OnFolderChanging
			notImpl2, // OnFolderChange
			notImpl2, // OnSelectionChange
			notImpl4, // OnShareViolation
			notImpl2, // OnTypeChange
			notImpl4, // OnOverwrite
		}
		ctrlSlots := []uintptr{
			qi, addRef, rel,
			notImpl4, // OnItemSelected
			onBtn,    // OnButtonClicked
			notImpl4, // OnCheckButtonToggled
			notImpl3, // OnControlActivating
		}
		eventsVtblAddr = allocVtbl(eventsSlots)
		ctrlVtblAddr = allocVtbl(ctrlSlots)
	})
}

func allocVtbl(slots []uintptr) uintptr {
	size := uintptr(len(slots)) * unsafe.Sizeof(uintptr(0))
	mem, _, _ := procCoTaskMemAlloc.Call(size)
	if mem == 0 {
		return 0
	}
	dst := unsafe.Slice((*uintptr)(nativePtr(mem)), len(slots))
	copy(dst, slots)
	return mem
}

func nativePtr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func comFailed(hr uintptr) bool {
	return int32(uint32(hr)) < 0
}

//go:uintptrescapes
func comCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(nativePtr(obj))
	fn := *(*uintptr)(unsafe.Add(nativePtr(vtbl), slot*int(unsafe.Sizeof(uintptr(0)))))
	var buf [12]uintptr
	buf[0] = obj
	n := copy(buf[1:], args)
	r, _, _ := syscall.SyscallN(fn, buf[:n+1]...)
	return r
}

func comRelease(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

func readShellItemPath(item uintptr) string {
	if item == 0 {
		return ""
	}
	var p uintptr
	if comFailed(comCall(item, siGetDisplay, sigdnFileSysPath, uintptr(unsafe.Pointer(&p)))) || p == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(p)
	return windows.UTF16PtrToString((*uint16)(nativePtr(p)))
}

func createPickerSession(dlg uintptr) (*pickerSession, error) {
	initComVtables()
	if eventsVtblAddr == 0 || ctrlVtblAddr == 0 {
		return nil, fmt.Errorf("%s", i18n.T("filedialog.initVtablesFailed"))
	}
	mem, _, _ := procCoTaskMemAlloc.Call(unsafe.Sizeof(nativeSinkBlock{}))
	if mem == 0 {
		return nil, fmt.Errorf("%s", i18n.T("filedialog.allocEventFailed"))
	}
	id := nextSessionID.Add(1)
	blk := (*nativeSinkBlock)(nativePtr(mem))
	blk.eventsObj = nativeComObj{vtbl: eventsVtblAddr, sessionID: id}
	blk.ctrlObj = nativeComObj{vtbl: ctrlVtblAddr, sessionID: id}

	sess := &pickerSession{
		id:            id,
		dlg:           dlg,
		blockAddr:     mem,
		eventsObjAddr: mem + unsafe.Offsetof(blk.eventsObj),
		ctrlObjAddr:   mem + unsafe.Offsetof(blk.ctrlObj),
	}
	sess.refCount.Store(1)

	sessionsMu.Lock()
	activeSessions[id] = sess
	sessionsMu.Unlock()
	return sess, nil
}

func lookupSessionByObj(this uintptr) *pickerSession {
	if this == 0 {
		return nil
	}
	obj := (*nativeComObj)(nativePtr(this))
	sessionsMu.RLock()
	sess := activeSessions[obj.sessionID]
	sessionsMu.RUnlock()
	return sess
}

func releasePickerSession(sess *pickerSession) uint32 {
	if sess == nil {
		return 0
	}
	next := sess.refCount.Add(-1)
	if next <= 0 {
		sessionsMu.Lock()
		delete(activeSessions, sess.id)
		sessionsMu.Unlock()
		if sess.blockAddr != 0 {
			_, _, _ = procCoTaskMemFree.Call(sess.blockAddr)
			sess.blockAddr = 0
		}
		return 0
	}
	return uint32(next)
}

func sinkQueryInterface(this, riidAddr, ppvAddr uintptr) uintptr {
	if ppvAddr == 0 {
		return hrNoInterface
	}
	ppv := (*uintptr)(nativePtr(ppvAddr))
	*ppv = 0
	sess := lookupSessionByObj(this)
	if sess == nil || riidAddr == 0 {
		return hrNoInterface
	}
	riid := *(*windows.GUID)(nativePtr(riidAddr))
	switch {
	case riid == iidIUnknown || riid == iidIFileDialogEvents:
		*ppv = sess.eventsObjAddr
		sess.refCount.Add(1)
		return hrOK
	case riid == iidIFileDialogControlEvts:
		*ppv = sess.ctrlObjAddr
		sess.refCount.Add(1)
		return hrOK
	default:
		return hrNoInterface
	}
}

func sinkAddRef(this uintptr) uintptr {
	sess := lookupSessionByObj(this)
	if sess == nil {
		return 0
	}
	return uintptr(sess.refCount.Add(1))
}

func sinkRelease(this uintptr) uintptr {
	return uintptr(releasePickerSession(lookupSessionByObj(this)))
}

func sinkNotImpl2(_, _ uintptr) uintptr       { return hrNotImpl }
func sinkNotImpl3(_, _, _ uintptr) uintptr    { return hrNotImpl }
func sinkNotImpl4(_, _, _, _ uintptr) uintptr { return hrNotImpl }

func sinkOnButtonClicked(this, _, ctlID uintptr) uintptr {
	if uint32(ctlID) != btnPickFolderID {
		return hrOK
	}
	sess := lookupSessionByObj(this)
	if sess == nil || sess.dlg == 0 {
		return hrOK
	}
	selected := readFirstSelectedItemPath(sess.dlg)
	current := readCurrentFolderPath(sess.dlg)
	chosen := resolvePickedFolderCandidate(selected, current, isExistingDirectory)
	if chosen != "" {
		sess.mu.Lock()
		sess.pickedFolder = chosen
		sess.mu.Unlock()
		comCall(sess.dlg, fdClose, hrCancelled)
	}
	return hrOK
}

func readFirstSelectedItemPath(dlg uintptr) string {
	var arr uintptr
	if comFailed(comCall(dlg, fodGetSelected, uintptr(unsafe.Pointer(&arr)))) || arr == 0 {
		return ""
	}
	defer comRelease(arr)
	var count uint32
	if comFailed(comCall(arr, siaGetCount, uintptr(unsafe.Pointer(&count)))) || count == 0 {
		return ""
	}
	var item uintptr
	if comFailed(comCall(arr, siaGetItemAt, 0, uintptr(unsafe.Pointer(&item)))) || item == 0 {
		return ""
	}
	defer comRelease(item)
	return readShellItemPath(item)
}

func readCurrentFolderPath(dlg uintptr) string {
	var item uintptr
	if comFailed(comCall(dlg, fdGetFolder, uintptr(unsafe.Pointer(&item)))) || item == 0 {
		return ""
	}
	defer comRelease(item)
	return readShellItemPath(item)
}

func isExistingDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

type preparedDialog struct {
	dlg     uintptr
	sess    *pickerSession
	cookie  uint32
	advised bool
}

func (p *preparedDialog) close() {
	if p == nil {
		return
	}
	if p.advised && p.dlg != 0 {
		comCall(p.dlg, fdUnadvise, uintptr(p.cookie))
		p.advised = false
	}
	if p.dlg != 0 {
		comRelease(p.dlg)
		p.dlg = 0
	}
	if p.sess != nil {
		releasePickerSession(p.sess)
		p.sess = nil
	}
}

func prepareFileOrFolderDialog(title, defaultDir string) (*preparedDialog, error) {
	var dlg uintptr
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidFileOpenDialog)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)),
		uintptr(unsafe.Pointer(&dlg)),
	)
	if comFailed(hr) || dlg == 0 {
		return nil, fmt.Errorf("%s", i18n.T("filedialog.createDialogFailed", uint32(hr)))
	}
	pd := &preparedDialog{dlg: dlg}

	configureDialogBasic(dlg, title, defaultDir)
	if err := attachPickFolderButton(pd); err != nil {
		pd.close()
		return nil, err
	}
	return pd, nil
}

func configureDialogBasic(dlg uintptr, title, defaultDir string) {
	var current uint32
	comCall(dlg, fdGetOptions, uintptr(unsafe.Pointer(&current)))
	opts := current | fosForceFileSystem | fosPathMustExist | fosFileMustExist
	comCall(dlg, fdSetOptions, uintptr(opts))

	if cleanTitle := strings.TrimSpace(title); cleanTitle != "" {
		if ptr, err := syscall.UTF16PtrFromString(cleanTitle); err == nil {
			comCall(dlg, fdSetTitle, uintptr(unsafe.Pointer(ptr)))
		}
	}

	dir, name := parseDefaultDialogPath(defaultDir, os.Stat)
	if dir != "" {
		if dirPtr, err := syscall.UTF16PtrFromString(dir); err == nil {
			var folder uintptr
			r, _, _ := procSHCreateItemFromParsingName.Call(
				uintptr(unsafe.Pointer(dirPtr)),
				0,
				uintptr(unsafe.Pointer(&iidIShellItem)),
				uintptr(unsafe.Pointer(&folder)),
			)
			if !comFailed(r) && folder != 0 {
				comCall(dlg, fdSetFolder, folder)
				comRelease(folder)
			}
		}
	}
	if name != "" {
		if namePtr, err := syscall.UTF16PtrFromString(name); err == nil {
			comCall(dlg, fdSetFileName, uintptr(unsafe.Pointer(namePtr)))
		}
	}
}

func attachPickFolderButton(pd *preparedDialog) error {
	var cust uintptr
	hr := comCall(pd.dlg, 0, uintptr(unsafe.Pointer(&iidIFileDialogCustomize)), uintptr(unsafe.Pointer(&cust)))
	if comFailed(hr) || cust == 0 {
		return fmt.Errorf("%s", i18n.T("filedialog.queryCustomizeFailed", uint32(hr)))
	}
	defer comRelease(cust)

	labelPtr, err := syscall.UTF16PtrFromString(i18n.T("filedialog.pickFolderBtn"))
	if err != nil {
		return err
	}
	if hr = comCall(cust, fdcAddPushBtn, uintptr(btnPickFolderID), uintptr(unsafe.Pointer(labelPtr))); comFailed(hr) {
		return fmt.Errorf("%s", i18n.T("filedialog.addPickFolderBtnFailed", uint32(hr)))
	}

	sess, err := createPickerSession(pd.dlg)
	if err != nil {
		return err
	}
	pd.sess = sess

	var cookie uint32
	if hr = comCall(pd.dlg, fdAdvise, sess.eventsObjAddr, uintptr(unsafe.Pointer(&cookie))); comFailed(hr) {
		return fmt.Errorf("%s", i18n.T("filedialog.adviseEventsFailed", uint32(hr)))
	}
	pd.cookie = cookie
	pd.advised = true
	return nil
}

// PickFileOrDirectory 在单个 Windows 原生文件对话窗中同时支持选择文件（点“打开”）或文件夹（点底部“选定文件夹”）。
func PickFileOrDirectory(ownerHWND uintptr, title, defaultDir string) (string, error) {
	type pickResult struct {
		path string
		err  error
	}
	ch := make(chan pickResult, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOle1DDE)
		if !comFailed(hr) {
			defer procCoUninitialize.Call()
		}
		path, err := showFileOrFolderDialogOnSTA(ownerHWND, title, defaultDir)
		ch <- pickResult{path: path, err: err}
	}()
	res := <-ch
	return res.path, res.err
}

func showFileOrFolderDialogOnSTA(ownerHWND uintptr, title, defaultDir string) (string, error) {
	pd, err := prepareFileOrFolderDialog(title, defaultDir)
	if err != nil {
		return "", err
	}
	defer pd.close()

	hr := comCall(pd.dlg, fdShow, ownerHWND)

	pd.sess.mu.Lock()
	folderPicked := pd.sess.pickedFolder
	pd.sess.mu.Unlock()
	if folderPicked != "" {
		return filepath.Clean(folderPicked), nil
	}
	if comFailed(hr) {
		return "", nil
	}

	var item uintptr
	if comFailed(comCall(pd.dlg, fdGetResult, uintptr(unsafe.Pointer(&item)))) || item == 0 {
		return "", nil
	}
	defer comRelease(item)
	picked := strings.TrimSpace(readShellItemPath(item))
	if picked == "" {
		return "", nil
	}
	return filepath.Clean(picked), nil
}
