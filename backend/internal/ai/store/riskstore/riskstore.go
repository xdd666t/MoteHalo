package riskstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/spi/risk"
	"motehalo/backend/internal/core/i18n"
)

const (
	riskEventCols         = `id, platform, account_id, kind, reason_code, summary, raw_detail, source, note, occurred_at, last_observed_at, resolved_at, duration_ms, updated_at`
	semanticDedupWindowMs = 90 * 1000
)

func scanEvent(scanner interface{ Scan(dest ...any) error }) (spi.AccountRiskEvent, error) {
	var ev spi.AccountRiskEvent
	err := scanner.Scan(
		&ev.ID, &ev.Platform, &ev.AccountID, &ev.Kind, &ev.ReasonCode,
		&ev.Summary, &ev.RawDetail, &ev.Source, &ev.Note,
		&ev.OccurredAt, &ev.LastObservedAt, &ev.ResolvedAt, &ev.DurationMs, &ev.UpdatedAt,
	)
	return ev, err
}

func normPlat(p string) string { return strings.ToLower(strings.TrimSpace(p)) }

func isNoiseAutoEvent(ev spi.AccountRiskEvent) bool {
	return ev.Source != spi.RiskSourceManual &&
		ev.Kind != spi.RiskKindManualNote &&
		risk.IsLocalEnvironmentNoise(ev.ReasonCode, ev.Summary, ev.RawDetail)
}

