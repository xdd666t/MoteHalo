package desktophost

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/app/desktopipc"
	"motehalo/backend/internal/core/foundation"
	corehttp "motehalo/backend/internal/core/http"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/desktophost/filedialog"
)

func init() {
	foundation.RegisterNativeDesktopBridge(&mygoDesktopBridge{})
}

type mygoDesktopBridge struct{}

func (b *mygoDesktopBridge) IsReady() bool {
	return mygo.App != nil && mygo.App.IsReady()
}

func activeWindow() *mygo.Window {
	if mygo.App == nil || !mygo.App.IsReady() {
		return nil
	}
	if w := mygo.FocusedWindow(); w != nil && !w.IsDestroyed() {
		return w
	}
	for _, w := range mygo.Windows() {
		if w != nil && !w.IsDestroyed() {
			return w
		}
	}
	return nil
}

func toFilters(filters []foundation.FileFilter) []mygo.FileFilter {
	if len(filters) == 0 {
		return nil
	}
	out := make([]mygo.FileFilter, 0, len(filters))
	for _, f := range filters {
		out = append(out, mygo.FileFilter{Name: f.Name, Extensions: f.Extensions})
	}
	return out
}

func (b *mygoDesktopBridge) PickDirectories(title, defaultDir string, multiple bool) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:            activeWindow(),
		Title:             title,
		DefaultPath:       defaultDir,
		Directory:         true,
		Multiple:          multiple,
		CreateDirectories: true,
	})
}

func (b *mygoDesktopBridge) PickFiles(title, defaultDir string, multiple bool, filters []foundation.FileFilter) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      activeWindow(),
		Title:       title,
		DefaultPath: defaultDir,
		Directory:   false,
		Multiple:    multiple,
		Filters:     toFilters(filters),
	})
}

func (b *mygoDesktopBridge) PickFileOrDirectory(title, defaultDir string) (string, error) {
	var ownerHWND uintptr
	if w := activeWindow(); w != nil {
		ownerHWND = w.NativeHandle()
	}
	if picked, err := filedialog.PickFileOrDirectory(ownerHWND, title, defaultDir); err == nil {
		return picked, nil
	}
	files, err := b.PickFiles(title, defaultDir, false, nil)
	if err != nil || len(files) == 0 {
		return "", err
	}
	return files[0], nil
}

func (b *mygoDesktopBridge) SaveFileDialog(title, defaultPath string, filters []foundation.FileFilter) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:            activeWindow(),
		Title:             title,
		DefaultPath:       defaultPath,
		Filters:           toFilters(filters),
		CreateDirectories: true,
	})
}

func (b *mygoDesktopBridge) OpenPath(path string) error {
	return mygo.Shell.OpenPath(path)
}

func (b *mygoDesktopBridge) ShowItemInFolder(path string) {
	mygo.Shell.ShowItemInFolder(path)
}

func (b *mygoDesktopBridge) OpenExternal(rawURL string) error {
	return mygo.Shell.OpenExternal(rawURL)
}

func (b *mygoDesktopBridge) WriteClipboardText(text string) {
	mygo.Clipboard.WriteText(text)
}

func (b *mygoDesktopBridge) ReadClipboardText() string {
	return mygo.Clipboard.ReadText()
}

func (b *mygoDesktopBridge) OpenAtLogin() bool {
	return mygo.App.OpenAtLogin()
}

func (b *mygoDesktopBridge) InspectOpenAtLogin() foundation.StartupStatus {
	return inspectOpenAtLoginNative()
}

func (b *mygoDesktopBridge) SetOpenAtLogin(enabled bool) error {
	return mygo.App.SetOpenAtLogin(enabled)
}

type BroadcastPayload struct {
	Topic     string         `json:"topic"`
	Payload   jsontext.Value `json:"payload"`
	Timestamp int64          `json:"timestamp"`
}

type MoteHaloIPCService struct {
	mu     sync.RWMutex
	server *desktopipc.Server
}

