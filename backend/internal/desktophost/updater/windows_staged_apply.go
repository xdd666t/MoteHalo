package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	stagedUpdateDirName      = "staged-update"
	stagedApplyPrefix        = "apply-"
	stagedDownloadPrefix     = "dl-"
	stagedHelperExeName      = "motehalo-update-helper.exe"
	stagedJobFileName        = "job.json"
	stagedApplyLogName       = "apply.log"
	stagedParentWaitTimeout  = 30 * time.Second
	stagedHandleReleaseGrace = 250 * time.Millisecond
)

// StagedUpdateJob 描述退出后替换助手执行的受控更新作业，仅允许将已验签暂存目录替换进目标安装目录。
type StagedUpdateJob struct {
	ParentPID        int      `json:"parentPid"`
	TargetDir        string   `json:"targetDir"`
	StagedAppDir     string   `json:"stagedAppDir"`
	WorkDir          string   `json:"workDir"`
	RelaunchExe      string   `json:"relaunchExe"`
	RelaunchArgs     []string `json:"relaunchArgs,omitempty"`
	RelaunchDir      string   `json:"relaunchDir,omitempty"`
	SkipRelaunch     bool     `json:"skipRelaunch,omitempty"`
	Elevated         bool     `json:"elevated,omitempty"`
	ElevationRetried bool     `json:"elevationRetried,omitempty"`
	LogPath          string   `json:"logPath,omitempty"`
}

type windowsStagedSession struct {
	workDir   string
	helperExe string
	jobPath   string
	job       StagedUpdateJob
}

