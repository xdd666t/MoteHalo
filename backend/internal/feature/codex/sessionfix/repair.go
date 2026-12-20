package sessionfix

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/codex/locales"
	"motehalo/backend/internal/feature/codex/proto"
)

const maxSessionProviderBackups = 5

// ErrSessionDBLocked 表示 Codex 会话数据库正被运行中的客户端进程占用。
var ErrSessionDBLocked = proto.LocalizedErr("codex.sfixDBLocked")

var repairMu sync.Mutex

// ProviderCount 记录会话库中各 model_provider 的用户会话分布。
type ProviderCount struct {
	Provider string `json:"provider"`
	Count    int    `json:"count"`
}

// Options 控制 Codex SQLite 与 rollout 会话提供商扫描、对齐与安全保护策略。
type Options struct {
	TargetProvider   string
	DryRun           bool
	BackupRoot       string
	BeforeWriteGuard func() error
}

// Result 描述扫描或修复后的统计结果与安全提示。
type Result struct {
	TargetProvider            string          `json:"targetProvider"`
	DryRun                    bool            `json:"dryRun"`
	ScannedDBs                int             `json:"scannedDbs"`
	UpdatedDBs                int             `json:"updatedDbs"`
	MismatchedThreads         int             `json:"mismatchedThreads"`
	MismatchedCatalog         int             `json:"mismatchedCatalog"`
	MismatchedRollouts        int             `json:"mismatchedRollouts"`
	UpdatedThreads            int             `json:"updatedThreads"`
	UpdatedCatalog            int             `json:"updatedCatalog"`
	UpdatedRollouts           int             `json:"updatedRollouts"`
	ProviderCounts            []ProviderCount `json:"providerCounts"`
	BackupDir                 string          `json:"backupDir,omitempty"`
	EncryptedContentCount     int             `json:"encryptedContentCount,omitempty"`
	EncryptedContentWarning   string          `json:"encryptedContentWarning,omitempty"`
	SkippedCompressedRollouts int             `json:"skippedCompressedRollouts,omitempty"`
	SkippedLockedDBs          int             `json:"skippedLockedDbs,omitempty"`
	SkippedUnusableDBs        int             `json:"skippedUnusableDbs,omitempty"`
}

// SyncAfterSwitchParams 统一封装切号/反代启停后的非阻断会话提供商对齐参数。
type SyncAfterSwitchParams struct {
	CodexHome       string
	WSLDir          string
	TargetProvider  string
	BackupRoot      string
	ClientStopped   bool
	IsClientRunning func() bool
}

// SyncAfterSwitch 在切号或反代启停后执行安全会话对齐：若客户端仍在运行则仅只读检测并给出提示，绝不强行写活库。
func SyncAfterSwitch(ctx context.Context, p SyncAfterSwitchParams) []string {
	var warns []string
	if !p.ClientStopped && p.IsClientRunning != nil && p.IsClientRunning() {
		if preview, err := Repair(ctx, p.CodexHome, Options{TargetProvider: p.TargetProvider, DryRun: true}); err == nil &&
			(preview.MismatchedThreads > 0 || preview.MismatchedCatalog > 0 || preview.MismatchedRollouts > 0) {
			warns = append(warns, i18n.T("codex.sfixRunningSkip"))
		}
		return warns
	}
	var guard func() error
	if p.IsClientRunning != nil {
		guard = func() error {
			if p.IsClientRunning() {
				return errors.New(i18n.T("codex.sfixClientRunningAbort"))
			}
			return nil
		}
	}
	if _, err := Repair(ctx, p.CodexHome, Options{
		TargetProvider:   p.TargetProvider,
		BackupRoot:       p.BackupRoot,
		BeforeWriteGuard: guard,
	}); err != nil {
		warns = append(warns, i18n.T("codex.sfixAutoAlignFailed", err.Error()))
	}
	if dir := strings.TrimSpace(p.WSLDir); dir != "" {
		if _, err := Repair(ctx, dir, Options{
			TargetProvider: p.TargetProvider,
			BackupRoot:     p.BackupRoot,
		}); err != nil {
			warns = append(warns, i18n.T("codex.sfixWSLAlignFailed", err.Error()))
		}
	}
	return warns
}

