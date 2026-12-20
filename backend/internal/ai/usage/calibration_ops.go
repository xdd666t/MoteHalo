package usage

import (
	"context"
	"errors"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

// GetWeeklyBudgetHistory 返回指定平台（及可选账号）的历史周额记录与官方暗改事件。
func (e *Engine) GetWeeklyBudgetHistory(_ context.Context, platformID, accountKey string) (spi.WeeklyBudgetHistoryResult, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, _, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.WeeklyBudgetHistoryResult{}, err
	}
	cc := spi.ResolveCapabilities(plug).Usage.Calibration
	ok := cc != nil
	if !ok {
		return spi.WeeklyBudgetHistoryResult{
			Platform:       plat,
			AccountKey:     spi.NonEmptyOr(strings.ToLower(strings.TrimSpace(accountKey)), "all"),
			Entries:        []spi.WeeklyBudgetHistoryEntry{},
			OfficialShifts: []spi.OfficialQuotaShiftEvent{},
		}, nil
	}
	return cc.GetWeeklyBudgetHistory(accountKey), nil
}

// ResetAccountCalibration 重置指定账号的已学习周额校准记忆，并立即用本机历史日志重新评估。
func (e *Engine) ResetAccountCalibration(ctx context.Context, platformID, accountKey string) (int, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	accKey := strings.ToLower(strings.TrimSpace(accountKey))
	if accKey == "" || accKey == "all" {
		return 0, errors.New(i18n.T("ai.usage.resetSelectAccount"))
	}
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return 0, err
	}
	cc := spi.ResolveCapabilities(plug).Usage.Calibration
	ok := cc != nil
	if !ok {
		return 0, errors.New(i18n.T("ai.usage.resetUnsupported"))
	}
	removed := cc.ResetAccountCalibration(accKey)
	if rc := spi.ResolveCapabilities(plug).Usage.Recovery; rc != nil && e.repo != nil {
		gs := e.repo.GetGlobalSettings(ctx)
		pricingMode := spi.ResolvePlatformPricingMode(gs, plat)
		if scan, sErr := e.scanEvents(ctx, plat, uc, false, false, pricingMode); sErr == nil && scan != nil {
			accs, _ := e.repo.ListAccounts(ctx, plat)
			var target []spi.StoredAccount
			for _, a := range accs {
				if strings.EqualFold(uc.UsageAccountKey(a), accKey) {
					target = append(target, a)
				}
			}
			if len(target) > 0 {
				rc.RebuildUsageCalibration(ctx, target, scan.events, e.effectiveRates(uc), pricingMode, time.Now().UnixMilli())
			}
		}
	}
	if e.host != nil {
		e.host.BroadcastUsageUpdated(plat)
	}
	return removed, nil
}
