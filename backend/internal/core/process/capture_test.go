package process

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestHelperProcessKeepStdinOpen(t *testing.T) {
	if os.Getenv("MOTEHALO_TEST_ACP_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.Contains(line, `"id":1`):
			fmt.Println(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`)
		case strings.Contains(line, `"id":2`):
			time.Sleep(40 * time.Millisecond)
			fmt.Println(`{"jsonrpc":"2.0","id":2,"result":{"tier":"PRO"}}`)
		}
	}
	os.Exit(0)
}

func TestRunCapturedKeepStdinOpenAndStopWhenStdout(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	res, err := RunCaptured(ctx, CaptureOptions{
		Name:          "acp-helper",
		Executable:    exe,
		Args:          []string{"-test.run=^TestHelperProcessKeepStdinOpen$"},
		ExtraEnv:      []string{"MOTEHALO_TEST_ACP_HELPER=1"},
		Stdin:         []byte("{\"id\":1}\n{\"id\":2}\n"),
		KeepStdinOpen: true,
		StopWhenStdout: func(stdout []byte) bool {
			return bytes.Contains(stdout, []byte(`"id":2`)) && bytes.HasSuffix(stdout, []byte("\n"))
		},
	})
	if err != nil {
		t.Fatalf("RunCaptured failed: %v (stderr=%s)", err, string(res.Stderr))
	}
	if res.ExitCode != 0 || !bytes.Contains(res.Stdout, []byte(`"tier":"PRO"`)) {
		t.Fatalf("unexpected capture result: exit=%d stdout=%q", res.ExitCode, string(res.Stdout))
	}
}
