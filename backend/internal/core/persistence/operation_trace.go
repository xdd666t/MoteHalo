package persistence

import (
	"context"
	"fmt"

	"motehalo/backend/internal/core/i18n"
)

// DefaultOperationTraceValues 定义平台壳与核心底座的轻量现场记忆键表。
// 各业务模块（codex / antigravity / systools 等）的私有键在各自 internal/feature/<id>/ 中自声明，
// 由 motehalo-cli arch gen-trace 同步至对应前端包并经 arch check 强制校验。
var DefaultOperationTraceValues = map[string]string{
	"shell.active_route":   "ai-overview",
	"shell.sidebar_mode":   "expanded",
	"shell.sidebar_hidden": "false",
	"shell.sidebar_width":  "",
	"shell.pinned_routes":  "ai-overview,codex,antigravity,workbuddy,systools,freebies",
	"shell.last_file_dir":  "",
	"shell.last_save_dir":  "",
	"toolbox.search_query": "",

	"settings.locale":         "zh-CN",
	"settings.theme_mode":     "system",
	"settings.accent_color":   "#2563EB",
	"settings.font_size":      "14",
	"settings.ui_scale":       "100",
	"settings.close_to_tray":  "true",
	"settings.active_tab":          "general",
	"settings.backup_sub_tab":      "webdav",
	"settings.diagnostics_level":   "ALL",
	"settings.diagnostics_query":   "",
	"settings.webdav_show_backups": "false",
	"settings.webdav_restore_mode": "merge",

	"updater.auto_check":       "true",
	"updater.skipped_version":  "",
	"updater.snoozed_versions": "",
}

// CoreNonPortableTraceKeys 标记仅限本机生效、不参与跨机同步的平台级轨迹键（如本机目录路径）。
var CoreNonPortableTraceKeys = []string{
	"shell.last_file_dir",
	"shell.last_save_dir",
}

func (s *Store) isNonPortableTraceKeyLocked(key string) bool {
	if _, ok := s.nonPortable[key]; ok {
		return true
	}
	for _, pfx := range s.nonPortablePrefixes {
		if matchDynamicTraceKey(key, pfx) {
			return true
		}
	}
	return false
}

// MigrateLegacyTraceKeys 在单个事务中原子执行历史旧键迁移与清理（仅写入合法键，并同步内存快照）。
func (s *Store) MigrateLegacyTraceKeys(
	ctx context.Context,
	plan func(raw map[string]string) (writes map[string]string, deletes []string),
	nowUnixMs int64,
) error {
	if s == nil || plan == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil || len(s.rawTrace) == 0 {
		return nil
	}
	rawCopy := make(map[string]string, len(s.rawTrace))
	for k, v := range s.rawTrace {
		rawCopy[k] = v
	}
	writes, deletes := plan(rawCopy)
	if len(writes) == 0 && len(deletes) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	validWrites := make(map[string]string, len(writes))
	if len(writes) > 0 {
		stmt, prepErr := tx.PrepareContext(ctx, `INSERT INTO operation_trace(key, value, updated_at) VALUES(?, ?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`)
		if prepErr != nil {
			return prepErr
		}
		defer stmt.Close()
		for k, v := range writes {
			if !s.isAllowedTraceKeyLocked(k) {
				continue
			}
			if _, execErr := stmt.ExecContext(ctx, k, v, nowUnixMs); execErr != nil {
				return fmt.Errorf("%s: %w", i18n.T("core.persistence.migrateTraceKeyFailed", k), execErr)
			}
			validWrites[k] = v
		}
	}
	for _, k := range deletes {
		if _, execErr := tx.ExecContext(ctx, `DELETE FROM operation_trace WHERE key = ?`, k); execErr != nil {
			return fmt.Errorf("%s: %w", i18n.T("core.persistence.deleteLegacyTraceKeyFailed", k), execErr)
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for k, v := range validWrites {
		s.trace[k] = v
		s.rawTrace[k] = v
	}
	for _, k := range deletes {
		delete(s.rawTrace, k)
		if _, isStatic := s.allowed[k]; !isStatic {
			delete(s.trace, k)
		}
	}
	return nil
}
