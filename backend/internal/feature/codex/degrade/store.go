package degrade

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

type degradeIndexFile struct {
	Batches []DegradeBatchSummary `json:"batches"`
}

type degradeStore struct {
	mu            sync.Mutex
	root          string
	initialized   bool
	retentionDays int
	summaries     []DegradeBatchSummary
	lastRevisions map[string]uint64
}

func NewStore(dataDir string) *degradeStore {
	root := ""
	if dataDir != "" {
		root = filepath.Join(dataDir, "codex_degrade_check")
	}
	return &degradeStore{
		root:          root,
		retentionDays: DefaultDegradeRetention,
		lastRevisions: make(map[string]uint64),
	}
}

func checkSafeNonSymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errors.New(i18n.T("codex.degradeUnsafeSymlink"))
	}
	return nil
}

func ensureSafeDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return os.MkdirAll(dir, 0o700)
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New(i18n.T("codex.degradeUnsafeDir"))
	}
	return nil
}

func (s *degradeStore) ensureInitLocked() error {
	if s.initialized {
		return nil
	}
	if s.root == "" {
		s.initialized = true
		return nil
	}
	for _, dir := range []string{s.root, filepath.Join(s.root, "batches"), filepath.Join(s.root, "artifacts")} {
		if err := ensureSafeDir(dir); err != nil {
			return err
		}
	}
	if err := s.loadRetentionAndIndexLocked(); err != nil {
		return err
	}
	s.recoverInterruptedBatchesLocked()
	s.initialized = true
	return nil
}

func (s *degradeStore) loadRetentionAndIndexLocked() error {
	settingsPath := filepath.Join(s.root, "settings.json")
	if err := checkSafeNonSymlink(settingsPath); err != nil {
		return err
	}
	if raw, err := os.ReadFile(settingsPath); err == nil {
		var st DegradeRetentionSettings
		if json.Unmarshal(raw, &st) == nil && st.Days >= 1 && st.Days <= MaxDegradeRetention {
			s.retentionDays = st.Days
		}
	}
	indexPath := filepath.Join(s.root, "index.json")
	if err := checkSafeNonSymlink(indexPath); err != nil {
		return err
	}
	if raw, err := os.ReadFile(indexPath); err == nil {
		var idx degradeIndexFile
		if json.Unmarshal(raw, &idx) == nil {
			s.summaries = idx.Batches
		}
	}
	return nil
}

func (s *degradeStore) recoverInterruptedBatchesLocked() {
	nowMs := time.Now().UnixMilli()
	dirty := false
	for i := range s.summaries {
		if !isDegradeBatchRunningStatus(s.summaries[i].Status) {
			continue
		}
		s.summaries[i].Status = DegradeStatusInterrupted
		if s.summaries[i].FinishedAt == 0 {
			s.summaries[i].FinishedAt = nowMs
		}
		dirty = true
		if b, err := s.readBatchFileLocked(s.summaries[i].ID); err == nil {
			markDegradeBatchInterrupted(&b, nowMs)
			_ = s.writeBatchFileLocked(&b)
			s.summaries[i] = summarizeDegradeBatch(&b)
		}
	}
	sortDegradeSummaries(s.summaries)
	if dirty {
		_ = s.writeIndexLocked()
	}
}

func markDegradeBatchInterrupted(b *DegradeBatch, nowMs int64) {
	if isDegradeBatchRunningStatus(b.Status) {
		b.Status = DegradeStatusInterrupted
	}
	if b.FinishedAt == 0 {
		b.FinishedAt = nowMs
	}
	b.Revision++
	for i := range b.Items {
		if b.Items[i].Status == DegradeItemQueued || b.Items[i].Status == DegradeItemRunning {
			b.Items[i].Status = DegradeItemInterrupted
			if b.Items[i].FinishedAt == 0 {
				b.Items[i].FinishedAt = nowMs
			}
		}
	}
}

func summarizeDegradeBatch(b *DegradeBatch) DegradeBatchSummary {
	completed, failed := 0, 0
	for _, it := range b.Items {
		if isDegradeItemTerminal(it.Status) {
			completed++
		}
		if it.Status == DegradeItemFailed || it.Status == DegradeItemCancelled || it.Status == DegradeItemInterrupted {
			failed++
		}
	}
	return DegradeBatchSummary{
		ID: b.ID, CreatedAt: b.CreatedAt, FinishedAt: b.FinishedAt, Status: b.Status,
		BenchmarkID: b.BenchmarkID, Model: b.Model, Effort: b.Effort,
		Total: len(b.Items), Completed: completed, Failed: failed,
	}
}