func (s *MoteHaloIPCService) setServer(srv *desktopipc.Server) {
	s.mu.Lock()
	s.server = srv
	s.mu.Unlock()
}

// Invoke 接收前端 window.mygo.call("MoteHalo.Invoke", method, params) 并派发至本地 RPC 调度器。
func (s *MoteHaloIPCService) Invoke(ctx context.Context, method string, params jsontext.Value) (jsontext.Value, error) {
	s.mu.RLock()
	srv := s.server
	s.mu.RUnlock()
	if srv == nil {
		return nil, fmt.Errorf("%s", i18n.T("desktophost.errors.ipcNotReady"))
	}
	trimmed := strings.TrimSpace(method)
	if trimmed == "" {
		return nil, fmt.Errorf("%s", i18n.T("desktophost.errors.ipcEmptyMethod"))
	}
	var rawParams json.RawMessage
	if len(params) > 0 {
		rawParams = json.RawMessage(params)
	}
	res, err := srv.Dispatch(ctx, trimmed, rawParams)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("desktophost.errors.ipcMarshalFailed"), trimmed, err)
	}
	return jsontext.Value(encoded), nil
}

var (
	bindOnce   sync.Once
	ipcService = &MoteHaloIPCService{}
	ipcEvent   *mygo.Event[BroadcastPayload]

	activeWinMu      sync.Mutex
	activeWinList    []*mygo.Window
	hasTrackedWinBit atomic.Bool
)

// registerActiveDesktopWindow 登记一个存活的 mygo WebView 窗口，用于在无任何窗口存活时彻底跳过每秒 JSON 序列化与广播。
func registerActiveDesktopWindow(win *mygo.Window) {
	if win == nil {
		return
	}
	activeWinMu.Lock()
	activeWinList = append(activeWinList, win)
	hasTrackedWinBit.Store(true)
	activeWinMu.Unlock()
}

func hasActiveDesktopWindow() bool {
	if !hasTrackedWinBit.Load() {
		return false
	}
	activeWinMu.Lock()
	defer activeWinMu.Unlock()
	kept := activeWinList[:0]
	for _, w := range activeWinList {
		if w != nil && !w.IsDestroyed() {
			kept = append(kept, w)
		}
	}
	activeWinList = kept
	alive := len(kept) > 0
	if !alive {
		hasTrackedWinBit.Store(false)
	}
	return alive
}

func HasEmbeddedIndex(staticFS fs.FS) bool {
	if staticFS == nil {
		return false
	}
	info, err := fs.Stat(staticFS, "index.html")
	return err == nil && !info.IsDir()
}

func BindMyGoIPC(server *desktopipc.Server, staticFS fs.FS) (embeddedReady bool, unsubscribe func()) {
	bindOnce.Do(func() {
		mygo.BindAs("MoteHalo", ipcService)
		ipcEvent = mygo.NewEvent[BroadcastPayload]("motehalo:event")
	})
	ipcService.setServer(server)

	if HasEmbeddedIndex(staticFS) {
		mygo.SetFrontend(staticFS)
		_ = mygo.Protocol.Handle("mygo", corehttp.WrapStaticFrontendCacheControl(mygo.FileServer(staticFS)))
		embeddedReady = true
	} else if mygo.IsDev() && strings.TrimSpace(os.Getenv("MYGO_DEV_URL")) != "" {
		embeddedReady = true
	}

	if server == nil {
		return embeddedReady, func() {}
	}
	evCh, unsub := server.Subscribe()
	go func() {
		for ev := range evCh {
			if !hasActiveDesktopWindow() {
				continue
			}
			raw, err := json.Marshal(ev.Payload)
			if err != nil {
				raw = []byte("null")
			}
			if ipcEvent != nil {
				_ = ipcEvent.Broadcast(BroadcastPayload{
					Topic:     ev.Topic,
					Payload:   jsontext.Value(raw),
					Timestamp: ev.Timestamp,
				})
			}
		}
	}()
	return embeddedReady, unsub
}
