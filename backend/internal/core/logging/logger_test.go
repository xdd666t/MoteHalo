package logging

import (
	"strings"
	"testing"
)

func TestRedactSecretsMasksTokensAndKeys(t *testing.T) {
	in := `Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload sk-ant-1234567890abcdef AIzaSyD1234567890abcd "password":"supersecret"`
	got := RedactSecrets(in)
	for _, leaked := range []string{"eyJhbGciOiJIUzI1NiJ9", "7890abcdef", "1234567890abcd", "supersecret"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("expected secret %q to be redacted, got %q", leaked, got)
		}
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] placeholder in %q", got)
	}
}

func TestLoggerRingBufferQueryAndClear(t *testing.T) {
	l := NewLogger(3)
	l.Info("auth", "first token=abcdef1234")
	l.Warn("sync", "second warning")
	l.Error("sync", "third error")
	l.Info("ui", "fourth info")

	all := l.Query("ALL", "", "", 10)
	if len(all) != 3 {
		t.Fatalf("expected ring buffer capacity 3, got %d", len(all))
	}
	if all[0].Message != "second warning" || all[2].Message != "fourth info" {
		t.Fatalf("unexpected ring buffer entries: %+v", all)
	}

	syncErrs := l.Query("ERROR", "sync", "third", 10)
	if len(syncErrs) != 1 || syncErrs[0].ID != 3 {
		t.Fatalf("unexpected filtered query result: %+v", syncErrs)
	}

	l.Clear()
	if remain := l.Query("", "", "", 10); len(remain) != 0 {
		t.Fatalf("expected 0 entries after Clear, got %d", len(remain))
	}
}
