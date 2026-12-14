package desktophost

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestShouldStartSilently(t *testing.T) {
	cases := []struct {
		name                 string
		flagSilent           bool
		noWindow             bool
		openedAtLogin        bool
		startMinimizedToTray bool
		args                 []string
		want                 bool
	}{
		{name: "manual launch shows window", startMinimizedToTray: true, want: false},
		{name: "explicit silent flag always silent", flagSilent: true, startMinimizedToTray: false, want: true},
		{name: "no-window always silent", noWindow: true, startMinimizedToTray: false, want: true},
		{name: "cli startup arg always silent", args: []string{"--startup"}, startMinimizedToTray: false, want: true},
		{name: "opened at login silent by default", openedAtLogin: true, startMinimizedToTray: true, want: true},
		{name: "opened at login shows window when disabled", openedAtLogin: true, startMinimizedToTray: false, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ShouldStartSilently(tc.flagSilent, tc.noWindow, tc.openedAtLogin, tc.startMinimizedToTray, tc.args)
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTrayControllerCloseStopsRetryCleanly(t *testing.T) {
	ctrl := NewTrayController(nil, TrayCallbacks{})
	ctrl.StartAttachRetry(func() (*mygo.Tray, error) {
		return nil, nil
	}, []time.Duration{5 * time.Second})
	// Close 应立即终止后台等待协程，不泄漏、不竞态
	start := time.Now()
	ctrl.Close()
	ctrl.Close()
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("expected Close to cancel 5s retry promptly, took %v", elapsed)
	}
}

func TestExitCoordinatorClosesTrayBeforeBackendShutdownAndIsIdempotent(t *testing.T) {
	var events []string
	coord := NewExitCoordinator(ExitHooks{
		CloseTray:      func() { events = append(events, "tray") },
		CloseTaskbar:   func() { events = append(events, "taskbar") },
		CloseWindows:   func() { events = append(events, "windows") },
		UnsubscribeIPC: func() { events = append(events, "unsub") },
		ShutdownBackend: func(ctx context.Context) {
			if _, ok := ctx.Deadline(); !ok {
				t.Errorf("expected bounded shutdown context with deadline")
			}
			events = append(events, "backend")
		},
		QuitLoop: func() { events = append(events, "quit") },
	})

	coord.BeginExit(500 * time.Millisecond)
	coord.BeginExit(500 * time.Millisecond)
	coord.OnWillQuit(500 * time.Millisecond)

	want := []string{"tray", "taskbar", "windows", "unsub", "backend", "quit"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("unexpected exit order: got %v, want %v", events, want)
	}
}

func TestExitCoordinatorOnWillQuitDirectPath(t *testing.T) {
	var events []string
	coord := NewExitCoordinator(ExitHooks{
		CloseTray:       func() { events = append(events, "tray") },
		CloseTaskbar:    func() { events = append(events, "taskbar") },
		CloseWindows:    func() { events = append(events, "windows") },
		UnsubscribeIPC:  func() { events = append(events, "unsub") },
		ShutdownBackend: func(context.Context) { events = append(events, "backend") },
		QuitLoop:        func() { events = append(events, "quit") },
	})

	coord.OnWillQuit(500 * time.Millisecond)
	coord.OnWillQuit(500 * time.Millisecond)

	want := []string{"tray", "taskbar", "windows", "unsub", "backend"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("unexpected OnWillQuit order: got %v, want %v", events, want)
	}
}
