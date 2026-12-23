package safety

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/platform"
)

const maxSwitchSnapshots = 20

type switchSnapshotManifest struct {
	ID         string                     `json:"id"`
	Platform   string                     `json:"platform"`
	CreatedAt  int64                      `json:"createdAt"`
	Files      []switchSnapshotFile       `json:"files,omitempty"`
	WinCreds   []switchSnapshotCred       `json:"winCreds,omitempty"`
	SQLiteKeys []switchSnapshotSQLiteKeys `json:"sqliteKeys,omitempty"`
}

type switchSnapshotSQLiteKeys struct {
	DBPath       string `json:"dbPath"`
	Table        string `json:"table,omitempty"`
	DBExisted    bool   `json:"dbExisted"`
	ValuesSealed string `json:"valuesSealed,omitempty"`
}

type capturedSQLiteKeyEntry struct {
	Key     string `json:"key"`
	Existed bool   `json:"existed"`
	Value   string `json:"value,omitempty"`
}

type capturedSnapshotSQLite struct {
	dbPath    string
	table     string
	dbExisted bool
	entries   []capturedSQLiteKeyEntry
}

type switchSnapshotFile struct {
	TargetPath string `json:"targetPath"`
	BackupName string `json:"backupName"`
	Existed    bool   `json:"existed"`
	Encrypted  bool   `json:"encrypted,omitempty"`
}

type switchSnapshotCred struct {
	Spec       *platform.CredentialSpec `json:"spec,omitempty"`
	Target     string                   `json:"target,omitempty"`
	UserName   string                   `json:"userName,omitempty"`
	Existed    bool                     `json:"existed"`
	BlobSealed string                   `json:"blobSealed,omitempty"`
}

func (c switchSnapshotCred) effectiveSpec() platform.CredentialSpec {
	if c.Spec != nil {
		spec := *c.Spec
		if spec.Account == "" && c.UserName != "" {
			spec.Account = c.UserName
		}
		return spec
	}
	return platform.CredentialSpec{
		Service:       c.Target,
		Account:       c.UserName,
		WindowsTarget: c.Target,
	}
}

// SwitchSafety 管理切前 AES-256-GCM 文件与系统凭据快照、切号历史审计与原子回滚（完全零平台硬编码）。
type SwitchSafety struct {
	repo *store.Repository
	env  *hostenv.Env

	pendingMu sync.Mutex
	pending   map[string]chan struct{}
	pendingWG sync.WaitGroup

	runsMu sync.Mutex
	runs   map[string]*switchProgressRun

	verifyTimingMu sync.RWMutex
	verifyTiming   *VerifyTimings
}

var _ spi.SwitchSafetyServices = (*SwitchSafety)(nil)

func NewSwitchSafety(repo *store.Repository, env *hostenv.Env) *SwitchSafety {
	return &SwitchSafety{
		repo:    repo,
		env:     env,
		pending: make(map[string]chan struct{}),
		runs:    make(map[string]*switchProgressRun),
	}
}

type capturedSnapshotFile struct {
	targetPath string
	existed    bool
	raw        []byte
}

type capturedSnapshotCred struct {
	spec    platform.CredentialSpec
	existed bool
	raw     []byte
}

// WaitPending 阻塞直到所有异步加密落盘的切前快照全部完成（用于优雅停机与单测收尾）。
func (s *SwitchSafety) WaitPending() {
	if s == nil {
		return
	}
	s.pendingWG.Wait()
}

