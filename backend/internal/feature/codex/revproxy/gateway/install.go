package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

func Install(path string, bin, meta []byte, restart func() error) error {
	metaPath := filepath.Join(filepath.Dir(path), "meta.json")
	prev, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Join(err, restart())
	}
	prevMeta, err := os.ReadFile(metaPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Join(err, restart())
	}
	if len(prev) > 0 {
		if err = persistence.AtomicWriteFile(path+".previous", prev, 0700); err != nil {
			return errors.Join(err, restart())
		}
	}
	if err = persistence.AtomicWriteFile(path, bin, 0755); err != nil {
		return errors.Join(err, restart())
	}
	if err = persistence.AtomicWriteFile(metaPath, meta, 0600); err == nil {
		err = restart()
	}
	if err == nil {
		return nil
	}
	if len(prev) == 0 {
		return err
	}
	restore := persistence.AtomicWriteFile(path, prev, 0755)
	if len(prevMeta) > 0 {
		restore = errors.Join(restore, persistence.AtomicWriteFile(metaPath, prevMeta, 0600))
	} else {
		restore = errors.Join(restore, os.Remove(metaPath))
	}
	if restore == nil {
		restore = restart()
	}
	return errors.Join(err, restore)
}

func Download(client *http.Client, ctx context.Context, url string, maxBytes int64, onProgress func(done, total int64)) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "motehalo-codex-revproxy")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New(i18n.T("codex.gwDownloadHTTP", resp.StatusCode))
	}
	var out bytes.Buffer
	buf := make([]byte, 32*1024)
	limited := io.LimitReader(resp.Body, maxBytes+1)
	var readTotal int64
	lastTick := time.Now()
	for {
		n, rErr := limited.Read(buf)
		if n > 0 {
			readTotal += int64(n)
			if readTotal > maxBytes {
				return nil, errors.New(i18n.T("codex.gwDownloadTooLarge"))
			}
			out.Write(buf[:n])
			if onProgress != nil && time.Since(lastTick) >= 180*time.Millisecond {
				lastTick = time.Now()
				onProgress(readTotal, resp.ContentLength)
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return nil, rErr
		}
	}
	if onProgress != nil {
		onProgress(readTotal, resp.ContentLength)
	}
	return out.Bytes(), nil
}
