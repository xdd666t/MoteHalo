package background

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/logging"
)

type stubTrayContrib struct {
	err error
}

func (s stubTrayContrib) TrayContribution() contract.TrayContribution {
	return contract.TrayContribution{}
}

func (s stubTrayContrib) HandleTrayAction(_ context.Context, actionID string) (bool, error) {
	if strings.HasPrefix(actionID, "ai:switch:") {
		return true, s.err
	}
	return false, nil
}

type recordingWindowHost struct {
	attached bool
	opened   int
}

func (w *recordingWindowHost) OpenWindow(string) error         { w.opened++; w.attached = true; return nil }
func (w *recordingWindowHost) MinimizeWindow() error           { return nil }
func (w *recordingWindowHost) MaximizeWindow() error           { return nil }
func (w *recordingWindowHost) CloseWindow() error              { w.attached = false; return nil }
func (w *recordingWindowHost) UnloadWindowToBackground() error { w.attached = false; return nil }
func (w *recordingWindowHost) IsWindowAttached() bool          { return w.attached }
func (w *recordingWindowHost) IsWindowMaximized() bool         { return false }

func TestDispatchTrayActionLogsAndNotifiesWithoutSwallowing(t *testing.T) {
	dir := t.TempDir()
	var (
		mu      sync.Mutex
		notifs  []struct{ title, body string; isErr bool }
		winHost = &recordingWindowHost{attached: false}
	)
	g, err := NewRuntimeGraph(Config{
		CustomDataRoot: dir,
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "tray-dispatch-token",
		RequireToken:   true,
		WindowHost:     winHost,
		OnDesktopNotify: func(title, body string, isError bool) {
			mu.Lock()
			notifs = append(notifs, struct{ title, body string; isErr bool }{title, body, isError})
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = g.Shutdown(ctx)
	}()

	// 1. 隐藏在托盘时失败：记录日志 + 走系统通知 + 严禁弹出主窗 + 脱敏密钥
	g.trayContributors = []contract.TrayContributor{stubTrayContrib{err: errors.New("Bearer secret-token-123456 failed")}}
	g.DispatchTrayAction(context.Background(), "ai:switch:nova:a1")
	if winHost.opened != 0 {
		t.Fatalf("tray failure must NOT force open main window, opened=%d", winHost.opened)
	}
	logs := g.Logger.Query("ERROR", "tray", "", 10)
	if len(logs) == 0 || strings.Contains(logs[0].Message, "secret-token-123456") || !strings.Contains(logs[0].Message, "[REDACTED]") {
		t.Fatalf("expected redacted ERROR tray log, got %+v", logs)
	}
	mu.Lock()
	if len(notifs) != 1 || !notifs[0].isErr || strings.Contains(notifs[0].body, "secret-token-123456") {
		mu.Unlock()
		t.Fatalf("expected 1 redacted error desktop notification, got %+v", notifs)
	}
	notifs = nil
	mu.Unlock()

	// 2. 隐藏在托盘时切号成功：记录 INFO + 走非错误系统通知
	g.trayContributors = []contract.TrayContributor{stubTrayContrib{err: nil}}
	g.DispatchTrayAction(context.Background(), "ai:switch:nova:a1")
	infoLogs := g.Logger.Query("INFO", "tray", "", 10)
	if len(infoLogs) == 0 {
		t.Fatalf("expected INFO log on tray switch success")
	}
	mu.Lock()
	if len(notifs) != 1 || notifs[0].isErr {
		mu.Unlock()
		t.Fatalf("expected 1 non-error success desktop notification, got %+v", notifs)
	}
	notifs = nil
	mu.Unlock()

	// 3. 窗口在线时失败：不发系统通知（走前端 host.toast 事件）
	winHost.attached = true
	g.Logger = logging.NewLogger(50)
	g.trayContributors = []contract.TrayContributor{stubTrayContrib{err: errors.New("client locked")}}
	g.DispatchTrayAction(context.Background(), "ai:switch:nova:a2")
	mu.Lock()
	defer mu.Unlock()
	if len(notifs) != 0 {
		t.Fatalf("expected no OS notification when main window is attached, got %+v", notifs)
	}
	if len(g.Logger.Query("ERROR", "tray", "client locked", 5)) == 0 {
		t.Fatalf("expected ERROR log when window is attached")
	}
}