func (s *SwitchSafety) waitPendingID(ctx context.Context, snapID string) error {
	if s == nil {
		return nil
	}
	s.pendingMu.Lock()
	done := s.pending[snapID]
	s.pendingMu.Unlock()
	if done == nil {
		return nil
	}
	if ctx == nil {
		<-done
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *SwitchSafety) SnapshotsDir() string {
	base := ""
	if s.env != nil {
		base = spi.NonEmptyOr(s.env.AppPaths.DataDir, s.env.Home)
	}
	return filepath.Join(base, "ai_switch_snapshots")
}

// CaptureSnapshot 在切号写盘覆盖前同步捕获本机文件与系统凭据原始字节，随后异步加密落盘与裁剪旧快照。
func (s *SwitchSafety) CaptureSnapshot(platformID string, filePaths []string, credSpecs []platform.CredentialSpec) string {
	return s.CaptureSnapshotEx(platformID, filePaths, credSpecs, nil)
}

// CaptureSnapshotEx 扩展支持键级 SQLite 快照（仅备份实际变更的 ItemTable 键，<4KB/<1ms），彻底替代整库 50MB+ 备份。
func (s *SwitchSafety) CaptureSnapshotEx(platformID string, filePaths []string, credSpecs []platform.CredentialSpec, sqliteSpecs []spi.SQLiteKeyBackupSpec) string {
	if s == nil || s.env == nil || s.env.SecretVault == nil {
		return ""
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	snapID := fmt.Sprintf("sw_%s_%d_%s", plat, time.Now().Unix(), spi.RandomHex(4))
	createdAt := time.Now().UnixMilli()

	files := captureSnapshotFiles(filePaths)
	creds := s.captureSnapshotCreds(credSpecs)
	sqlites := captureSnapshotSQLites(sqliteSpecs)

	if len(files) != len(filePaths) || len(creds) != len(credSpecs) || len(sqlites) != len(sqliteSpecs) {
		return ""
	}
	done := make(chan struct{})
	s.pendingMu.Lock()
	if s.pending == nil {
		s.pending = make(map[string]chan struct{})
	}
	s.pending[snapID] = done
	s.pendingWG.Add(1)
	s.pendingMu.Unlock()

	go func() {
		defer func() {
			s.pendingMu.Lock()
			delete(s.pending, snapID)
			s.pendingMu.Unlock()
			close(done)
			s.pendingWG.Done()
		}()
		s.persistCapturedSnapshot(snapID, plat, createdAt, files, creds, sqlites)
	}()

	return snapID
}

func captureSnapshotFiles(filePaths []string) []capturedSnapshotFile {
	files := make([]capturedSnapshotFile, 0, len(filePaths))
	for _, fp := range filePaths {
		if strings.TrimSpace(fp) == "" {
			continue
		}
		raw, err := os.ReadFile(fp)
		if err != nil && !os.IsNotExist(err) {
			continue
		}
		if err != nil {
			files = append(files, capturedSnapshotFile{targetPath: fp, existed: false})
			continue
		}
		files = append(files, capturedSnapshotFile{targetPath: fp, existed: true, raw: raw})
	}
	return files
}

func (s *SwitchSafety) captureSnapshotCreds(credSpecs []platform.CredentialSpec) []capturedSnapshotCred {
	if s.env.CredStore == nil {
		return nil
	}
	creds := make([]capturedSnapshotCred, 0, len(credSpecs))
	for _, spec := range credSpecs {
		if spec.EffectiveService() == "" && spec.EffectiveWindowsTarget() == "" {
			continue
		}
		specCopy := spec
		user, raw, found, err := s.env.CredStore.ReadWithUser(spec)
		if err != nil {
			continue
		}
		if !found {
			creds = append(creds, capturedSnapshotCred{spec: specCopy, existed: false})
			continue
		}
		if user != "" {
			specCopy.Account = user
		}
		rawCopy := append([]byte(nil), raw...)
		creds = append(creds, capturedSnapshotCred{spec: specCopy, existed: true, raw: rawCopy})
	}
	return creds
}

func captureSnapshotSQLites(sqliteSpecs []spi.SQLiteKeyBackupSpec) []capturedSnapshotSQLite {
	var sqlites []capturedSnapshotSQLite
	for _, sp := range sqliteSpecs {
		dbPath := strings.TrimSpace(sp.DBPath)
		if dbPath == "" || len(sp.Keys) == 0 {
			continue
		}
		tbl := spi.NonEmptyOr(strings.TrimSpace(sp.Table), "ItemTable")
		if !hostenv.FileExistsRegular(dbPath) {
			sqlites = append(sqlites, capturedSnapshotSQLite{dbPath: dbPath, table: tbl, dbExisted: false})
			continue
		}
		vals, err := hostenv.ReadSQLiteItemTable(dbPath, sp.Keys)
		if err != nil {
			continue
		}
		entries := make([]capturedSQLiteKeyEntry, 0, len(sp.Keys))
		for _, k := range sp.Keys {
			if v, ok := vals[k]; ok {
				entries = append(entries, capturedSQLiteKeyEntry{Key: k, Existed: true, Value: v})
			} else {
				entries = append(entries, capturedSQLiteKeyEntry{Key: k, Existed: false})
			}
		}
		sqlites = append(sqlites, capturedSnapshotSQLite{
			dbPath: dbPath, table: tbl, dbExisted: true, entries: entries,
		})
	}
	return sqlites
}

func (s *SwitchSafety) persistCapturedSnapshot(snapID, plat string, createdAt int64, files []capturedSnapshotFile, creds []capturedSnapshotCred, sqlites []capturedSnapshotSQLite) {
	snapDir := filepath.Join(s.SnapshotsDir(), snapID)
	if err := os.MkdirAll(snapDir, 0o700); err != nil {
		return
	}
	man := switchSnapshotManifest{
		ID:         snapID,
		Platform:   plat,
		CreatedAt:  createdAt,
		Files:      s.sealSnapshotFiles(snapDir, files),
		WinCreds:   s.sealSnapshotCreds(creds),
		SQLiteKeys: s.sealSnapshotSQLites(sqlites),
	}
	if len(man.Files) != len(files) || len(man.WinCreds) != len(creds) || len(man.SQLiteKeys) != len(sqlites) {
		return
	}
	encoded, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return
	}
	if persistence.AtomicWriteFile(filepath.Join(snapDir, "manifest.json"), encoded, 0o600) != nil {
		return
	}
	s.pruneSnapshots()
}

func (s *SwitchSafety) sealSnapshotFiles(snapDir string, files []capturedSnapshotFile) []switchSnapshotFile {
	out := make([]switchSnapshotFile, 0, len(files))
	for i, f := range files {
		if !f.existed {
			out = append(out, switchSnapshotFile{TargetPath: f.targetPath, Existed: false})
			continue
		}
		sealed, sealErr := s.env.SecretVault.Seal(base64.StdEncoding.EncodeToString(f.raw))
		if sealErr != nil {
			continue
		}
		bName := fmt.Sprintf("file_%d.enc", i)
		if persistence.AtomicWriteFile(filepath.Join(snapDir, bName), []byte(sealed), 0o600) == nil {
			out = append(out, switchSnapshotFile{
				TargetPath: f.targetPath, BackupName: bName, Existed: true, Encrypted: true,
			})
		}
	}
	return out
}

func (s *SwitchSafety) sealSnapshotCreds(creds []capturedSnapshotCred) []switchSnapshotCred {
	out := make([]switchSnapshotCred, 0, len(creds))
	for _, c := range creds {
		specCopy := c.spec
		if !c.existed {
			out = append(out, switchSnapshotCred{
				Spec:     &specCopy,
				Target:   specCopy.EffectiveWindowsTarget(),
				UserName: specCopy.EffectiveAccount(),
				Existed:  false,
			})
			continue
		}
		sealed, sealErr := s.env.SecretVault.Seal(base64.StdEncoding.EncodeToString(c.raw))
		if sealErr != nil {
			continue
		}
		out = append(out, switchSnapshotCred{
			Spec:       &specCopy,
			Target:     specCopy.EffectiveWindowsTarget(),
			UserName:   specCopy.EffectiveAccount(),
			Existed:    true,
			BlobSealed: sealed,
		})
	}
	return out
}

func (s *SwitchSafety) sealSnapshotSQLites(sqlites []capturedSnapshotSQLite) []switchSnapshotSQLiteKeys {
	out := make([]switchSnapshotSQLiteKeys, 0, len(sqlites))
	for _, sq := range sqlites {
		if !sq.dbExisted {
			out = append(out, switchSnapshotSQLiteKeys{
				DBPath: sq.dbPath, Table: sq.table, DBExisted: false,
			})
			continue
		}
		rawEntries, mErr := json.Marshal(sq.entries)
		if mErr != nil {
			continue
		}
		sealed, sealErr := s.env.SecretVault.Seal(string(rawEntries))
		if sealErr != nil {
			continue
		}
		out = append(out, switchSnapshotSQLiteKeys{
			DBPath: sq.dbPath, Table: sq.table, DBExisted: true, ValuesSealed: sealed,
		})
	}
	return out
}

func (s *SwitchSafety) pruneSnapshots() {
	dir := s.SnapshotsDir()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= maxSwitchSnapshots {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	list := make([]item, 0, len(entries))
	for _, de := range entries {
		if !de.IsDir() {
			continue
		}
		if info, iErr := de.Info(); iErr == nil {
			list = append(list, item{name: de.Name(), mod: info.ModTime()})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	for i := maxSwitchSnapshots; i < len(list); i++ {
		_ = os.RemoveAll(filepath.Join(dir, list[i].name))
	}
}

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

func (s *SwitchSafety) ListHistory(ctx context.Context, platformID string) ([]spi.SwitchHistoryEntry, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	return s.repo.ListSwitchHistory(ctx, platformID)
}

// RollbackSnapshot 原子恢复本机凭据文件与系统凭据，返回被回滚的平台 ID。
func (s *SwitchSafety) RollbackSnapshot(ctx context.Context, snapshotID string) (string, error) {
	cleanID := filepath.Base(strings.TrimSpace(snapshotID))
	if cleanID == "" || cleanID == "." || cleanID == ".." || strings.ContainsAny(cleanID, `/\`) {
		return "", fmt.Errorf("%s", i18n.T("ai.automation.snapInvalidID"))
	}
	if err := s.waitPendingID(ctx, cleanID); err != nil {
		return "", fmt.Errorf("%s", i18n.T("ai.automation.snapWaitErr", i18n.Vars{"err": err}))
	}
	snapDir := filepath.Join(s.SnapshotsDir(), cleanID)
	raw, err := os.ReadFile(filepath.Join(snapDir, "manifest.json"))
	if err != nil {
		return "", fmt.Errorf("%s", i18n.T("ai.automation.snapNotFound", i18n.Vars{"id": cleanID, "err": err}))
	}
	var man switchSnapshotManifest
	if err = json.Unmarshal(raw, &man); err != nil {
		return "", fmt.Errorf("%s", i18n.T("ai.automation.snapManifestCorrupt", i18n.Vars{"err": err}))
	}
	if err := s.restoreSnapshotFiles(snapDir, man.Files); err != nil {
		return "", err
	}
	if err := s.restoreSnapshotCreds(man.WinCreds); err != nil {
		return "", err
	}
	if err := s.restoreSnapshotSQLiteKeys(man.SQLiteKeys); err != nil {
		return "", err
	}
	s.RecordHistory(ctx, spi.SwitchHistoryEntry{
		Platform:      man.Platform,
		AccountLabel:  i18n.T("ai.automation.snapHistoryLabel", i18n.Vars{"id": cleanID}),
		Trigger:       "rollback",
		SnapshotID:    cleanID,
		WrittenTarget: i18n.T("ai.automation.snapHistoryTarget"),
		CreatedAt:     time.Now().UnixMilli(),
	})
	return man.Platform, nil
}

func (s *SwitchSafety) restoreSnapshotFiles(snapDir string, files []switchSnapshotFile) error {
	for _, f := range files {
		if !f.Existed {
			if err := os.Remove(f.TargetPath); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		data, rErr := os.ReadFile(filepath.Join(snapDir, f.BackupName))
		if rErr != nil {
			return fmt.Errorf("%s", i18n.T("ai.automation.snapReadFileErr", i18n.Vars{"name": f.BackupName, "err": rErr}))
		}
		if f.Encrypted {
			var decErr error
			data, decErr = s.decryptSnapshotBlob(f.BackupName, data)
			if decErr != nil {
				return decErr
			}
		}
		if wErr := persistence.AtomicWriteFile(f.TargetPath, data, 0o600); wErr != nil {
			return fmt.Errorf("%s", i18n.T("ai.automation.snapRestoreFileErr", i18n.Vars{"path": f.TargetPath, "err": wErr}))
		}
	}
	return nil
}

func (s *SwitchSafety) decryptSnapshotBlob(name string, data []byte) ([]byte, error) {
	if s.env == nil || s.env.SecretVault == nil {
		return nil, fmt.Errorf("%s", i18n.T("ai.automation.snapNoVaultForFile", i18n.Vars{"name": name}))
	}
	opened, oErr := s.env.SecretVault.Open(strings.TrimSpace(string(data)))
	if oErr != nil {
		return nil, fmt.Errorf("%s", i18n.T("ai.automation.snapDecryptFileErr", i18n.Vars{"name": name, "err": oErr}))
	}
	decoded, dErr := base64.StdEncoding.DecodeString(opened)
	if dErr != nil {
		return nil, fmt.Errorf("%s", i18n.T("ai.automation.snapParseFileErr", i18n.Vars{"name": name, "err": dErr}))
	}
	return decoded, nil
}

func (s *SwitchSafety) restoreSnapshotCreds(creds []switchSnapshotCred) error {
	if s.env == nil || s.env.CredStore == nil {
		return nil
	}
	for _, cred := range creds {
		spec := cred.effectiveSpec()
		if !cred.Existed {
			if err := s.env.CredStore.Delete(spec); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		if cred.BlobSealed == "" || s.env.SecretVault == nil {
			continue
		}
		opened, oErr := s.env.SecretVault.Open(cred.BlobSealed)
		if oErr != nil {
			return fmt.Errorf("%s", i18n.T("ai.automation.snapDecryptCredErr", i18n.Vars{"label": spec.DisplayLabel(), "err": oErr}))
		}
		blob, dErr := base64.StdEncoding.DecodeString(opened)
		if dErr != nil {
			continue
		}
		if wErr := s.env.CredStore.Write(spec, blob); wErr != nil {
			return fmt.Errorf("%s", i18n.T("ai.automation.snapRestoreCredErr", i18n.Vars{"label": spec.DisplayLabel(), "err": wErr}))
		}
	}
	return nil
}

func (s *SwitchSafety) restoreSnapshotSQLiteKeys(items []switchSnapshotSQLiteKeys) error {
	for _, sq := range items {
		if !sq.DBExisted || strings.TrimSpace(sq.ValuesSealed) == "" {
			continue
		}
		if s.env == nil || s.env.SecretVault == nil {
			return fmt.Errorf("%s", i18n.T("ai.automation.snapNoVaultForSQLite", i18n.Vars{"path": sq.DBPath}))
		}
		opened, oErr := s.env.SecretVault.Open(sq.ValuesSealed)
		if oErr != nil {
			return fmt.Errorf("%s", i18n.T("ai.automation.snapDecryptSQLiteErr", i18n.Vars{"path": sq.DBPath, "err": oErr}))
		}
		var entries []capturedSQLiteKeyEntry
		if uErr := json.Unmarshal([]byte(opened), &entries); uErr != nil {
			return fmt.Errorf("%s", i18n.T("ai.automation.snapParseSQLiteErr", i18n.Vars{"path": sq.DBPath, "err": uErr}))
		}
		updates := make(map[string]*string, len(entries))
		for _, ent := range entries {
			if !ent.Existed {
				updates[ent.Key] = nil
			} else {
				v := ent.Value
				updates[ent.Key] = &v
			}
		}
		if wErr := hostenv.WriteSQLiteItemTable(sq.DBPath, updates); wErr != nil {
			return fmt.Errorf("%s", i18n.T("ai.automation.snapRestoreSQLiteErr", i18n.Vars{"path": sq.DBPath, "err": wErr}))
		}
	}
	return nil
}

// EmitStage / EmitPhase / WaitSwitchCooldown 实现位于 switch_progress.go。
