package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFilterAndAppendEnvRemovesAndDeduplicates(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"HTTP_PROXY=http://old:7890",
		"http_proxy=http://old:7890",
		"HTTPS_PROXY=http://old:7890",
		"KEEP_ME=1",
	}
	got := filterAndAppendEnv(
		base,
		[]string{"HTTPS_PROXY"},
		[]string{"HTTP_PROXY=http://127.0.0.1:18080", "NEW_VAR=ok"},
	)
	joined := strings.Join(got, "\n")
	if strings.Contains(joined, "http://old:7890") {
		t.Fatalf("expected old proxy env stripped/deduped, got:\n%s", joined)
	}
	if strings.Contains(joined, "HTTPS_PROXY=") {
		t.Fatalf("expected HTTPS_PROXY removed, got:\n%s", joined)
	}
	if !strings.Contains(joined, "HTTP_PROXY=http://127.0.0.1:18080") || !strings.Contains(joined, "KEEP_ME=1") || !strings.Contains(joined, "NEW_VAR=ok") {
		t.Fatalf("expected overridden and preserved env entries, got:\n%s", joined)
	}
}

func TestFindPIDsByImageAndCmdlineMatchesSelfOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only cmdline query test")
	}
	selfPID := uint32(os.Getpid())
	// 当前 go test 二进制名称包含 .test.exe 且命令行包含测试标志
	pids := FindPIDsByImageAndCmdline(nil, "TestFindPIDsByImageAndCmdlineMatchesSelfOnWindows")
	found := false
	for _, p := range pids {
		if p == selfPID {
			found = true
			break
		}
	}
	if !found {
		// 若运行整个包测试，命令行可能不含具体测试名，改用 os.Args[0] 验证
		pids2 := FindPIDsByImageAndCmdline(nil, os.Args[0])
		for _, p := range pids2 {
			if p == selfPID {
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatalf("expected FindPIDsByImageAndCmdline to locate current test PID %d", selfPID)
	}
}

func TestRunCapturedHelperProcess(t *testing.T) {
	mode := os.Getenv("MOTEHALO_PROCESS_TEST_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "stall":
		fmt.Println(`{"type":"turn.started"}`)
		time.Sleep(5 * time.Second)
	case "heartbeat":
		for i := 0; i < 4; i++ {
			fmt.Printf("tick-%d\n", i)
			if i < 3 {
				time.Sleep(750 * time.Millisecond)
			}
		}
	}
	os.Exit(0)
}

func TestRunCapturedIdleTimeoutPreservesPartialOutputAndResetsOnActivity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// 1. 输出一条记录后静默挂起，应在 IdleTimeout 触发且保留已捕获的输出。
	res, err := RunCaptured(ctx, CaptureOptions{
		Name:        "idle-stall-test",
		Executable:  os.Args[0],
		Args:        []string{"-test.run=^TestRunCapturedHelperProcess$"},
		ExtraEnv:    []string{"MOTEHALO_PROCESS_TEST_HELPER=stall"},
		IdleTimeout: 1200 * time.Millisecond,
	})
	if !errors.Is(err, ErrIdleTimeout) {
		t.Fatalf("expected ErrIdleTimeout, got %v", err)
	}
	if !strings.Contains(string(res.Stdout), `"turn.started"`) {
		t.Fatalf("expected partial stdout preserved on idle timeout, got %q", string(res.Stdout))
	}

	// 2. 周期性持续输出时每次收到数据都会重置 IdleTimeout，总耗时 ~2.25s > 1.5s 仍可正常完成。
	hbRes, hbErr := RunCaptured(ctx, CaptureOptions{
		Name:        "idle-heartbeat-test",
		Executable:  os.Args[0],
		Args:        []string{"-test.run=^TestRunCapturedHelperProcess$"},
		ExtraEnv:    []string{"MOTEHALO_PROCESS_TEST_HELPER=heartbeat"},
		IdleTimeout: 1500 * time.Millisecond,
	})
	if hbErr != nil || hbRes.ExitCode != 0 {
		t.Fatalf("expected heartbeat process to succeed, exit=%d err=%v stderr=%q", hbRes.ExitCode, hbErr, string(hbRes.Stderr))
	}
	if !strings.Contains(string(hbRes.Stdout), "tick-3") {
		t.Fatalf("expected full heartbeat output, got %q", string(hbRes.Stdout))
	}
}
