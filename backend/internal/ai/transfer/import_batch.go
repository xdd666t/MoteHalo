package transfer

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const maxImportUploadFiles = 20

// PreviewImportRequest 统一承载路径、单文件/多文件 base64 上传与粘贴文本预览参数。
type PreviewImportRequest struct {
	FilePaths       []string `json:"filePaths"`
	FileName        string   `json:"fileName"`
	FileBytesBase64 string   `json:"fileBytesBase64"`
	Files           []struct {
		FileName        string `json:"fileName"`
		FileBytesBase64 string `json:"fileBytesBase64"`
	} `json:"files"`
	RawText      string `json:"rawText"`
	PlatformHint string `json:"platformHint"`
	Passphrase   string `json:"passphrase"`
}

// PreviewImportFromRequest 按上传批次 / 单文件 / 文件路径或文本路由预览请求。
func (s *Service) PreviewImportFromRequest(ctx context.Context, p PreviewImportRequest) (spi.ImportPreviewResult, error) {
	if len(p.Files) > 0 {
		batch := make([]ImportUploadFile, 0, len(p.Files))
		for _, f := range p.Files {
			decoded, dErr := base64.StdEncoding.DecodeString(strings.TrimSpace(f.FileBytesBase64))
			if dErr != nil {
				return spi.ImportPreviewResult{}, fmt.Errorf("%s", i18n.T("ai.runtime.decodeUploadErr", i18n.Vars{"err": dErr}))
			}
			batch = append(batch, ImportUploadFile{FileName: f.FileName, Data: decoded})
		}
		return s.PreviewImportBytesBatch(ctx, batch, p.PlatformHint, p.Passphrase)
	}
	if strings.TrimSpace(p.FileBytesBase64) != "" {
		decoded, dErr := base64.StdEncoding.DecodeString(strings.TrimSpace(p.FileBytesBase64))
		if dErr != nil {
			return spi.ImportPreviewResult{}, fmt.Errorf("%s", i18n.T("ai.runtime.decodeUploadErr", i18n.Vars{"err": dErr}))
		}
		return s.PreviewImportBytes(ctx, p.FileName, decoded, p.PlatformHint, p.Passphrase)
	}
	if len(p.FilePaths) == 0 && strings.TrimSpace(p.RawText) == "" && strings.TrimSpace(p.FileName) != "" {
		return spi.ImportPreviewResult{}, errors.New(i18n.T("ai.transfer.uploadEmpty"))
	}
	return s.PreviewImport(ctx, p.FilePaths, p.RawText, p.PlatformHint, p.Passphrase)
}

// ImportUploadFile 描述前端多文件拖拽/选择传入的单份文件内容。
type ImportUploadFile struct {
	FileName string
	Data     []byte
}

// PreviewImportBytesBatch 合并解析多份上传文件为单一预览会话（原子校验总数与总字节上限）。
func (s *Service) PreviewImportBytesBatch(ctx context.Context, files []ImportUploadFile, platformHint, passphrase string) (spi.ImportPreviewResult, error) {
	if len(files) == 0 {
		return spi.ImportPreviewResult{}, errors.New(i18n.T("ai.transfer.uploadEmpty"))
	}
	if len(files) > maxImportUploadFiles {
		return spi.ImportPreviewResult{}, fmt.Errorf("%s", i18n.T("ai.transfer.tooManyUploadFiles", i18n.Vars{"max": maxImportUploadFiles}))
	}
	pv := newPendingPreview()
	var totalBytes int64
	labels := make([]string, 0, len(files))
	var emptyFiles []string
	for _, f := range files {
		cleanName := spi.NonEmptyOr(filepath.Base(strings.TrimSpace(f.FileName)), "upload.json")
		if len(f.Data) == 0 {
			emptyFiles = append(emptyFiles, cleanName)
			continue
		}
		totalBytes += int64(len(f.Data))
		if totalBytes > maxZipTotalBytes {
			return spi.ImportPreviewResult{}, errors.New(i18n.T("ai.transfer.uploadTooLarge"))
		}
		labels = append(labels, cleanName)
		if needsPass, err := s.parseDataIntoPreview(f.Data, cleanName, platformHint, passphrase, pv); needsPass {
			return spi.ImportPreviewResult{
				DetectedFormat: EncryptedEnvelopeFormatV2, SourceLabel: cleanName,
				Encrypted: true, NeedsPassphrase: true,
				Platforms: []spi.ImportPlatformPreview{},
			}, nil
		} else if err != nil {
			return spi.ImportPreviewResult{}, err
		}
	}
	if len(labels) == 0 {
		return spi.ImportPreviewResult{}, errors.New(i18n.T("ai.transfer.uploadEmpty"))
	}
	if len(emptyFiles) > 0 {
		pv.Warnings = append(pv.Warnings, i18n.T("ai.transfer.emptyFilesSkippedWarn", i18n.Vars{"files": strings.Join(emptyFiles, ", ")}))
	}
	s.dedupePreviewCommands(pv)
	if pv.totalCount() == 0 {
		return spi.ImportPreviewResult{}, errors.New(i18n.T("ai.transfer.noValidAccounts"))
	}
	pv.SourceLabel = strings.Join(labels, ", ")
	if pv.DetectedFormat == "" {
		pv.DetectedFormat = "auto"
	}
	s.storePreview(pv)
	return s.buildPreviewResult(ctx, pv), nil
}
