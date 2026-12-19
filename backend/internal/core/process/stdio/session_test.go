package stdio

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestHelperStdioEchoProcess(t *testing.T) {
	if os.Getenv("MOTEHALO_TEST_STDIO_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := sc.Text()
		if strings.Contains(line, `"id":1`) {
			fmt.Println(`{"id":1,"ok":true}`)
		} else if strings.Contains(line, `"id":2`) {
			fmt.Println(`{"id":2,"tier":"PRO"}`)
		}
	}
	os.Exit(0)
}

func TestStartStdioSessionBidirectionalRPCAndGracefulClose(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	sess, err := Start(Options{
		Name:       "stdio-rpc-helper",
		Executable: exe,
		Args:       []string{"-test.run=^TestHelperStdioEchoProcess$"},
		ExtraEnv:   []string{"MOTEHALO_TEST_STDIO_HELPER=1"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = sess.Close(time.Second) }()

	if err := sess.WriteLine([]byte(`{"id":1}`)); err != nil {
		t.Fatalf("WriteLine 1: %v", err)
	}
	select {
	case line := <-sess.Stdout():
		if !strings.Contains(line, `"ok":true`) {
			t.Fatalf("unexpected first line: %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timeout waiting first line")
	}

	if err := sess.WriteLine([]byte(`{"id":2}`)); err != nil {
		t.Fatalf("WriteLine 2: %v", err)
	}
	select {
	case line := <-sess.Stdout():
		if !strings.Contains(line, `"tier":"PRO"`) {
			t.Fatalf("unexpected second line: %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timeout waiting second line")
	}

	if err := sess.Close(2 * time.Second); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	code, _ := sess.ExitStatus()
	if code != 0 {
		t.Fatalf("expected clean exit 0, got %d", code)
	}
}