func sortDegradeSummaries(list []DegradeBatchSummary) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt > list[j].CreatedAt
		}
		return list[i].ID > list[j].ID
	})
}

func (s *degradeStore) batchFilePath(batchID string) (string, error) {
	if !isValidDegradeUUID(batchID) {
		return "", errors.New(i18n.T("codex.degradeInvalidBatchID"))
	}
	p := filepath.Join(s.root, "batches", batchID+".json")
	if err := checkSafeNonSymlink(p); err != nil {
		return "", err
	}
	return p, nil
}

func (s *degradeStore) artifactFilePath(batchID, itemID string) (string, error) {
	if !isValidDegradeUUID(batchID) || !isValidDegradeUUID(itemID) {
		return "", errors.New(i18n.T("codex.degradeInvalidItemID"))
	}
	p := filepath.Join(s.root, "artifacts", batchID+"_"+itemID+".json")
	if err := checkSafeNonSymlink(p); err != nil {
		return "", err
	}
	return p, nil
}

func (s *degradeStore) readBatchFileLocked(batchID string) (DegradeBatch, error) {
	if s.root == "" {
		return DegradeBatch{}, errors.New(i18n.T("codex.localDataDirNotReady"))
	}
	p, err := s.batchFilePath(batchID)
	if err != nil {
		return DegradeBatch{}, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return DegradeBatch{}, err
	}
	var b DegradeBatch
	if err := json.Unmarshal(raw, &b); err != nil {
		return DegradeBatch{}, err
	}
	return b, nil
}

func (s *degradeStore) writeBatchFileLocked(b *DegradeBatch) error {
	if s.root == "" {
		return nil
	}
	p, err := s.batchFilePath(b.ID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(p, raw, 0o600)
}

func (s *degradeStore) writeIndexLocked() error {
	if s.root == "" {
		return nil
	}
	p := filepath.Join(s.root, "index.json")
	if err := checkSafeNonSymlink(p); err != nil {
		return err
	}
	raw, err := json.Marshal(degradeIndexFile{Batches: s.summaries})
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(p, raw, 0o600)
}

func (s *degradeStore) SaveBatch(b *DegradeBatch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return err
	}
	if s.lastRevisions == nil {
		s.lastRevisions = make(map[string]uint64)
	}
	if prevRev, ok := s.lastRevisions[b.ID]; ok && b.Revision < prevRev {
		return nil
	}
	if err := s.writeBatchFileLocked(b); err != nil {
		return err
	}
	s.lastRevisions[b.ID] = b.Revision
	sum := summarizeDegradeBatch(b)
	replaced := false
	for i := range s.summaries {
		if s.summaries[i].ID == b.ID {
			s.summaries[i] = sum
			replaced = true
			break
		}
	}
	if !replaced {
		s.summaries = append(s.summaries, sum)
	}
	sortDegradeSummaries(s.summaries)
	return s.writeIndexLocked()
}

func (s *degradeStore) GetBatch(batchID string) (DegradeBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return DegradeBatch{}, err
	}
	b, err := s.readBatchFileLocked(batchID)
	if err != nil {
		return DegradeBatch{}, fmt.Errorf("%s: %w", i18n.T("codex.degradeRecordNotFound"), err)
	}
	return b, nil
}

func (s *degradeStore) SaveArtifact(batchID, itemID string, art DegradeArtifact) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return err
	}
	if s.root == "" {
		return nil
	}
	p, err := s.artifactFilePath(batchID, itemID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(art)
	if err != nil {
		return err
	}
	if len(raw) > MaxDegradeArtifactBytes {
		return errors.New(i18n.T("codex.degradeArtifactTooLarge"))
	}
	return persistence.AtomicWriteFile(p, raw, 0o600)
}

