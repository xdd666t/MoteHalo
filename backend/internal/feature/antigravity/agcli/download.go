package agcli

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/antigravity/proto"
)

func (m *Manager) downloadAgyPayloadWithResume(ctx context.Context, client *http.Client, jobID, downloadURL, destPath string) (string, string) {
	var lastErr string
	for attempt := 1; attempt <= agyDownloadMaxRetries; attempt++ {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "ANTIGRAVITY_CLI_INSTALL_TIMEOUT", i18n.T("antigravity.downloadTimeout")
			}
			return "ANTIGRAVITY_CLI_INSTALL_CANCELLED", i18n.T("antigravity.installCancelled")
		}
		var offset int64
		if st, err := os.Stat(destPath); err == nil && st.Size() > 0 {
			offset = st.Size()
		}
		errCode, errMsg := m.downloadAgyChunkAttempt(ctx, client, jobID, downloadURL, destPath, offset)
		if errCode == "" || errCode == "ANTIGRAVITY_CLI_INSTALL_CANCELLED" || errCode == "ANTIGRAVITY_CLI_UNTRUSTED_DOWNLOAD_HOST" {
			return errCode, errMsg
		}
		lastErr = errMsg
		if attempt < agyDownloadMaxRetries && !waitDownloadRetryDelay(ctx, time.Duration(attempt)*1500*time.Millisecond) {
			return "ANTIGRAVITY_CLI_INSTALL_CANCELLED", i18n.T("antigravity.installCancelled")
		}
	}
	return "ANTIGRAVITY_CLI_DOWNLOAD_FAILED", spi.NonEmptyOr(lastErr, i18n.T("antigravity.downloadFailedFallback"))
}

func waitDownloadRetryDelay(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (m *Manager) downloadAgyChunkAttempt(ctx context.Context, client *http.Client, jobID, downloadURL, destPath string, offset int64) (string, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return "ANTIGRAVITY_CLI_DOWNLOAD_FAILED", err.Error()
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "ANTIGRAVITY_CLI_INSTALL_CANCELLED", i18n.T("antigravity.installCancelled")
		}
		return "ANTIGRAVITY_CLI_DOWNLOAD_FAILED", err.Error()
	}
	defer resp.Body.Close()

	f, received, total, errCode, errMsg := openDownloadTargetFile(destPath, offset, resp)
	if errCode != "" {
		return errCode, errMsg
	}
	m.updateInstallJob(jobID, func(s *proto.AgyCLIInstallStatus) {
		s.Phase, s.ReceivedBytes = "downloading", received
		if total > 0 {
			s.TotalBytes = total
		}
	})
	return m.streamDownloadToFile(ctx, resp.Body, f, jobID, received)
}

func openDownloadTargetFile(destPath string, offset int64, resp *http.Response) (f *os.File, received, total int64, errCode, errMsg string) {
	switch {
	case offset > 0 && resp.StatusCode == http.StatusPartialContent:
		file, err := os.OpenFile(destPath, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, 0, 0, "ANTIGRAVITY_CLI_INSTALL_IO", err.Error()
		}
		if resp.ContentLength > 0 {
			total = offset + resp.ContentLength
		}
		return file, offset, total, "", ""
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		file, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return nil, 0, 0, "ANTIGRAVITY_CLI_INSTALL_IO", err.Error()
		}
		if resp.ContentLength > 0 {
			total = resp.ContentLength
		}
		return file, 0, total, "", ""
	default:
		return nil, 0, 0, "ANTIGRAVITY_CLI_DOWNLOAD_FAILED", i18n.T("antigravity.downloadHTTP", resp.StatusCode)
	}
}

type chunkReadResult struct {
	n   int
	err error
}

func readChunkWithIdleTimeout(ctx context.Context, body io.ReadCloser, buf []byte) (int, string, string, error) {
	readCh := make(chan chunkReadResult, 1)
	go func() {
		n, rErr := body.Read(buf)
		readCh <- chunkReadResult{n: n, err: rErr}
	}()
	idleTimer := time.NewTimer(agyDownloadIdleTimeout)
	defer idleTimer.Stop()
	select {
	case <-ctx.Done():
		_ = body.Close()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return 0, "ANTIGRAVITY_CLI_INSTALL_TIMEOUT", i18n.T("antigravity.downloadTotalTimeout"), nil
		}
		return 0, "ANTIGRAVITY_CLI_INSTALL_CANCELLED", i18n.T("antigravity.installCancelled"), nil
	case <-idleTimer.C:
		_ = body.Close()
		return 0, "ANTIGRAVITY_CLI_INSTALL_TIMEOUT", i18n.T("antigravity.downloadIdleTimeout"), nil
	case res := <-readCh:
		return res.n, "", "", res.err
	}
}

