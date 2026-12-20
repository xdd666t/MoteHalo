package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	maxCheckinLogRows    = 30
	maxWakeupHistoryRows = 80
)

func (r *Repository) ListCheckinLogs(ctx context.Context, platform string) ([]spi.CheckinLogRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rows, err := r.db.QueryContext(ctx, `SELECT record_json FROM ai_checkin_logs WHERE platform = ? ORDER BY created_at DESC LIMIT ?`, normPlatform(platform), maxCheckinLogRows)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.CheckinLogRecord, 0)
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) == nil {
			var rec spi.CheckinLogRecord
			if json.Unmarshal([]byte(raw), &rec) == nil {
				out = append(out, rec)
			}
		}
	}
	return out, rows.Err()
}

func (r *Repository) AppendCheckinLog(ctx context.Context, rec spi.CheckinLogRecord) error {
	rec.Platform = normPlatform(rec.Platform)
	if rec.ID == "" {
		rec.ID = "ck_" + spi.RandomHex(6)
	}
	if rec.CreatedAt == 0 {
		rec.CreatedAt = time.Now().UnixMilli()
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.db.ExecContext(ctx, `INSERT INTO ai_checkin_logs(id, platform, record_json, created_at) VALUES(?, ?, ?, ?)`, rec.ID, rec.Platform, string(raw), rec.CreatedAt)
	if err == nil {
		_, _ = r.db.ExecContext(ctx, `DELETE FROM ai_checkin_logs WHERE platform = ? AND id NOT IN (SELECT id FROM ai_checkin_logs WHERE platform = ? ORDER BY created_at DESC LIMIT ?)`, rec.Platform, rec.Platform, maxCheckinLogRows)
		r.bumpRevisionLocked(rec.Platform)
	}
	return err
}

func (r *Repository) ClearCheckinLogs(ctx context.Context, platform string) error {
	plat := normPlatform(platform)
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.db.ExecContext(ctx, `DELETE FROM ai_checkin_logs WHERE platform = ?`, plat)
	if err == nil {
		r.bumpRevisionLocked(plat)
	}
	return err
}

func (r *Repository) GetCheckinSchedule(ctx context.Context, platform string) (json.RawMessage, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var raw string
	err := r.db.QueryRowContext(ctx, `SELECT schedule_json FROM ai_checkin_schedules WHERE platform = ?`, normPlatform(platform)).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return json.RawMessage(raw), err
}

func (r *Repository) SaveCheckinSchedule(ctx context.Context, platform string, raw json.RawMessage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO ai_checkin_schedules(platform, schedule_json, updated_at) VALUES(?, ?, ?)
		ON CONFLICT(platform) DO UPDATE SET schedule_json=excluded.schedule_json, updated_at=excluded.updated_at
	`, normPlatform(platform), string(raw), time.Now().UnixMilli())
	return err
}

func (r *Repository) ListAllCheckinSchedules(ctx context.Context) map[string]json.RawMessage {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]json.RawMessage)
	rows, err := r.db.QueryContext(ctx, `SELECT platform, schedule_json FROM ai_checkin_schedules ORDER BY platform ASC`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p, raw string
		if rows.Scan(&p, &raw) == nil && strings.TrimSpace(p) != "" && strings.TrimSpace(raw) != "" {
			out[p] = json.RawMessage(raw)
		}
	}
	return out
}

func (r *Repository) DeleteCheckinSchedule(ctx context.Context, platform string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.db.ExecContext(ctx, `DELETE FROM ai_checkin_schedules WHERE platform = ?`, normPlatform(platform))
	return err
}

func (r *Repository) ListWakeupTasks(ctx context.Context, platform string) ([]spi.WakeupTask, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := normPlatform(platform)
	var (
		rows *sql.Rows
		err  error
	)
	if p == "" || p == "all" {
		rows, err = r.db.QueryContext(ctx, `SELECT task_json FROM ai_wakeup_tasks ORDER BY platform ASC, created_at ASC`)
	} else {
		rows, err = r.db.QueryContext(ctx, `SELECT task_json FROM ai_wakeup_tasks WHERE platform = ? ORDER BY created_at ASC`, p)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.WakeupTask, 0)
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) == nil {
			var t spi.WakeupTask
			if json.Unmarshal([]byte(raw), &t) == nil {
				out = append(out, t)
			}
		}
	}
	return out, rows.Err()
}

func (r *Repository) SaveWakeupTask(ctx context.Context, task spi.WakeupTask) error {
	task.Platform = normPlatform(task.Platform)
	if task.ID == "" {
		task.ID = "wk_" + spi.RandomHex(5)
	}
	if task.CreatedAt == 0 {
		task.CreatedAt = time.Now().UnixMilli()
	}
	raw, err := json.Marshal(task)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO ai_wakeup_tasks(id, platform, task_json, created_at) VALUES(?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET task_json=excluded.task_json
	`, task.ID, task.Platform, string(raw), task.CreatedAt)
	if err == nil {
		r.bumpRevisionLocked(task.Platform)
	}
	return err
}