func (s *degradeStore) GetArtifact(batchID, itemID string) (DegradeArtifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return DegradeArtifact{}, err
	}
	if s.root == "" {
		return DegradeArtifact{}, errors.New(i18n.T("codex.degradeArtifactNotFound"))
	}
	p, err := s.artifactFilePath(batchID, itemID)
	if err != nil {
		return DegradeArtifact{}, err
	}
	info, err := os.Lstat(p)
	if err != nil {
		return DegradeArtifact{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxDegradeArtifactBytes {
		return DegradeArtifact{}, errors.New(i18n.T("codex.degradeArtifactInvalid"))
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return DegradeArtifact{}, err
	}
	var art DegradeArtifact
	if err := json.Unmarshal(raw, &art); err != nil {
		return DegradeArtifact{}, err
	}
	return art, nil
}

func (s *degradeStore) History(offset, limit int) (DegradeHistoryPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return DegradeHistoryPage{}, err
	}
	offset = max(0, offset)
	if limit <= 0 || limit > 100 {
		limit = DegradeHistoryDefaultPage
	}
	total := len(s.summaries)
	if offset >= total {
		return DegradeHistoryPage{Items: []DegradeBatchSummary{}, HasMore: false, Total: total}, nil
	}
	end := min(total, offset+limit)
	items := make([]DegradeBatchSummary, end-offset)
	copy(items, s.summaries[offset:end])
	return DegradeHistoryPage{Items: items, HasMore: end < total, Total: total}, nil
}

func (s *degradeStore) deleteBatchFilesLocked(batchID string) error {
	if s.root == "" {
		return nil
	}
	if b, err := s.readBatchFileLocked(batchID); err == nil {
		for _, it := range b.Items {
			if ap, err := s.artifactFilePath(batchID, it.ID); err == nil {
				_ = os.Remove(ap)
			}
		}
	}
	bp, err := s.batchFilePath(batchID)
	if err != nil {
		return err
	}
	if err := os.Remove(bp); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *degradeStore) DeleteBatch(batchID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return err
	}
	if err := s.deleteBatchFilesLocked(batchID); err != nil {
		return err
	}
	kept := s.summaries[:0]
	for _, sum := range s.summaries {
		if sum.ID != batchID {
			kept = append(kept, sum)
		}
	}
	s.summaries = kept
	return s.writeIndexLocked()
}

func (s *degradeStore) CleanupExpired(now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return 0, err
	}
	cutoffMs := now.Add(-time.Duration(s.retentionDays) * 24 * time.Hour).UnixMilli()
	deleted := 0
	kept := make([]DegradeBatchSummary, 0, len(s.summaries))
	for _, sum := range s.summaries {
		if !isDegradeBatchRunningStatus(sum.Status) && sum.CreatedAt < cutoffMs {
			_ = s.deleteBatchFilesLocked(sum.ID)
			deleted++
			continue
		}
		kept = append(kept, sum)
	}
	if deleted > 0 {
		s.summaries = kept
		if err := s.writeIndexLocked(); err != nil {
			return deleted, err
		}
	}
	return deleted, nil
}

func (s *degradeStore) ClearAll(activeBatchID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return 0, err
	}
	deleted := 0
	kept := make([]DegradeBatchSummary, 0, 1)
	for _, sum := range s.summaries {
		if activeBatchID != "" && sum.ID == activeBatchID && isDegradeBatchRunningStatus(sum.Status) {
			kept = append(kept, sum)
			continue
		}
		_ = s.deleteBatchFilesLocked(sum.ID)
		deleted++
	}
	s.summaries = kept
	if err := s.writeIndexLocked(); err != nil {
		return deleted, err
	}
	return deleted, nil
}

func (s *degradeStore) GetRetention() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return DefaultDegradeRetention, err
	}
	return s.retentionDays, nil
}

func (s *degradeStore) SetRetention(days int) (int, error) {
	if days < 1 || days > MaxDegradeRetention {
		return 0, errors.New(i18n.T("codex.degradeRetentionRange", MaxDegradeRetention))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureInitLocked(); err != nil {
		return 0, err
	}
	s.retentionDays = days
	if s.root != "" {
		p := filepath.Join(s.root, "settings.json")
		if err := checkSafeNonSymlink(p); err != nil {
			return 0, err
		}
		raw, _ := json.Marshal(DegradeRetentionSettings{Days: days})
		if err := persistence.AtomicWriteFile(p, raw, 0o600); err != nil {
			return 0, err
		}
	}
	return s.retentionDays, nil
}
