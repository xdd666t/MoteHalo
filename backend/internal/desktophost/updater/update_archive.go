package updater

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"motehalo/backend/internal/core/i18n"
)

const (
	maxUpdateArchiveBytes      = 1 << 30 // 1 GiB，与 mygo update.MaxArchiveSize 对齐
	maxExtractedFileBytes      = 512 << 20
	maxExtractedTotalBytes     = 1 << 30
	maxExtractedEntryCount     = 20000
)

type updateManifest struct {
	Version     string `json:"version"`
	Notes       string `json:"notes"`
	Date        string `json:"date"`
	URL         string `json:"url"`
	Size        int64  `json:"size"`
	Signature   string `json:"signature"`
	ForceUpdate bool   `json:"forceUpdate"`
}

func parseUpdatePublicKey(raw string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New(i18n.T("desktop_updater.archive.invalidPubKey"))
	}
	return ed25519.PublicKey(b), nil
}

func verifyDigestSignature(pub ed25519.PublicKey, digest []byte, signature string) error {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil || !ed25519.Verify(pub, digest, sig) {
		return errors.New(i18n.T("desktop_updater.archive.invalidSig"))
	}
	return nil
}

func verifyArchiveFile(archivePath string, wantSize int64, signature string, pub ed25519.PublicKey) error {
	if wantSize <= 0 || wantSize > maxUpdateArchiveBytes {
		return fmt.Errorf(i18n.T("desktop_updater.archive.invalidSize"), wantSize)
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	sum := sha256.New()
	n, copyErr := io.Copy(sum, io.LimitReader(f, wantSize+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n != wantSize {
		return fmt.Errorf(i18n.T("desktop_updater.archive.sizeMismatch"), n, wantSize)
	}
	return verifyDigestSignature(pub, sum.Sum(nil), signature)
}

type archiveProgressReader struct {
	r     io.Reader
	total int64
	read  int64
	fn    func(downloaded, total int64)
}

func (p *archiveProgressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.read += int64(n)
		if p.fn != nil {
			p.fn(p.read, p.total)
		}
	}
	return n, err
}

func downloadAndVerifyArchive(
	ctx context.Context,
	openFn func(context.Context, string) (io.ReadCloser, error),
	m updateManifest,
	pub ed25519.PublicKey,
	destPath string,
	onProgress func(downloaded, total int64),
) error {
	if m.Size <= 0 || m.Size > maxUpdateArchiveBytes {
		return fmt.Errorf(i18n.T("desktop_updater.archive.invalidSize"), m.Size)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	body, err := openFn(ctx, m.URL)
	if err != nil {
		return err
	}
	defer body.Close()

	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	sum := sha256.New()
	reader := &archiveProgressReader{
		r:     io.LimitReader(body, m.Size+1),
		total: m.Size,
		fn:    onProgress,
	}
	n, copyErr := io.Copy(io.MultiWriter(f, sum), reader)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(destPath)
		return fmt.Errorf(i18n.T("desktop_updater.archive.downloadFailed"), copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(destPath)
		return closeErr
	}
	if n != m.Size {
		_ = os.Remove(destPath)
		return fmt.Errorf(i18n.T("desktop_updater.archive.downloadSizeMismatch"), n, m.Size)
	}
	if err := verifyDigestSignature(pub, sum.Sum(nil), m.Signature); err != nil {
		_ = os.Remove(destPath)
		return err
	}
	return nil
}

func extractVerifiedTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf(i18n.T("desktop_updater.archive.openArchiveFailed"), err)
	}
	defer gz.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}

	tr := tar.NewReader(gz)
	var totalBytes int64
	entryCount := 0
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			return nil
		}
		if nextErr != nil {
			return fmt.Errorf(i18n.T("desktop_updater.archive.readEntryFailed"), nextErr)
		}
		entryCount++
		if entryCount > maxExtractedEntryCount {
			return errors.New(i18n.T("desktop_updater.archive.tooManyEntries"))
		}
		written, err := extractTarEntry(tr, hdr, absDest, maxExtractedTotalBytes-totalBytes)
		if err != nil {
			return err
		}
		totalBytes += written
	}
}