// ListEvents 按时间倒序返回单个账号的完整风控时间线。
func ListEvents(ctx context.Context, db *sql.DB, platform, accountID string, limit int) ([]spi.AccountRiskEvent, error) {
	if limit <= 0 || limit > spi.MaxLocalRiskEventsPerAccount {
		limit = spi.MaxLocalRiskEventsPerAccount
	}
	rows, err := db.QueryContext(
		ctx,
		`SELECT `+riskEventCols+` FROM ai_account_risk_events WHERE platform = ? AND account_id = ? ORDER BY occurred_at DESC, rowid DESC LIMIT ?`,
		normPlat(platform), strings.TrimSpace(accountID), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]spi.AccountRiskEvent, 0)
	for rows.Next() {
		ev, sErr := scanEvent(rows)
		if sErr != nil {
			return nil, sErr
		}
		if isNoiseAutoEvent(ev) {
			continue
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// ListPortableByAccount 按平台过滤查询每个账号最近 maxPerAccount 条精简同步风控事件。
func ListPortableByAccount(ctx context.Context, db *sql.DB, platformFilter string, maxPerAccount int, stripNote bool) (map[string][]spi.PortableRiskEvent, error) {
	if maxPerAccount <= 0 {
		maxPerAccount = spi.MaxSyncRiskEventsPerAccount
	}
	plat := normPlat(platformFilter)
	var (
		rows *sql.Rows
		err  error
	)
	if plat == "" || plat == "all" {
		rows, err = db.QueryContext(ctx, `SELECT `+riskEventCols+` FROM ai_account_risk_events ORDER BY platform ASC, account_id ASC, occurred_at DESC, rowid DESC`)
	} else {
		rows, err = db.QueryContext(ctx, `SELECT `+riskEventCols+` FROM ai_account_risk_events WHERE platform = ? ORDER BY account_id ASC, occurred_at DESC, rowid DESC`, plat)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string][]spi.PortableRiskEvent)
	for rows.Next() {
		ev, sErr := scanEvent(rows)
		if sErr != nil {
			return nil, sErr
		}
		if isNoiseAutoEvent(ev) {
			continue
		}
		key := ev.Platform + "\x00" + ev.AccountID
		if len(out[key]) >= maxPerAccount {
			continue
		}
		out[key] = append(out[key], risk.ToPortableEvent(ev, stripNote))
	}
	return out, rows.Err()
}

// SeedBaselineIfNeeded 为尚无任何时间线记录的存量异常账号补录 1 条首次观测基线节点（幂等）。
func SeedBaselineIfNeeded(ctx context.Context, db *sql.DB, platform, accountID string, sig risk.Signal, observedAt, nowMs int64) (bool, error) {
	if !sig.AtRisk {
		return false, nil
	}
	plat, aid := normPlat(platform), strings.TrimSpace(accountID)
	if plat == "" || aid == "" {
		return false, nil
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM ai_account_risk_events WHERE platform = ? AND account_id = ?`, plat, aid).Scan(&count); err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	if observedAt <= 0 || observedAt > nowMs {
		observedAt = nowMs
	}
	ev := spi.AccountRiskEvent{
		ID:             "rk_" + spi.RandomHex(6),
		Platform:       plat,
		AccountID:      aid,
		Kind:           sig.Kind,
		ReasonCode:     sig.ReasonCode,
		Summary:        risk.TruncateRunes(sig.Summary, spi.MaxSyncRiskSummaryRunes),
		RawDetail:      sig.RawDetail,
		Source:         spi.RiskSourceBaseline,
		OccurredAt:     observedAt,
		LastObservedAt: nowMs,
		UpdatedAt:      nowMs,
	}
	return true, insertEventExec(ctx, db, ev)
}

// RecordAutoTransition 捕获账号自动探测的状态跃迁：同态去重只更新观测时间，真实跃迁才新增节点。
func RecordAutoTransition(ctx context.Context, db *sql.DB, platform, accountID string, sig risk.Signal, nowMs int64) (bool, error) {
	plat, aid := normPlat(platform), strings.TrimSpace(accountID)
	if plat == "" || aid == "" {
		return false, nil
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	latest, hasLatest, err := getLatestAutoEvent(ctx, db, plat, aid)
	if err != nil {
		return false, err
	}
	if sig.AtRisk {
		return handleAtRiskTransition(ctx, db, plat, aid, latest, hasLatest, sig, nowMs)
	}
	return handleRecoveryTransition(ctx, db, plat, aid, latest, hasLatest, nowMs)
}

func handleAtRiskTransition(ctx context.Context, db *sql.DB, plat, aid string, latest spi.AccountRiskEvent, hasLatest bool, sig risk.Signal, nowMs int64) (bool, error) {
	openRisk := hasLatest && risk.IsEpisodeKind(latest.Kind) && latest.ResolvedAt == 0
	if openRisk && latest.Kind == sig.Kind && latest.ReasonCode == sig.ReasonCode {
		nextSummary := latest.Summary
		if nextSummary == "" {
			nextSummary = risk.TruncateRunes(sig.Summary, spi.MaxSyncRiskSummaryRunes)
		}
		nextRaw := latest.RawDetail
		if len(sig.RawDetail) > len(nextRaw) || nextRaw == "" {
			nextRaw = sig.RawDetail
		}
		_, err := db.ExecContext(
			ctx,
			`UPDATE ai_account_risk_events SET last_observed_at = ?, summary = ?, raw_detail = ?, updated_at = ? WHERE id = ?`,
			max(latest.LastObservedAt, nowMs), nextSummary, nextRaw, nowMs, latest.ID,
		)
		return false, err
	}
	if openRisk {
		if isNoiseAutoEvent(latest) {
			if _, err := db.ExecContext(ctx, `DELETE FROM ai_account_risk_events WHERE id = ?`, latest.ID); err != nil {
				return false, err
			}
		} else {
			dur := max(int64(0), nowMs-latest.OccurredAt)
			if _, err := db.ExecContext(
				ctx,
				`UPDATE ai_account_risk_events SET resolved_at = ?, duration_ms = ?, updated_at = ? WHERE id = ?`,
				nowMs, dur, nowMs, latest.ID,
			); err != nil {
				return false, err
			}
		}
	}
	ev := spi.AccountRiskEvent{
		ID:             "rk_" + spi.RandomHex(6),
		Platform:       plat,
		AccountID:      aid,
		Kind:           sig.Kind,
		ReasonCode:     sig.ReasonCode,
		Summary:        risk.TruncateRunes(sig.Summary, spi.MaxSyncRiskSummaryRunes),
		RawDetail:      sig.RawDetail,
		Source:         spi.RiskSourceAuto,
		OccurredAt:     nowMs,
		LastObservedAt: nowMs,
		UpdatedAt:      nowMs,
	}
	if err := insertEventExec(ctx, db, ev); err != nil {
		return false, err
	}
	_ = pruneOldEvents(ctx, db, plat, aid)
	return true, nil
}

func handleRecoveryTransition(ctx context.Context, db *sql.DB, plat, aid string, latest spi.AccountRiskEvent, hasLatest bool, nowMs int64) (bool, error) {
	openRisk := hasLatest && risk.IsEpisodeKind(latest.Kind) && latest.ResolvedAt == 0
	if !openRisk {
		return false, nil
	}
	if isNoiseAutoEvent(latest) {
		_, err := db.ExecContext(ctx, `DELETE FROM ai_account_risk_events WHERE id = ?`, latest.ID)
		return err == nil, err
	}
	dur := max(int64(0), nowMs-latest.OccurredAt)
	if _, err := db.ExecContext(
		ctx,
		`UPDATE ai_account_risk_events SET resolved_at = ?, duration_ms = ?, updated_at = ? WHERE id = ?`,
		nowMs, dur, nowMs, latest.ID,
	); err != nil {
		return false, err
	}
	summary := i18n.T("ai.store.riskRecovered")
	if latest.Kind == spi.RiskKindReauthRequired {
		summary = i18n.T("ai.store.riskReauthRecovered")
	} else if latest.Kind == spi.RiskKindBanned {
		summary = i18n.T("ai.store.riskBanRecovered")
	}
	rec := spi.AccountRiskEvent{
		ID:             "rk_" + spi.RandomHex(6),
		Platform:       plat,
		AccountID:      aid,
		Kind:           spi.RiskKindRecovered,
		ReasonCode:     latest.ReasonCode,
		Summary:        summary,
		Source:         spi.RiskSourceAuto,
		OccurredAt:     nowMs,
		LastObservedAt: nowMs,
		DurationMs:     dur,
		UpdatedAt:      nowMs,
	}
	if err := insertEventExec(ctx, db, rec); err != nil {
		return false, err
	}
	_ = pruneOldEvents(ctx, db, plat, aid)
	return true, nil
}

// AddManualEvent 允许用户手动补录风控、申诉解封经过或备注节点。
func AddManualEvent(ctx context.Context, db *sql.DB, in spi.AddAccountRiskEventInput, nowMs int64) (spi.AccountRiskEvent, error) {
	plat, aid := normPlat(in.Platform), strings.TrimSpace(in.AccountID)
	if plat == "" || aid == "" {
		return spi.AccountRiskEvent{}, errors.New(i18n.T("ai.store.riskMissingIDs"))
	}
	kind := normalizeManualKind(in.Kind)
	summary := risk.TruncateRunes(in.Summary, spi.MaxSyncRiskSummaryRunes)
	if summary == "" {
		return spi.AccountRiskEvent{}, errors.New(i18n.T("ai.store.riskSummaryRequired"))
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	occ := in.OccurredAt
	if occ <= 0 {
		occ = nowMs
	}
	ev := spi.AccountRiskEvent{
		ID:             "rk_" + spi.RandomHex(6),
		Platform:       plat,
		AccountID:      aid,
		Kind:           kind,
		ReasonCode:     strings.TrimSpace(in.ReasonCode),
		Summary:        summary,
		Source:         spi.RiskSourceManual,
		Note:           risk.TruncateRunes(in.Note, 240),
		OccurredAt:     occ,
		LastObservedAt: occ,
		UpdatedAt:      nowMs,
	}
	if err := insertEventExec(ctx, db, ev); err != nil {
		return spi.AccountRiskEvent{}, err
	}
	_ = pruneOldEvents(ctx, db, plat, aid)
	return ev, nil
}

// UpdateEventNote 更新任意时间线节点的个人备注文本。
func UpdateEventNote(ctx context.Context, db *sql.DB, platform, accountID, eventID, note string, nowMs int64) error {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	res, err := db.ExecContext(
		ctx,
		`UPDATE ai_account_risk_events SET note = ?, updated_at = ? WHERE id = ? AND platform = ? AND account_id = ?`,
		risk.TruncateRunes(note, 240), nowMs, strings.TrimSpace(eventID), normPlat(platform), strings.TrimSpace(accountID),
	)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return fmt.Errorf("%s", i18n.T("ai.store.riskNotFound", i18n.Vars{"id": eventID}))
	}
	return nil
}

// DeleteManualEvent 仅允许删除用户手动补录的时间线节点，保护自动捕获历史不被误删。
func DeleteManualEvent(ctx context.Context, db *sql.DB, platform, accountID, eventID string) error {
	res, err := db.ExecContext(
		ctx,
		`DELETE FROM ai_account_risk_events WHERE id = ? AND platform = ? AND account_id = ? AND source = ?`,
		strings.TrimSpace(eventID), normPlat(platform), strings.TrimSpace(accountID), spi.RiskSourceManual,
	)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return errors.New(i18n.T("ai.store.riskManualOnlyDelete"))
	}
	return nil
}

// MergeSyncedEvents 在跨机同步或备份恢复时合并账号风控时间线：replace 覆盖，merge 按 ID 与语义窗口取并集不丢史。
func MergeSyncedEvents(ctx context.Context, db *sql.DB, platform, accountID string, incoming []spi.PortableRiskEvent, replace bool) error {
	plat, aid := normPlat(platform), strings.TrimSpace(accountID)
	if plat == "" || aid == "" {
		return nil
	}
	if replace {
		if _, err := db.ExecContext(ctx, `DELETE FROM ai_account_risk_events WHERE platform = ? AND account_id = ?`, plat, aid); err != nil {
			return err
		}
	}
	if len(incoming) == 0 {
		return nil
	}
	localList, err := ListEvents(ctx, db, plat, aid, spi.MaxLocalRiskEventsPerAccount)
	if err != nil {
		return err
	}
	byID := make(map[string]spi.AccountRiskEvent, len(localList))
	for _, ev := range localList {
		byID[ev.ID] = ev
	}
	for _, inc := range incoming {
		if err = mergeOneSyncedEvent(ctx, db, plat, aid, inc, byID, &localList); err != nil {
			return err
		}
	}
	return pruneOldEvents(ctx, db, plat, aid)
}

func mergeOneSyncedEvent(
	ctx context.Context,
	db *sql.DB,
	plat, aid string,
	inc spi.PortableRiskEvent,
	byID map[string]spi.AccountRiskEvent,
	localList *[]spi.AccountRiskEvent,
) error {
	cleanID := strings.TrimSpace(inc.ID)
	if cleanID == "" || strings.TrimSpace(inc.Kind) == "" || inc.OccurredAt <= 0 {
		return nil
	}
	if inc.Source != spi.RiskSourceManual && inc.Kind != spi.RiskKindManualNote && risk.IsLocalEnvironmentNoise(inc.ReasonCode, inc.Summary) {
		return nil
	}
	if existing, ok := byID[cleanID]; ok {
		return updateMergedExisting(ctx, db, existing, inc)
	}
	if match, ok := findSemanticDuplicate(*localList, inc); ok {
		return updateMergedExisting(ctx, db, match, inc)
	}
	ev := spi.AccountRiskEvent{
		ID:             cleanID,
		Platform:       plat,
		AccountID:      aid,
		Kind:           strings.TrimSpace(inc.Kind),
		ReasonCode:     strings.TrimSpace(inc.ReasonCode),
		Summary:        risk.TruncateRunes(inc.Summary, spi.MaxSyncRiskSummaryRunes),
		Source:         spi.NonEmptyOr(inc.Source, spi.RiskSourceAuto),
		Note:           risk.TruncateRunes(inc.Note, 240),
		OccurredAt:     inc.OccurredAt,
		LastObservedAt: max(inc.OccurredAt, inc.LastObservedAt),
		ResolvedAt:     inc.ResolvedAt,
		UpdatedAt:      max(inc.OccurredAt, inc.UpdatedAt),
	}
	if ev.ResolvedAt > ev.OccurredAt {
		ev.DurationMs = ev.ResolvedAt - ev.OccurredAt
	}
	if err := insertEventExec(ctx, db, ev); err != nil {
		return err
	}
	byID[ev.ID] = ev
	*localList = append(*localList, ev)
	return nil
}

func findSemanticDuplicate(localList []spi.AccountRiskEvent, inc spi.PortableRiskEvent) (spi.AccountRiskEvent, bool) {
	if inc.Source == spi.RiskSourceManual {
		return spi.AccountRiskEvent{}, false
	}
	for _, loc := range localList {
		if loc.Source == spi.RiskSourceManual || loc.Kind != inc.Kind || loc.ReasonCode != inc.ReasonCode {
			continue
		}
		lo, hi := min(loc.OccurredAt, inc.OccurredAt), max(loc.OccurredAt, inc.OccurredAt)
		if hi-lo > semanticDedupWindowMs {
			continue
		}
		if hasInterveningTransition(localList, loc.ID, lo, hi, inc.Kind) {
			continue
		}
		return loc, true
	}
	return spi.AccountRiskEvent{}, false
}

func hasInterveningTransition(localList []spi.AccountRiskEvent, skipID string, lo, hi int64, kind string) bool {
	for _, other := range localList {
		if other.ID == skipID || other.Source == spi.RiskSourceManual || other.Kind == kind {
			continue
		}
		if other.OccurredAt > lo && other.OccurredAt < hi {
			return true
		}
	}
	return false
}

func updateMergedExisting(ctx context.Context, db *sql.DB, existing spi.AccountRiskEvent, inc spi.PortableRiskEvent) error {
	nextNote := existing.Note
	if inc.UpdatedAt > existing.UpdatedAt && strings.TrimSpace(inc.Note) != "" {
		nextNote = risk.TruncateRunes(inc.Note, 240)
	} else if nextNote == "" && strings.TrimSpace(inc.Note) != "" {
		nextNote = risk.TruncateRunes(inc.Note, 240)
	}
	nextObs := max(existing.LastObservedAt, inc.LastObservedAt)
	nextRes := max(existing.ResolvedAt, inc.ResolvedAt)
	nextDur := existing.DurationMs
	if nextRes > existing.OccurredAt {
		nextDur = nextRes - existing.OccurredAt
	}
	nextUpd := max(existing.UpdatedAt, inc.UpdatedAt)
	_, err := db.ExecContext(
		ctx,
		`UPDATE ai_account_risk_events SET note = ?, last_observed_at = ?, resolved_at = ?, duration_ms = ?, updated_at = ? WHERE id = ?`,
		nextNote, nextObs, nextRes, nextDur, nextUpd, existing.ID,
	)
	return err
}

func getLatestAutoEvent(ctx context.Context, db *sql.DB, plat, aid string) (spi.AccountRiskEvent, bool, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT `+riskEventCols+` FROM ai_account_risk_events WHERE platform = ? AND account_id = ? AND source != ? AND kind != ? ORDER BY occurred_at DESC, rowid DESC LIMIT 1`,
		plat, aid, spi.RiskSourceManual, spi.RiskKindManualNote,
	)
	ev, err := scanEvent(row)
	if err == sql.ErrNoRows {
		return spi.AccountRiskEvent{}, false, nil
	}
	if err != nil {
		return spi.AccountRiskEvent{}, false, err
	}
	return ev, true, nil
}

func insertEventExec(ctx context.Context, db *sql.DB, ev spi.AccountRiskEvent) error {
	_, err := db.ExecContext(
		ctx,
		`INSERT INTO ai_account_risk_events (`+riskEventCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.Platform, ev.AccountID, ev.Kind, ev.ReasonCode,
		ev.Summary, ev.RawDetail, ev.Source, ev.Note,
		ev.OccurredAt, ev.LastObservedAt, ev.ResolvedAt, ev.DurationMs, ev.UpdatedAt,
	)
	return err
}

func pruneOldEvents(ctx context.Context, db *sql.DB, plat, aid string) error {
	_, err := db.ExecContext(
		ctx,
		`DELETE FROM ai_account_risk_events WHERE platform = ? AND account_id = ? AND id NOT IN (SELECT id FROM ai_account_risk_events WHERE platform = ? AND account_id = ? ORDER BY occurred_at DESC, rowid DESC LIMIT ?)`,
		plat, aid, plat, aid, spi.MaxLocalRiskEventsPerAccount,
	)
	return err
}

func normalizeManualKind(kind string) string {
	switch strings.TrimSpace(kind) {
	case spi.RiskKindTriggered, spi.RiskKindBanned, spi.RiskKindReauthRequired, spi.RiskKindRecovered, spi.RiskKindManualNote:
		return strings.TrimSpace(kind)
	default:
		return spi.RiskKindManualNote
	}
}