// BackupDir 返回默认会话修复备份根目录；dataDir 为空时不落盘备份。
func BackupDir(dataDir string) string {
	trimmed := strings.TrimSpace(dataDir)
	if trimmed == "" {
		return ""
	}
	return filepath.Join(trimmed, "backups", "codex-sessions")
}

// Repair 执行三阶段（全量只读扫描 → 全量 VACUUM 备份与写前守卫 → 事务提交 + 失败自动回滚）的会话提供商对齐。
func Repair(ctx context.Context, codexHome string, opts Options) (Result, error) {
	if !opts.DryRun {
		repairMu.Lock()
		defer repairMu.Unlock()
	}
	home := strings.TrimSpace(codexHome)
	target, err := resolveTargetModelProvider(home, opts.TargetProvider)
	if err != nil {
		return Result{}, err
	}
	res := Result{
		TargetProvider: target,
		DryRun:         opts.DryRun,
		ProviderCounts: []ProviderCount{},
	}
	if home == "" {
		return res, nil
	}

	plans, allRefs, countsByProvider, scanErr := scanAllDatabases(ctx, home, target, &res)
	res.ProviderCounts = sortProviderCounts(countsByProvider)
	if scanErr != nil {
		return res, scanErr
	}

	rolloutPlans, skippedZst, encByProvider, err := planRolloutPatches(home, allRefs, target)
	if err != nil {
		return res, err
	}
	res.MismatchedRollouts = len(rolloutPlans)
	res.SkippedCompressedRollouts = skippedZst
	res.EncryptedContentCount, res.EncryptedContentWarning = buildEncryptedContentWarning(encByProvider, target)

	if opts.DryRun || (len(plans) == 0 && len(rolloutPlans) == 0) {
		return res, nil
	}

	return applyRepairPlans(ctx, plans, rolloutPlans, target, opts, res)
}

func scanAllDatabases(
	ctx context.Context,
	home, target string,
	res *Result,
) ([]dbRepairPlan, []rolloutRef, map[string]int, error) {
	dbPaths := discoverSessionSQLiteDBs(home)
	counts := make(map[string]int)
	var writePlans []dbRepairPlan
	var allRefs []rolloutRef
	var firstLockedErr error

	for _, dbPath := range dbPaths {
		if ctx.Err() != nil {
			return nil, nil, counts, ctx.Err()
		}
		res.ScannedDBs++
		plan, err := scanSessionSQLiteDB(ctx, home, dbPath, target, counts)
		if err != nil {
			if errors.Is(err, ErrSessionDBLocked) {
				res.SkippedLockedDBs++
				if firstLockedErr == nil {
					firstLockedErr = err
				}
				continue
			}
			if isUnusableSQLiteError(err) {
				res.SkippedUnusableDBs++
				continue
			}
			return nil, nil, counts, err
		}
		res.MismatchedThreads += plan.mismatchedThreads
		res.MismatchedCatalog += plan.mismatchedCatalog
		allRefs = append(allRefs, plan.rolloutRefs...)
		if plan.needsWrite() {
			writePlans = append(writePlans, plan)
		}
	}
	return writePlans, allRefs, counts, firstLockedErr
}