func (m *Manager) streamDownloadToFile(ctx context.Context, body io.ReadCloser, f *os.File, jobID string, received int64) (string, string) {
	buf := make([]byte, 64*1024)
	lastReported := received
	for {
		n, errCode, errMsg, rErr := readChunkWithIdleTimeout(ctx, body, buf)
		if errCode != "" {
			_ = f.Close()
			return errCode, errMsg
		}
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				_ = f.Close()
				return "ANTIGRAVITY_CLI_INSTALL_IO", wErr.Error()
			}
			received += int64(n)
			if received-lastReported >= agyProgressReportStepBytes {
				lastReported = received
				curRecv := received
				m.updateInstallJob(jobID, func(s *proto.AgyCLIInstallStatus) { s.ReceivedBytes = curRecv })
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			_ = f.Close()
			return "ANTIGRAVITY_CLI_DOWNLOAD_FAILED", rErr.Error()
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "ANTIGRAVITY_CLI_INSTALL_IO", err.Error()
	}
	if err := f.Close(); err != nil {
		return "ANTIGRAVITY_CLI_INSTALL_IO", err.Error()
	}
	m.updateInstallJob(jobID, func(s *proto.AgyCLIInstallStatus) { s.ReceivedBytes = received })
	return "", ""
}

func verifyFileSHA512(path, expectedHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), strings.TrimSpace(expectedHex)) {
		return errors.New(i18n.T("antigravity.checksumMismatch"))
	}
	return nil
}

func stageAgyBinaryFromPayload(payloadPath, lowerURL, stagedPath string) (string, string) {
	switch {
	case strings.HasSuffix(lowerURL, ".tar.gz"):
		return extractAgyFromTarGz(payloadPath, stagedPath)
	case strings.HasSuffix(lowerURL, ".zip"):
		return extractAgyFromZip(payloadPath, stagedPath)
	default:
		if err := copyFileSynced(payloadPath, stagedPath); err != nil {
			return "ANTIGRAVITY_CLI_INSTALL_IO", err.Error()
		}
		return "", ""
	}
}

func isAgyArchiveBinaryName(name string) bool {
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	return base == "agy" || base == "agy.exe" || base == "antigravity" || base == "antigravity.exe"
}

func hasUnsafeArchivePath(entryName string) bool {
	cleaned := filepath.Clean(strings.ReplaceAll(entryName, "\\", "/"))
	return strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) || strings.Contains(cleaned, "../")
}

func extractAgyFromTarGz(archivePath, destPath string) (string, string) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "ANTIGRAVITY_CLI_INSTALL_IO", err.Error()
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "ANTIGRAVITY_CLI_ARCHIVE_INVALID", err.Error()
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "ANTIGRAVITY_CLI_ARCHIVE_INVALID", err.Error()
		}
		if hasUnsafeArchivePath(hdr.Name) {
			return "ANTIGRAVITY_CLI_ARCHIVE_INVALID", i18n.T("antigravity.archivePathTraversal")
		}
		if hdr.Typeflag != tar.TypeReg || !isAgyArchiveBinaryName(hdr.Name) {
			continue
		}
		if err := writeReaderSynced(tr, destPath); err != nil {
			return "ANTIGRAVITY_CLI_INSTALL_IO", err.Error()
		}
		return "", ""
	}
	return "ANTIGRAVITY_CLI_ARCHIVE_BINARY_MISSING", i18n.T("antigravity.archiveBinaryMissing")
}

func extractAgyFromZip(archivePath, destPath string) (string, string) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "ANTIGRAVITY_CLI_ARCHIVE_INVALID", err.Error()
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if hasUnsafeArchivePath(zf.Name) {
			return "ANTIGRAVITY_CLI_ARCHIVE_INVALID", i18n.T("antigravity.zipPathTraversal")
		}
		if zf.FileInfo().IsDir() || !isAgyArchiveBinaryName(zf.Name) {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return "ANTIGRAVITY_CLI_ARCHIVE_INVALID", err.Error()
		}
		wErr := writeReaderSynced(rc, destPath)
		_ = rc.Close()
		if wErr != nil {
			return "ANTIGRAVITY_CLI_INSTALL_IO", wErr.Error()
		}
		return "", ""
	}
	return "ANTIGRAVITY_CLI_ARCHIVE_BINARY_MISSING", i18n.T("antigravity.zipBinaryMissing")
}

func copyFileSynced(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return writeReaderSynced(in, dst)
}

func writeReaderSynced(r io.Reader, dst string) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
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

func atomicPublishAgyBinary(stagedPath, targetPath string) error {
	delay := 50 * time.Millisecond
	var lastErr error
	for attempt := 1; attempt <= agyPublishRenameAttempts; attempt++ {
		if err := os.Rename(stagedPath, targetPath); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if attempt < agyPublishRenameAttempts {
			time.Sleep(delay)
			delay = min(delay*2, 400*time.Millisecond)
		}
	}
	return lastErr
}

func (m *Manager) runAgyPostInstallHandoff(targetPath string) {
	ctx, cancel := context.WithTimeout(context.Background(), agyPostInstallTimeout)
	defer cancel()
	_, _ = m.getCLIRunner()(ctx, targetPath, []string{"install"}, filepath.Dir(targetPath),
		[]string{"AGY_CLI_NONINTERACTIVE_HEADLESS=1", "AGY_CLI_DISABLE_AUTO_UPDATE=true"}, nil)
}
