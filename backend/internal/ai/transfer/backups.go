package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

// --- 定时本地托管备份 ---

func (s *Service) ListBackups() (string, []spi.AutoBackupEntry) {
	dir := s.BackupDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return dir, []spi.AutoBackupEntry{}
	}
	out := make([]spi.AutoBackupEntry, 0, len(entries))
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(strings.ToLower(de.Name()), ".json") {
			continue
		}
		info, iErr := de.Info()
		if iErr != nil {
			continue
		}
		fullPath := filepath.Join(dir, de.Name())
		format, trigger, accCount := inspectBackupMeta(fullPath, de.Name())
		out = append(out, spi.AutoBackupEntry{
			FileName:     de.Name(),
			FilePath:     fullPath,
			Format:       format,
			Trigger:      trigger,
			SizeBytes:    info.Size(),
			AccountCount: accCount,
			CreatedAt:    info.ModTime().UnixMilli(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return dir, out
}

func inspectBackupMeta(fullPath, fileName string) (format, trigger string, accCount int) {
	low := strings.ToLower(fileName)
	if strings.Contains(low, "_auto_") {
		trigger = "auto"
	} else {
		trigger = "manual"
	}
	format = "vault"
	if raw, err := os.ReadFile(fullPath); err == nil && len(raw) <= maxZipTotalBytes {
		var head struct {
			Format       string `json:"format"`
			Trigger      string `json:"trigger"`
			AccountCount int    `json:"accountCount"`
		}
		if json.Unmarshal(raw, &head) == nil {
			if head.Format == EncryptedEnvelopeFormatV2 || head.Format == legacyEncryptedEnvelopeFormatV2 {
				format = "encrypted"
			} else if head.Format == "motehalo-ai-vault-v2" || head.Format == "mote-ai-vault-v2" {
				format = "vault"
			} else if head.Format != "" {
				format = head.Format
			}
			if head.Trigger != "" {
				trigger = head.Trigger
			}
			if head.AccountCount > 0 {
				accCount = head.AccountCount
			}
		}
	}
	return format, trigger, accCount
}

func (s *Service) CreateBackup(ctx context.Context, trigger, format, passphrase string) (spi.AutoBackupEntry, error) {
	dir := s.BackupDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return spi.AutoBackupEntry{}, err
	}
	normFmt := strings.ToLower(strings.TrimSpace(format))
	if normFmt == "" {
		normFmt = "vault"
	}
	if normFmt == "encrypted" && strings.TrimSpace(passphrase) == "" {
		return spi.AutoBackupEntry{}, errors.New(i18n.T("ai.transfer.encryptedBackupNeedsPass"))
	}
	bundle := s.ExportSyncBundle(ctx)
	plain, err := json.Marshal(bundle)
	if err != nil {
		return spi.AutoBackupEntry{}, err
	}
	platCounts := bundle.PlatformAccountCounts()
	platList := make([]string, 0, len(platCounts))
	for k := range platCounts {
		platList = append(platList, k)
	}
	sort.Strings(platList)

	var data []byte
	if normFmt == "encrypted" {
		data, err = sealWithPassphraseIters(plain, passphrase, s.sealIters)
		if err == nil {
			var envMap map[string]any
			if json.Unmarshal(data, &envMap) == nil {
				envMap["trigger"] = spi.NonEmptyOr(trigger, "manual")
				envMap["accountCount"] = len(bundle.Accounts)
				envMap["platforms"] = platList
				if enriched, mErr := json.Marshal(envMap); mErr == nil {
					data = enriched
				}
			}
		}
	} else {
		normFmt = "vault"
		compressed, cErr := persistence.GzipCompress(plain)
		if cErr != nil {
			return spi.AutoBackupEntry{}, cErr
		}
		sealed, sErr := s.env.SealSecret(string(compressed))
		if sErr != nil {
			return spi.AutoBackupEntry{}, sErr
		}
		data, err = json.Marshal(map[string]any{
			"format":       "motehalo-ai-vault-v2",
			"compression":  "gzip",
			"trigger":      spi.NonEmptyOr(trigger, "manual"),
			"accountCount": len(bundle.Accounts),
			"platforms":    platList,
			"sealed":       sealed,
			"exportedAt":   bundle.ExportedAt,
		})
	}
	if err != nil {
		return spi.AutoBackupEntry{}, err
	}
	trig := spi.NonEmptyOr(trigger, "manual")
	name := fmt.Sprintf("motehalo_ai_%s_%s.json", trig, time.Now().Format("20060102_150405"))
	fullPath := filepath.Join(dir, name)
	if err = persistence.AtomicWriteFile(fullPath, data, 0o600); err != nil {
		return spi.AutoBackupEntry{}, err
	}
	if _, err = s.repo.UpdateGlobalSettings(ctx, func(gs *spi.GlobalAISettings) {
		gs.AutoBackup.LastBackupAt = time.Now().UnixMilli()
	}); err != nil {
		return spi.AutoBackupEntry{}, err
	}
	return spi.AutoBackupEntry{
		FileName: name, FilePath: fullPath, Format: normFmt,
		Trigger: trig, SizeBytes: int64(len(data)), AccountCount: len(bundle.Accounts), CreatedAt: time.Now().UnixMilli(),
	}, nil
}

func (s *Service) DeleteBackup(fileName string) error {
	clean := filepath.Base(strings.TrimSpace(fileName))
	if clean == "" || clean == "." || clean == ".." {
		return errors.New(i18n.T("ai.transfer.invalidBackupName"))
	}
	return os.Remove(filepath.Join(s.BackupDir(), clean))
}

func (s *Service) CleanupBackups(ctx context.Context) int {
	gs := s.repo.GetGlobalSettings(ctx)
	_, list := s.ListBackups()
	cutoff := time.Now().Add(-time.Duration(gs.AutoBackup.RetentionDays) * 24 * time.Hour).UnixMilli()
	removed := 0
	for i, e := range list {
		if i >= gs.AutoBackup.MaxCount || (gs.AutoBackup.RetentionDays > 0 && e.CreatedAt < cutoff) {
			if os.Remove(e.FilePath) == nil {
				removed++
			}
		}
	}
	return removed
}

func (s *Service) StartAutoBackupLoop() {
	if s.bgCtx == nil {
		return
	}
	if s.bgWG != nil {
		s.bgWG.Add(1)
	}
	go func() {
		if s.bgWG != nil {
			defer s.bgWG.Done()
		}
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-s.bgCtx.Done():
				return
			case <-ticker.C:
				gs := s.repo.GetGlobalSettings(s.bgCtx)
				if !gs.AutoBackup.Enabled {
					continue
				}
				intervalMs := int64(gs.AutoBackup.IntervalHours) * int64(time.Hour/time.Millisecond)
				if time.Now().UnixMilli()-gs.AutoBackup.LastBackupAt >= intervalMs {
					_, _ = s.CreateBackup(s.bgCtx, "auto", "vault", "")
					s.CleanupBackups(s.bgCtx)
				}
			}
		}
	}()
}
