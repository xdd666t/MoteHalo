package safety

import (
	"context"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
)

const externalReboundWindowMs = 6 * 60 * 60 * 1000

// RecordExternalDrift 在后台对账发现客户端凭据被外部进程改写时写入 external_detected 审计历史并构造实时告警事件。
func (r *SwitchSafety) RecordExternalDrift(
	ctx context.Context,
	plat, displayName, fromID, toID string,
	accs []spi.StoredAccount,
	status spi.ClientStatus,
) spi.ExternalDriftEvent {
	nowMs := time.Now().UnixMilli()
	fromLabel := findAccountDisplayLabel(accs, fromID)
	toLabel := findAccountDisplayLabel(accs, toID)
	rebounded := r.isExternalRebound(ctx, plat, fromID, toID, nowMs)

	outcome := fmt.Sprintf("外部变更 · 客户端凭据由 %s 变为 %s", spi.NonEmptyOr(fromLabel, fromID), spi.NonEmptyOr(toLabel, toID))
	if rebounded {
		outcome = fmt.Sprintf("外部凭据回弹 · 客户端凭据由 %s 跳回 %s（疑似外部 IDE/ACP 进程刷新覆盖）", spi.NonEmptyOr(fromLabel, fromID), spi.NonEmptyOr(toLabel, toID))
	}

	var reasonParts []string
	if w := strings.TrimSpace(status.SyncWarning); w != "" {
		reasonParts = append(reasonParts, w)
	}
	if d := strings.TrimSpace(status.Detail); d != "" && !strings.Contains(status.SyncWarning, d) {
		reasonParts = append(reasonParts, d)
	}
	reason := strings.Join(reasonParts, "；")
	if reason == "" {
		reason = "后台对账检测到本机客户端凭据发生变化，非 MoteHalo 主动切号"
	}

	if r != nil && r.repo != nil {
		entry := spi.SwitchHistoryEntry{
			ID:            fmt.Sprintf("ext_%s_%d_%s", plat, nowMs, spi.RandomHex(3)),
			Platform:      plat,
			AccountID:     toID,
			AccountLabel:  spi.NonEmptyOr(toLabel, toID),
			Trigger:       "external_detected",
			Reason:        reason,
			Outcome:       outcome,
			WrittenTarget: strings.TrimSpace(status.CredentialPath),
			CanRollback:   false,
			CreatedAt:     nowMs,
		}
		_ = r.repo.AppendSwitchHistory(ctx, entry, "")
	}

	return spi.ExternalDriftEvent{
		Platform:      plat,
		DisplayName:   spi.NonEmptyOr(displayName, plat),
		FromAccountID: fromID,
		FromLabel:     spi.NonEmptyOr(fromLabel, fromID),
		ToAccountID:   toID,
		ToLabel:       spi.NonEmptyOr(toLabel, toID),
		Rebounded:     rebounded,
		SyncWarning:   strings.TrimSpace(status.SyncWarning),
		Detail:        strings.TrimSpace(status.Detail),
		DetectedAtMs:  nowMs,
	}
}

func (r *SwitchSafety) isExternalRebound(ctx context.Context, plat, fromID, toID string, nowMs int64) bool {
	if r == nil || r.repo == nil || fromID == "" || toID == "" {
		return false
	}
	hist, err := r.repo.ListSwitchHistory(ctx, plat)
	if err != nil || len(hist) == 0 {
		return false
	}
	var latestActive *spi.SwitchHistoryEntry
	for i := range hist {
		h := &hist[i]
		if h.Trigger == "external_detected" {
			continue
		}
		if latestActive == nil {
			latestActive = h
			if h.AccountID != fromID {
				return false
			}
			continue
		}
		if h.AccountID == toID && nowMs-latestActive.CreatedAt <= externalReboundWindowMs {
			return true
		}
	}
	return latestActive != nil && latestActive.AccountID == fromID && nowMs-latestActive.CreatedAt <= externalReboundWindowMs
}

func findAccountDisplayLabel(accs []spi.StoredAccount, id string) string {
	for _, a := range accs {
		if a.ID == id {
			return spi.NonEmptyOr(a.Identity, a.DisplayName)
		}
	}
	return ""
}