// stagedUpdateRootDir 返回当前用户专属且始终可写的暂存根目录（优先 %LOCALAPPDATA%\MoteHalo\staged-update）。
func stagedUpdateRootDir() (string, error) {
	if base, err := os.UserCacheDir(); err == nil && strings.TrimSpace(base) != "" {
		dir := filepath.Join(base, "MoteHalo", stagedUpdateDirName)
		if mkErr := os.MkdirAll(dir, 0o755); mkErr == nil {
			return dir, nil
		}
	}
	dir := filepath.Join(os.TempDir(), "MoteHalo", stagedUpdateDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// isReplaceLockOrPermissionError 识别 Windows 原地热更新中因文件锁定、杀软拦截、只读或目录权限不足导致的替换失败。
func isReplaceLockOrPermissionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) || isWindowsLockOrPermErrno(err) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"access is denied",
		"permission denied",
		"being used by another process",
		"sharing violation",
		"cannot write next to the app",
		"read-only",
		"readonly",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func validateStagedUpdateJob(job StagedUpdateJob) error {
	if strings.TrimSpace(job.TargetDir) == "" || !filepath.IsAbs(job.TargetDir) {
		return errors.New(i18n.T("desktop_updater.staged.invalidTargetDir"))
	}
	if strings.TrimSpace(job.StagedAppDir) == "" || !filepath.IsAbs(job.StagedAppDir) {
		return errors.New(i18n.T("desktop_updater.staged.invalidStagedDir"))
	}
	cleanTarget := filepath.Clean(job.TargetDir)
	cleanStaged := filepath.Clean(job.StagedAppDir)
	if cleanTarget == filepath.Dir(cleanTarget) || cleanStaged == filepath.Dir(cleanStaged) {
		return errors.New(i18n.T("desktop_updater.staged.rootRefused"))
	}
	if strings.EqualFold(cleanTarget, cleanStaged) {
		return errors.New(i18n.T("desktop_updater.staged.sameDirRefused"))
	}
	if err := validateStagedRelaunchExe(cleanTarget, job); err != nil {
		return err
	}
	return validateDirExistsNoSymlink(cleanStaged, i18n.T("desktop_updater.staged.stagedDirLabel"))
}

func validateStagedRelaunchExe(cleanTarget string, job StagedUpdateJob) error {
	if job.SkipRelaunch {
		return nil
	}
	if strings.TrimSpace(job.RelaunchExe) == "" || !filepath.IsAbs(job.RelaunchExe) {
		return errors.New(i18n.T("desktop_updater.staged.invalidRelaunchExe"))
	}
	cleanExe := filepath.Clean(job.RelaunchExe)
	if !strings.EqualFold(filepath.Clean(filepath.Dir(cleanExe)), cleanTarget) {
		return errors.New(i18n.T("desktop_updater.staged.outsideRelaunchRefused"))
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(cleanExe), ".exe") {
		return errors.New(i18n.T("desktop_updater.staged.winExeRequired"))
	}
	return nil
}

func validateDirExistsNoSymlink(dir, label string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf(i18n.T("desktop_updater.staged.dirUnreadable"), label, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf(i18n.T("desktop_updater.staged.dirMustBeReal"), label)
	}
	return nil
}

// ExecuteStagedUpdateJobFile 由独立外部 helper 进程调用（--apply-staged-update），
// 等待旧版本进程完全退出后执行原子替换并重新拉起新版本应用。
func ExecuteStagedUpdateJobFile(jobPath string) error {
	raw, err := os.ReadFile(strings.TrimSpace(jobPath))
	if err != nil {
		return fmt.Errorf(i18n.T("desktop_updater.staged.readJobFailed"), err)
	}
	var job StagedUpdateJob
	if err := json.Unmarshal(raw, &job); err != nil {
		return fmt.Errorf(i18n.T("desktop_updater.staged.parseJobFailed"), err)
	}
	if err := validateStagedUpdateJob(job); err != nil {
		writeStagedApplyLog(job.LogPath, i18n.T("desktop_updater.staged.logValidateFailed"), err)
		return err
	}
	writeStagedApplyLog(job.LogPath, i18n.T("desktop_updater.staged.logStart"), job.ParentPID, job.TargetDir, job.Elevated)

	waitForProcessExit(job.ParentPID, stagedParentWaitTimeout)
	if job.ParentPID > 0 && job.ParentPID != os.Getpid() {
		time.Sleep(stagedHandleReleaseGrace)
	}

	if err := applyStagedEntries(job.StagedAppDir, job.TargetDir); err != nil {
		if handled, retryErr := maybeRelayWithElevation(jobPath, job, err); handled {
			return retryErr
		}
		writeStagedApplyLog(job.LogPath, i18n.T("desktop_updater.staged.logApplyFailed"), err)
		relaunchAfterFailure(job)
		return err
	}

	writeStagedApplyLog(job.LogPath, "%s", i18n.T("desktop_updater.staged.logApplySucceeded"))
	if !job.SkipRelaunch {
		workDir := strings.TrimSpace(job.RelaunchDir)
		if workDir == "" {
			workDir = job.TargetDir
		}
		if err := launchRelaunchExe(job.RelaunchExe, job.RelaunchArgs, workDir, job.Elevated); err != nil {
			writeStagedApplyLog(job.LogPath, i18n.T("desktop_updater.staged.logRelaunchFailed"), err)
			return err
		}
	}
	return nil
}

func maybeRelayWithElevation(jobPath string, job StagedUpdateJob, applyErr error) (bool, error) {
	if runtime.GOOS != "windows" || job.ElevationRetried || isCurrentProcessElevated() {
		return false, nil
	}
	if !isReplaceLockOrPermissionError(applyErr) {
		return false, nil
	}
	helperExe, err := os.Executable()
	if err != nil || strings.TrimSpace(helperExe) == "" {
		return false, nil
	}
	job.ParentPID = os.Getpid()
	job.Elevated = true
	job.ElevationRetried = true
	raw, err := json.Marshal(job)
	if err != nil {
		return false, nil
	}
	if err := persistence.AtomicWriteFile(jobPath, raw, 0o600); err != nil {
		return false, nil
	}
	writeStagedApplyLog(job.LogPath, i18n.T("desktop_updater.staged.logElevationRelay"), applyErr)
	if err := launchStagedHelper(helperExe, jobPath, true); err != nil {
		writeStagedApplyLog(job.LogPath, i18n.T("desktop_updater.staged.logElevationFailed"), err)
		relaunchAfterFailure(job)
		return true, err
	}
	return true, nil
}

func relaunchAfterFailure(job StagedUpdateJob) {
	if job.SkipRelaunch {
		return
	}
	if _, err := os.Stat(job.RelaunchExe); err != nil {
		return
	}
	workDir := strings.TrimSpace(job.RelaunchDir)
	if workDir == "" {
		workDir = job.TargetDir
	}
	_ = launchRelaunchExe(job.RelaunchExe, job.RelaunchArgs, workDir, job.Elevated)
}

func applyStagedEntries(stagedAppDir, targetDir string) error {
	entries, err := os.ReadDir(stagedAppDir)
	if err != nil {
		return fmt.Errorf(i18n.T("desktop_updater.staged.readStagedDirFailed"), err)
	}
	if len(entries) == 0 {
		return errors.New(i18n.T("desktop_updater.staged.emptyStagedDir"))
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}

	suffix := ".old-" + strconv.Itoa(os.Getpid())
	var moved [][2]string
	var placed []string
	rollback := func() {
		for i := len(placed) - 1; i >= 0; i-- {
			_ = clearReadOnlyRecursive(placed[i])
			_ = os.RemoveAll(placed[i])
		}
		for i := len(moved) - 1; i >= 0; i-- {
			_ = clearReadOnlyRecursive(moved[i][0])
			_ = os.RemoveAll(moved[i][0])
			_ = renameWithRetry(moved[i][1], moved[i][0], 6)
		}
	}

	for _, e := range entries {
		name := e.Name()
		src := filepath.Join(stagedAppDir, name)
		dst := filepath.Join(targetDir, name)
		if _, statErr := os.Lstat(dst); statErr == nil {
			_ = clearReadOnlyRecursive(dst)
			aside := filepath.Join(targetDir, "."+name+suffix)
			_ = os.RemoveAll(aside)
			if err := renameWithRetry(dst, aside, 20); err != nil {
				rollback()
				return fmt.Errorf(i18n.T("desktop_updater.staged.replaceEntryFailed"), name, err)
			}
			moved = append(moved, [2]string{dst, aside})
		}
		if err := moveEntryIntoTarget(src, targetDir, name, suffix); err != nil {
			rollback()
			return fmt.Errorf(i18n.T("desktop_updater.staged.writeEntryFailed"), name, err)
		}
		placed = append(placed, dst)
	}

	for _, m := range moved {
		_ = clearReadOnlyRecursive(m[1])
		_ = removeAllWithRetry(m[1], 3)
	}
	return nil
}

func moveEntryIntoTarget(src, targetDir, name, suffix string) error {
	dst := filepath.Join(targetDir, name)
	if err := renameWithRetry(src, dst, 6); err == nil {
		return nil
	}
	// 跨盘符（如 C:\Users\... -> D:\APP\MoteHalo）无法直接 os.Rename：
	// 先复制到目标同目录隐藏临时节点，关闭全部句柄后再同盘原子重命名。
	tmpDst := filepath.Join(targetDir, "."+name+".new"+suffix)
	_ = os.RemoveAll(tmpDst)
	if err := copyPathRecursive(src, tmpDst); err != nil {
		_ = os.RemoveAll(tmpDst)
		return err
	}
	if err := renameWithRetry(tmpDst, dst, 10); err != nil {
		_ = os.RemoveAll(tmpDst)
		return err
	}
	return nil
}

func renameWithRetry(from, to string, attempts int) error {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := os.Rename(from, to); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if !isReplaceLockOrPermissionError(lastErr) {
			return lastErr
		}
		if i+1 < attempts {
			delay := time.Duration(i+1) * 100 * time.Millisecond
			if delay > 500*time.Millisecond {
				delay = 500 * time.Millisecond
			}
			time.Sleep(delay)
		}
	}
	return lastErr
}