func extractTarEntry(tr *tar.Reader, hdr *tar.Header, absDest string, remainingBytes int64) (int64, error) {
	cleanName := path.Clean(strings.ReplaceAll(hdr.Name, "\\", "/"))
	if !fs.ValidPath(cleanName) || cleanName == "." {
		return 0, fmt.Errorf(i18n.T("desktop_updater.archive.illegalPath"), hdr.Name)
	}
	target := filepath.Join(absDest, filepath.FromSlash(cleanName))
	rel, err := filepath.Rel(absDest, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return 0, fmt.Errorf(i18n.T("desktop_updater.archive.pathEscape"), hdr.Name)
	}

	switch hdr.Typeflag {
	case tar.TypeDir:
		return 0, os.MkdirAll(target, 0o755)
	case tar.TypeReg:
		return extractTarRegularFile(tr, hdr, target, remainingBytes)
	case tar.TypeSymlink:
		resolved := path.Join(path.Dir(cleanName), strings.ReplaceAll(hdr.Linkname, "\\", "/"))
		if path.IsAbs(hdr.Linkname) || !fs.ValidPath(resolved) {
			return 0, fmt.Errorf(i18n.T("desktop_updater.archive.symlinkEscape"), hdr.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return 0, err
		}
		return 0, os.Symlink(hdr.Linkname, target)
	default:
		return 0, fmt.Errorf(i18n.T("desktop_updater.archive.unsupportedEntry"), hdr.Name)
	}
}

func extractTarRegularFile(tr *tar.Reader, hdr *tar.Header, target string, remainingBytes int64) (int64, error) {
	if hdr.Size < 0 || hdr.Size > maxExtractedFileBytes || hdr.Size > remainingBytes {
		return 0, fmt.Errorf(i18n.T("desktop_updater.archive.fileTooLarge"), hdr.Name)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return 0, err
	}
	mode := fs.FileMode(hdr.Mode).Perm() | 0o200
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(tr, hdr.Size+1))
	closeErr := out.Close()
	if copyErr != nil {
		return 0, copyErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if n > hdr.Size {
		return 0, fmt.Errorf(i18n.T("desktop_updater.archive.fileSizeOverflow"), hdr.Name)
	}
	return n, nil
}

type cachingArchiveReadCloser struct {
	src        io.ReadCloser
	cacheFile  *os.File
	cachePath  string
	limitBytes int64
	written    int64
	failed     bool
	onClosed   func(cachePath string, ok bool)
	closed     bool
}

func newCachingArchiveReadCloser(src io.ReadCloser, cacheDir string, maxBytes int64, onClosed func(cachePath string, ok bool)) io.ReadCloser {
	if strings.TrimSpace(cacheDir) == "" || maxBytes <= 0 || maxBytes > maxUpdateArchiveBytes {
		return src
	}
	f, err := os.CreateTemp(cacheDir, stagedDownloadPrefix+"*.tar.gz")
	if err != nil {
		return src
	}
	return &cachingArchiveReadCloser{
		src:        src,
		cacheFile:  f,
		cachePath:  f.Name(),
		limitBytes: maxBytes,
		onClosed:   onClosed,
	}
}

func (c *cachingArchiveReadCloser) Read(p []byte) (int, error) {
	n, err := c.src.Read(p)
	if n > 0 && !c.failed && c.cacheFile != nil {
		if c.written+int64(n) > c.limitBytes {
			c.failed = true
		} else if _, wErr := c.cacheFile.Write(p[:n]); wErr != nil {
			c.failed = true
		} else {
			c.written += int64(n)
		}
	}
	if err != nil && err != io.EOF {
		c.failed = true
	}
	return n, err
}

func (c *cachingArchiveReadCloser) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	srcErr := c.src.Close()
	if c.cacheFile != nil {
		if closeErr := c.cacheFile.Close(); closeErr != nil {
			c.failed = true
		}
		c.cacheFile = nil
	}
	ok := !c.failed && c.written == c.limitBytes
	if !ok {
		_ = os.Remove(c.cachePath)
		if c.onClosed != nil {
			c.onClosed("", false)
		}
		return srcErr
	}
	if c.onClosed != nil {
		c.onClosed(c.cachePath, true)
	}
	return srcErr
}

func compareUpdateSemver(a, b string) int {
	a = strings.TrimPrefix(strings.TrimSpace(a), "v")
	b = strings.TrimPrefix(strings.TrimSpace(b), "v")
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	ar, apre, _ := strings.Cut(a, "-")
	br, bpre, _ := strings.Cut(b, "-")
	if c := compareSemverFields(ar, br); c != 0 {
		return c
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	default:
		return compareSemverFields(apre, bpre)
	}
}

func compareSemverFields(a, b string) int {
	af, bf := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(af) || i < len(bf); i++ {
		var x, y string
		if i < len(af) {
			x = af[i]
		}
		if i < len(bf) {
			y = bf[i]
		}
		if cmp := compareSemverPart(x, y); cmp != 0 {
			return cmp
		}
	}
	return 0
}

func compareSemverPart(x, y string) int {
	if x == y {
		return 0
	}
	if x == "" {
		return -1
	}
	if y == "" {
		return 1
	}
	xn, xerr := strconv.Atoi(x)
	yn, yerr := strconv.Atoi(y)
	switch {
	case xerr == nil && yerr == nil:
		if xn < yn {
			return -1
		}
		return 1
	case xerr == nil:
		return -1
	case yerr == nil:
		return 1
	default:
		return strings.Compare(x, y)
	}
}
