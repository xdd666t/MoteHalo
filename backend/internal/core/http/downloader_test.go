package netutil

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadFileSHA256AndZipSlipGuard(t *testing.T) {
	payload := []byte("motehalo-engine-binary-content")
	sumBytes := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(sumBytes[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	client := NewClient(0)
	defer client.CloseIdleConnections()

	dir := t.TempDir()
	dest := filepath.Join(dir, "tool.bin")
	gotHash, err := client.DownloadFile(context.Background(), DownloadOptions{
		URLs:           []string{srv.URL},
		DestPath:       dest,
		ExpectedSHA256: wantHash,
	})
	if err != nil || gotHash != wantHash {
		t.Fatalf("expected clean verified download, got hash=%q err=%v", gotHash, err)
	}

	if _, badErr := client.DownloadFile(context.Background(), DownloadOptions{
		URLs:           []string{srv.URL},
		DestPath:       filepath.Join(dir, "bad.bin"),
		ExpectedSHA256: "0000000000000000000000000000000000000000000000000000000000000000",
	}); badErr == nil {
		t.Fatal("expected SHA-256 mismatch error")
	}

	// Verify Zip-Slip rejection
	evilZip := filepath.Join(dir, "evil.zip")
	f, err := os.Create(evilZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("pwn"))
	_ = zw.Close()
	_ = f.Close()

	if extractErr := SafeExtractZip(evilZip, filepath.Join(dir, "out")); extractErr == nil {
		t.Fatal("expected Zip-Slip traversal to be rejected")
	}
}

func TestDownloadFileRejectsHTMLAndFallsBack(t *testing.T) {
	payload := []byte("real-binary-bytes")
	sumBytes := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(sumBytes[:])

	badMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body>Proxy Error</body></html>"))
	}))
	defer badMirror.Close()

	goodOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(payload)
	}))
	defer goodOrigin.Close()

	client := NewClient(0)
	defer client.CloseIdleConnections()

	dir := t.TempDir()
	dest := filepath.Join(dir, "tool.exe")
	gotHash, err := client.DownloadFile(context.Background(), DownloadOptions{
		URLs:     []string{badMirror.URL, goodOrigin.URL},
		DestPath: dest,
	})
	if err != nil {
		t.Fatalf("expected fallback to origin after HTML mirror page, got err: %v", err)
	}
	if gotHash != wantHash {
		t.Fatalf("hash mismatch: got %s want %s", gotHash, wantHash)
	}

	// Only HTML source should fail
	if _, err = client.DownloadFile(context.Background(), DownloadOptions{
		URLs:     []string{badMirror.URL},
		DestPath: filepath.Join(dir, "only-html.exe"),
	}); err == nil {
		t.Fatal("expected HTML response to be rejected for binary download")
	}
}

func TestSafeJoinDestGuardsCrossPlatformTraversal(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		entry   string
		wantErr bool
	}{
		{"bin/tool.exe", false},
		{"..hidden-leading-dots.txt", false},
		{"../escape.txt", true},
		{`..\escape.txt`, true},
		{`sub\..\..\escape.txt`, true},
		{"/etc/passwd", true},
		{"", true},
	}
	for _, tc := range cases {
		_, err := safeJoinDest(root, tc.entry)
		if (err != nil) != tc.wantErr {
			t.Errorf("safeJoinDest(%q): err=%v wantErr=%v", tc.entry, err, tc.wantErr)
		}
	}
}