func applyRepairPlans(
	ctx context.Context,
	dbPlans []dbRepairPlan,
	rolloutPlans []rolloutPatchPlan,
	target string,
	opts Options,
	res Result,
) (Result, error) {
	if opts.BeforeWriteGuard != nil {
		if err := opts.BeforeWriteGuard(); err != nil {
			return res, err
		}
	}

	backupDir, backedUpDBs, err := backupAllSQLitePlans(ctx, dbPlans, opts.BackupRoot)
	if err != nil {
		return res, err
	}
	res.BackupDir = backupDir

	if opts.BeforeWriteGuard != nil {
		if err := opts.BeforeWriteGuard(); err != nil {
			if backupDir != "" {
				_ = os.RemoveAll(backupDir)
				res.BackupDir = ""
			}
			return res, err
		}
	}

	var appliedRollouts []rolloutPatchPlan
	var appliedDBs []dbRepairPlan
	rollbackAll := func(cause error) (Result, error) {
		var rbErrs []string
		for i := len(appliedDBs) - 1; i >= 0; i-- {
			if bf := backedUpDBs[appliedDBs[i].dbPath]; bf != "" {
				if rErr := restoreSQLiteBackup(bf, appliedDBs[i].dbPath); rErr != nil {
					rbErrs = append(rbErrs, rErr.Error())
				}
			}
		}
		for i := len(appliedRollouts) - 1; i >= 0; i-- {
			if rErr := rollbackRolloutPatch(appliedRollouts[i]); rErr != nil {
				rbErrs = append(rbErrs, rErr.Error())
			}
		}
		if len(rbErrs) > 0 {
			return res, fmt.Errorf("%w%s", cause, i18n.T("codex.sfixRollbackPartialSuffix", strings.Join(rbErrs, "; ")))
		}
		return res, fmt.Errorf("%w%s", cause, i18n.T("codex.sfixRollbackAutoDoneSuffix"))
	}

	for _, rp := range rolloutPlans {
		if err := applyRolloutPatch(rp); err != nil {
			return rollbackAll(fmt.Errorf("%s: %w", i18n.T("codex.sfixPatchMetaFailed", filepath.Base(rp.path)), err))
		}
		appliedRollouts = append(appliedRollouts, rp)
		res.UpdatedRollouts++
	}
	for _, dp := range dbPlans {
		updT, updC, err := applySQLitePlan(ctx, dp, target)
		if err != nil {
			return rollbackAll(fmt.Errorf("%s: %w", i18n.T("codex.sfixUpdateDBFailed", filepath.Base(dp.dbPath)), err))
		}
		appliedDBs = append(appliedDBs, dp)
		if updT > 0 || updC > 0 {
			res.UpdatedDBs++
			res.UpdatedThreads += updT
			res.UpdatedCatalog += updC
		}
	}

	if backupDir != "" {
		pruneOldSessionBackups(opts.BackupRoot, maxSessionProviderBackups)
	}
	return res, nil
}

func backupAllSQLitePlans(ctx context.Context, plans []dbRepairPlan, backupRoot string) (string, map[string]string, error) {
	root := strings.TrimSpace(backupRoot)
	if len(plans) == 0 || root == "" {
		return "", nil, nil
	}
	dir, err := createSessionBackupDir(root)
	if err != nil {
		return "", nil, err
	}
	backedUp := make(map[string]string, len(plans))
	for _, plan := range plans {
		dest, err := backupSQLitePlan(ctx, plan, dir)
		if err != nil {
			_ = os.RemoveAll(dir)
			return "", nil, fmt.Errorf("%s: %w", i18n.T("codex.sfixBackupDBFailed", filepath.Base(plan.dbPath)), err)
		}
		backedUp[plan.dbPath] = dest
	}
	return dir, backedUp, nil
}

func resolveTargetModelProvider(codexHome, override string) (string, error) {
	target := strings.TrimSpace(override)
	if target == "" {
		if codexHome == "" {
			return proto.DefaultModelProviderID, nil
		}
		target = proto.ReadActiveModelProvider(filepath.Join(codexHome, "config.toml"))
	}
	if len(target) > 128 {
		return "", errors.New(i18n.T("codex.sfixProviderTooLong"))
	}
	for _, r := range target {
		if r < 0x20 || r == 0x7f {
			return "", errors.New(i18n.T("codex.sfixProviderControlChars"))
		}
	}
	return target, nil
}

func createSessionBackupDir(backupRoot string) (string, error) {
	var raw [3]byte
	_, _ = rand.Read(raw[:])
	name := time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(raw[:])
	dir := filepath.Join(backupRoot, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func sortProviderCounts(counts map[string]int) []ProviderCount {
	out := make([]ProviderCount, 0, len(counts))
	for provider, n := range counts {
		out = append(out, ProviderCount{Provider: provider, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Provider < out[j].Provider
	})
	return out
}

func buildEncryptedContentWarning(byProvider map[string]int, target string) (int, string) {
	total := 0
	var providers []string
	for p, n := range byProvider {
		if n > 0 && p != target {
			total += n
			providers = append(providers, p)
		}
	}
	if total == 0 {
		return 0, ""
	}
	sort.Strings(providers)
	return total, i18n.T("codex.sfixEncryptedWarning", total, strings.Join(providers, "、"))
}

func pruneOldSessionBackups(backupRoot string, keep int) {
	root := strings.TrimSpace(backupRoot)
	if root == "" || keep <= 0 {
		return
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, entry.Name())
		}
	}
	if len(dirs) <= keep {
		return
	}
	sort.Strings(dirs)
	for _, old := range dirs[:len(dirs)-keep] {
		_ = os.RemoveAll(filepath.Join(root, old))
	}
}