func copyPathRecursive(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	}
	if !info.IsDir() {
		return copyFileAtomic(src, dst, info.Mode().Perm())
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(curr string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, curr)
		if err != nil || rel == "." {
			return err
		}
		outPath := filepath.Join(dst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(curr)
			if err != nil {
				return err
			}
			return os.Symlink(link, outPath)
		}
		if d.IsDir() {
			return os.MkdirAll(outPath, 0o755)
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		return copyFileAtomic(curr, outPath, fi.Mode().Perm())
	})
}

func copyFileAtomic(src, dst string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm|0o200)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	return nil
}

func prepareStagedWindowsSession(exePath, archivePath string, m updateManifest, pubBytes []byte) (*windowsStagedSession, error) {
	resolvedExe := strings.TrimSpace(exePath)
	if realExe, err := filepath.EvalSymlinks(resolvedExe); err == nil && strings.TrimSpace(realExe) != "" {
		resolvedExe = realExe
	}
	targetDir := resolveUpdateTargetDir(resolvedExe)
	if targetDir == "" {
		return nil, errors.New(i18n.T("desktop_updater.staged.locateInstallDirFailed"))
	}

	rootDir, err := stagedUpdateRootDir()
	if err != nil {
		return nil, fmt.Errorf(i18n.T("desktop_updater.staged.createRootFailed"), err)
	}
	workDir, err := os.MkdirTemp(rootDir, stagedApplyPrefix)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("desktop_updater.staged.createWorkDirFailed"), err)
	}

	cleanupOnFail := true
	defer func() {
		if cleanupOnFail {
			_ = os.RemoveAll(workDir)
		}
	}()

	if err := verifyArchiveFile(archivePath, m.Size, m.Signature, pubBytes); err != nil {
		return nil, err
	}

	stagedAppDir := filepath.Join(workDir, "app")
	if err := extractVerifiedTarGz(archivePath, stagedAppDir); err != nil {
		return nil, err
	}

	helperExe := filepath.Join(workDir, stagedHelperExeName)
	if err := copyFileAtomic(resolvedExe, helperExe, 0o755); err != nil {
		return nil, fmt.Errorf(i18n.T("desktop_updater.staged.prepareHelperFailed"), err)
	}

	job := StagedUpdateJob{
		ParentPID:    os.Getpid(),
		TargetDir:    targetDir,
		StagedAppDir: stagedAppDir,
		WorkDir:      workDir,
		RelaunchExe:  resolvedExe,
		RelaunchArgs: append([]string(nil), os.Args[1:]...),
		RelaunchDir:  targetDir,
		LogPath:      filepath.Join(workDir, stagedApplyLogName),
	}
	jobPath := filepath.Join(workDir, stagedJobFileName)
	rawJob, err := json.Marshal(job)
	if err != nil {
		return nil, err
	}
	if err := persistence.AtomicWriteFile(jobPath, rawJob, 0o600); err != nil {
		return nil, err
	}

	cleanupOnFail = false
	return &windowsStagedSession{
		workDir:   workDir,
		helperExe: helperExe,
		jobPath:   jobPath,
		job:       job,
	}, nil
}

