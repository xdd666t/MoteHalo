package appserver

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

func (m *Manager) downloadCodexArchiveWithResume(ctx context.Context, client *http.Client, job *cliInstallJob, downloadURL, destPath string) (string, bool) {
	var lastErr string
	for attempt := 1; attempt <= codexDownloadMaxRetries; attempt++ {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return i18n.T("codex.cliDownloadTimeout"), false
			}
			return "", true
		}
		var offset int64
		if st, err := os.Stat(destPath); err == nil && st.Size() > 0 {
			offset = st.Size()
		}
		errMsg, cancelled := m.downloadCodexChunk(ctx, client, job, downloadURL, destPath, offset)
		if (errMsg == "" && !cancelled) || cancelled {
			return errMsg, cancelled
		}
		lastErr = errMsg
		if attempt < codexDownloadMaxRetries && !waitCodexRetryDelay(ctx, time.Duration(attempt)*1500*time.Millisecond) {
			return "", true
		}
	}
	return spi.NonEmptyOr(lastErr, i18n.T("codex.cliDownloadFailed")), false
}

func waitCodexRetryDelay(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (m *Manager) downloadCodexChunk(ctx context.Context, client *http.Client, job *cliInstallJob, downloadURL, destPath string, offset int64) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err.Error(), false
	}
	req.Header.Set("User-Agent", "MoteHalo-Codex-Installer/1.0")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", true
		}
		return err.Error(), false
	}
	defer resp.Body.Close()

	f, received, total, errMsg := openCodexDownloadFile(destPath, offset, resp)
	if errMsg != "" {
		return errMsg, false
	}
	m.updateCLIInstallJob(job, func(s *proto.CodexCLIStatus) {
		s.InstallPhase, s.ReceivedBytes = "downloading", received
		if total > 0 {
			s.TotalBytes = total
		}
	})
	return m.streamCodexDownloadBody(ctx, resp.Body, f, job, received)
}

func openCodexDownloadFile(destPath string, offset int64, resp *http.Response) (*os.File, int64, int64, string) {
	switch {
	case offset > 0 && resp.StatusCode == http.StatusPartialContent:
		f, err := os.OpenFile(destPath, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, 0, 0, err.Error()
		}
		var total int64
		if resp.ContentLength > 0 {
			total = offset + resp.ContentLength
		}
		return f, offset, total, ""
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return nil, 0, 0, err.Error()
		}
		return f, 0, max(int64(0), resp.ContentLength), ""
	default:
		return nil, 0, 0, i18n.T("codex.cliDownloadHTTP", resp.StatusCode)
	}
}

type codexReadRes struct {
	n   int
	err error
}

func readCodexChunkIdle(ctx context.Context, body io.ReadCloser, buf []byte) (int, string, bool, error) {
	readCh := make(chan codexReadRes, 1)
	go func() {
		n, rErr := body.Read(buf)
		readCh <- codexReadRes{n: n, err: rErr}
	}()
	idleTimer := time.NewTimer(codexDownloadIdleTimeout)
	defer idleTimer.Stop()
	select {
	case <-ctx.Done():
		_ = body.Close()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return 0, i18n.T("codex.cliDownloadTotalTimeout"), false, nil
		}
		return 0, "", true, nil
	case <-idleTimer.C:
		_ = body.Close()
		return 0, i18n.T("codex.cliDownloadIdleTimeout"), false, nil
	case res := <-readCh:
		return res.n, "", false, res.err
	}
}

func (m *Manager) streamCodexDownloadBody(ctx context.Context, body io.ReadCloser, f *os.File, job *cliInstallJob, received int64) (string, bool) {
	buf := make([]byte, 64*1024)
	lastReported := received
	for {
		n, errMsg, cancelled, rErr := readCodexChunkIdle(ctx, body, buf)
		if errMsg != "" || cancelled {
			_ = f.Close()
			return errMsg, cancelled
		}
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				_ = f.Close()
				return wErr.Error(), false
			}
			received += int64(n)
			if received-lastReported >= codexProgressReportStep {
				lastReported = received
				cur := received
				m.updateCLIInstallJob(job, func(s *proto.CodexCLIStatus) { s.ReceivedBytes = cur })
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			_ = f.Close()
			return rErr.Error(), false
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err.Error(), false
	}
	if err := f.Close(); err != nil {
		return err.Error(), false
	}
	m.updateCLIInstallJob(job, func(s *proto.CodexCLIStatus) { s.ReceivedBytes = received })
	return "", false
}

func verifyCodexArchiveIntegrity(path, expectedSHA512Hex, expectedSHA1Hex string) error {
	if expectedSHA512Hex == "" && expectedSHA1Hex == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if expectedSHA512Hex != "" {
		h := sha512.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), expectedSHA512Hex) {
			return errors.New(i18n.T("codex.cliSHA512Mismatch"))
		}
		return nil
	}
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), expectedSHA1Hex) {
		return errors.New(i18n.T("codex.cliSHA1Mismatch"))
	}
	return nil
}

func isCodexArchiveBinaryName(entryName string) bool {
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(entryName, "\\", "/")))
	if runtime.GOOS == "windows" {
		return base == "codex.exe" || base == "codex-x86_64-pc-windows-msvc.exe" || base == "codex-aarch64-pc-windows-msvc.exe"
	}
	return base == "codex" || base == "codex-aarch64-apple-darwin" || base == "codex-x86_64-apple-darwin" ||
		base == "codex-x86_64-unknown-linux-musl" || base == "codex-aarch64-unknown-linux-musl"
}

func extractCodexFromTarGz(archivePath, destPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("codex.cliGunzipFailed"), err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("codex.cliReadTarFailed"), err)
		}
		cleaned := filepath.Clean(strings.ReplaceAll(hdr.Name, "\\", "/"))
		if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) || strings.Contains(cleaned, "../") {
			return errors.New(i18n.T("codex.cliArchivePathTraversal"))
		}
		if hdr.Typeflag != tar.TypeReg || !isCodexArchiveBinaryName(hdr.Name) {
			continue
		}
		return writeCodexExtractedFile(tr, destPath)
	}
	return errors.New(i18n.T("codex.cliBinaryMissingInArchive"))
}

func writeCodexExtractedFile(r io.Reader, destPath string) error {
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, r); err != nil {
		_ = out.Close()
		return err
	}
	if err = out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func atomicPublishCodexBinary(stagedPath, targetPath string) error {
	delay := 50 * time.Millisecond
	var lastErr error
	for attempt := 1; attempt <= codexPublishRenameAttempts; attempt++ {
		if hostenv.FileExistsRegular(targetPath) {
			_ = os.Remove(targetPath)
		}
		if err := os.Rename(stagedPath, targetPath); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if attempt < codexPublishRenameAttempts {
			time.Sleep(delay)
			delay = min(delay*2, 400*time.Millisecond)
		}
	}
	return lastErr
}
