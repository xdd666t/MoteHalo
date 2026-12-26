package safety

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

func (s *SwitchSafety) RecordHistory(ctx context.Context, entry spi.SwitchHistoryEntry) {
	if s == nil || s.repo == nil {
		return
	}
	sealedRef := ""
	if strings.TrimSpace(entry.SnapshotID) != "" {
		sealedRef = "disk:" + strings.TrimSpace(entry.SnapshotID)
	}
	_ = s.repo.AppendSwitchHistory(ctx, entry, sealedRef)
}

func (s *SwitchSafety) isSnapshotPending(snapID string) bool {
	s.pendingMu.Lock()
	_, ok := s.pending[snapID]
	s.pendingMu.Unlock()
	return ok
}

func validateSnapshotID(raw string) (string, bool) {
	id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "disk:"))
	if id == "" || id == "." || id == ".." {
		return "", false
	}
	if strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
		return "", false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c < 0x20 || c == 0x7f || c == ':' {
			return "", false
		}
	}
	return id, true
}

func (s *SwitchSafety) resolveSafeSnapshotDir(snapshotID string) (cleanID, snapDir string, ok bool) {
	cleanID, ok = validateSnapshotID(snapshotID)
	if !ok {
		return "", "", false
	}
	base := filepath.Clean(s.SnapshotsDir())
	target := filepath.Clean(filepath.Join(base, cleanID))
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", "", false
	}
	return cleanID, target, true
}

func (s *SwitchSafety) snapshotAvailable(snapID string) bool {
	cleanID, snapDir, ok := s.resolveSafeSnapshotDir(snapID)
	if !ok {
		return false
	}
	if s.isSnapshotPending(cleanID) {
		return true
	}
	info, err := os.Stat(filepath.Join(snapDir, "manifest.json"))
	return err == nil && !info.IsDir()
}

// ApplySnapshotAvailability 校验切号历史条目的磁盘快照清单是否仍存在（异步落盘中的快照暂视为可用）。
func (s *SwitchSafety) ApplySnapshotAvailability(entries []spi.SwitchHistoryEntry) {
	if s == nil {
		return
	}
	for i := range entries {
		if entries[i].CanRollback && !s.snapshotAvailable(entries[i].SnapshotID) {
			entries[i].CanRollback = false
		}
	}
}

func (s *SwitchSafety) ListHistory(ctx context.Context, platformID string) ([]spi.SwitchHistoryEntry, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	entries, err := s.repo.ListSwitchHistory(ctx, platformID)
	if err != nil {
		return nil, err
	}
	s.ApplySnapshotAvailability(entries)
	return entries, nil
}