func writeStagedApplyLog(logPath, format string, args ...any) {
	if strings.TrimSpace(logPath) == "" {
		return
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	line := fmt.Sprintf("[%s] %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, args...))
	_, _ = f.WriteString(line)
	_ = f.Close()
}

func (p *mygoUpdateProvider) stageWindowsUpdateFallback(
	ctx context.Context,
	src *publicUpdateSource,
	onProgress func(downloaded, total int64),
) error {
	pub, err := parseUpdatePublicKey(updatePublicKey)
	if err != nil {
		return err
	}
	m := src.lastManifestSnapshot()
	if strings.TrimSpace(m.URL) == "" || m.Size <= 0 || strings.TrimSpace(m.Signature) == "" {
		return fmt.Errorf("%s", i18n.T("desktop_updater.staged.manifestNoSig"))
	}
	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		return fmt.Errorf(i18n.T("desktop_updater.staged.locateExeFailed"), err)
	}
	archivePath, tempDownload, err := resolveVerifiedArchiveForStaging(ctx, src, m, pub, onProgress)
	if err != nil {
		return err
	}
	if tempDownload != "" {
		defer func() { _ = os.Remove(tempDownload) }()
	}
	sess, err := prepareStagedWindowsSession(exePath, archivePath, m, pub)
	if err != nil {
		return err
	}
	p.replaceWindowsStaged(sess)
	return nil
}

func resolveVerifiedArchiveForStaging(
	ctx context.Context,
	src *publicUpdateSource,
	m updateManifest,
	pub []byte,
	onProgress func(downloaded, total int64),
) (archivePath string, cleanupPath string, err error) {
	if cached := src.takeCachedArchive(); cached != "" {
		if verifyArchiveFile(cached, m.Size, m.Signature, pub) == nil {
			return cached, cached, nil
		}
		_ = os.Remove(cached)
	}
	rootDir, err := stagedUpdateRootDir()
	if err != nil {
		return "", "", err
	}
	dlFile, err := os.CreateTemp(rootDir, stagedDownloadPrefix+"*.tar.gz")
	if err != nil {
		return "", "", err
	}
	dlPath := dlFile.Name()
	_ = dlFile.Close()
	if err := downloadAndVerifyArchive(ctx, src.openDirect, m, pub, dlPath, onProgress); err != nil {
		_ = os.Remove(dlPath)
		return "", "", err
	}
	return dlPath, dlPath, nil
}