func (r *Repository) DeleteWakeupTask(ctx context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var plat string
	_ = r.db.QueryRowContext(ctx, `SELECT platform FROM ai_wakeup_tasks WHERE id = ?`, strings.TrimSpace(id)).Scan(&plat)
	res, err := r.db.ExecContext(ctx, `DELETE FROM ai_wakeup_tasks WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return fmt.Errorf("%s", i18n.T("ai.store.wakeupNotFound", i18n.Vars{"id": id}))
	}
	r.bumpRevisionLocked(plat)
	return nil
}

func (r *Repository) AppendWakeupHistory(ctx context.Context, entry spi.WakeupHistoryEntry) error {
	entry.Platform = normPlatform(entry.Platform)
	if entry.ID == "" {
		entry.ID = "wkh_" + spi.RandomHex(6)
	}
	if entry.ExecutedAt == 0 {
		entry.ExecutedAt = time.Now().UnixMilli()
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.db.ExecContext(ctx, `INSERT INTO ai_wakeup_history(id, task_id, platform, entry_json, executed_at) VALUES(?, ?, ?, ?, ?)`, entry.ID, entry.TaskID, entry.Platform, string(raw), entry.ExecutedAt)
	if err == nil {
		_, _ = r.db.ExecContext(ctx, `DELETE FROM ai_wakeup_history WHERE id NOT IN (SELECT id FROM ai_wakeup_history ORDER BY executed_at DESC LIMIT ?)`, maxWakeupHistoryRows)
	}
	return err
}

func (r *Repository) ListWakeupHistory(ctx context.Context, platform string) ([]spi.WakeupHistoryEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := normPlatform(platform)
	var (
		rows *sql.Rows
		err  error
	)
	if p == "" || p == "all" {
		rows, err = r.db.QueryContext(ctx, `SELECT entry_json FROM ai_wakeup_history ORDER BY executed_at DESC LIMIT ?`, maxWakeupHistoryRows)
	} else {
		rows, err = r.db.QueryContext(ctx, `SELECT entry_json FROM ai_wakeup_history WHERE platform = ? ORDER BY executed_at DESC LIMIT ?`, p, maxWakeupHistoryRows)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.WakeupHistoryEntry, 0)
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) == nil {
			var e spi.WakeupHistoryEntry
			if json.Unmarshal([]byte(raw), &e) == nil {
				out = append(out, e)
			}
		}
	}
	return out, rows.Err()
}

// FinishWakeupTask 只回写本次执行结果，不重建已删除任务或覆盖用户修改。
func (r *Repository) FinishWakeupTask(ctx context.Context, t spi.WakeupTask) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.db.ExecContext(ctx, `UPDATE ai_wakeup_tasks SET task_json=json_set(task_json,'$.lastStatus',?,'$.lastSummary',?)
 WHERE id=? AND platform=? AND json_extract(task_json,'$.lastRunAt')=?`, t.LastStatus, t.LastSummary, t.ID, t.Platform, t.LastRunAt)
	if err == nil {
		r.bumpRevisionLocked(t.Platform)
	}
	return err
}

// LocalSwitchGuards 不进入平台设置、跨机同步或导出的账号数据。
func (r *Repository) LocalSwitchGuards(ctx context.Context) (map[string]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT platform,state FROM ai_local_switch_guard`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var p, s string
		if err := rows.Scan(&p, &s); err != nil {
			return nil, err
		}
		out[p] = s
	}
	return out, rows.Err()
}
func (r *Repository) SaveLocalSwitchGuard(ctx context.Context, plat, state string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO ai_local_switch_guard(platform,state) VALUES(?,?) ON CONFLICT(platform) DO UPDATE SET state=excluded.state`, plat, state)
	return err
}
