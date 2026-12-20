package codebuddy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codebuddy/wxide"
)

type checkinScheduleState struct {
	Date            string `json:"date"`
	LastCheckedDate string `json:"lastCheckedDate,omitempty"`
}

func toSPICheckinState(c CheckinInfo) spi.CheckinState {
	return spi.CheckinState{
		CheckedInToday: c.CheckedInToday,
		Active:         c.Active,
		LastCheckinAt:  c.LastCheckinAt,
		LastMessage:    c.LastMessage,
		Extra:          hostenv.MustMarshalJSON(c),
	}
}

func (p *Plugin) fetchCheckinStatus(ctx context.Context, pl Payload, accessToken string) (CheckinInfo, error) {
	if !specForPartition(pl.Partition).IsCN {
		return CheckinInfo{Active: false}, nil
	}
	body, _, err := p.postBillingMeter(ctx, pl, accessToken, "/v2/billing/meter/checkin-activity-status", map[string]any{})
	if err != nil {
		body, _, err = p.postBillingMeter(ctx, pl, accessToken, "/v2/billing/meter/checkin-status", map[string]any{})
		if err != nil {
			return CheckinInfo{}, err
		}
	}
	return wxide.ParseCheckinStatus(body), nil
}

func (p *Plugin) GetCheckinStatus(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	pl := decodePayload(acc)
	if !specForPartition(pl.Partition).IsCN {
		return spi.CheckinState{Active: false, LastMessage: i18n.T("codebuddy.globalNoCheckin")}, nil
	}
	creds := p.openCredentials(acc)
	if creds.AccessToken == "" {
		return spi.CheckinState{}, errors.New(i18n.T("codebuddy.missingCNToken"))
	}
	info, err := p.fetchCheckinStatus(ctx, pl, creds.AccessToken)
	if err != nil {
		return spi.CheckinState{}, err
	}
	pl.Checkin = &info
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	return toSPICheckinState(info), nil
}

func (p *Plugin) PerformCheckin(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	if !specForPartition(pl.Partition).IsCN {
		return spi.CheckinState{}, errors.New(i18n.T("codebuddy.cnOnlyCheckin"))
	}
	creds := p.openCredentials(acc)
	if creds.AccessToken == "" {
		return spi.CheckinState{}, errors.New(i18n.T("codebuddy.missingCNTokenRelogin"))
	}
	body, _, err := p.postBillingMeter(ctx, pl, creds.AccessToken, "/v2/billing/meter/daily-checkin", map[string]any{})
	nowMs := time.Now().UnixMilli()
	if err != nil {
		msg := err.Error()
		// @i18n-ignore: upstream Chinese check-in message matcher
		if strings.Contains(msg, "已签到") || strings.Contains(strings.ToLower(msg), "already") {
			info := CheckinInfo{CheckedInToday: true, Active: true, LastCheckinAt: nowMs, LastMessage: msg}
			pl.Checkin = &info
			_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
			already := toSPICheckinState(info)
			already.Already = true
			return already, nil
		}
		return spi.CheckinState{}, err
	}
	data, _ := body["data"].(map[string]any)
	credit, _ := hostenv.JSONInt64Field(data, "credit", "today_credit")
	streak, _ := hostenv.JSONInt64Field(data, "streak_days", "streakDays")
	msg := hostenv.FirstString(data, "message")
	if msg == "" {
		if credit > 0 {
			msg = i18n.T("codebuddy.checkinSuccessCredits", credit)
		} else {
			msg = i18n.T("codebuddy.checkinSuccess")
		}
	}
	info := CheckinInfo{
		CheckedInToday: true,
		Active:         true,
		StreakDays:     streak,
		TodayCredit:    credit,
		LastCheckinAt:  nowMs,
		LastMessage:    msg,
	}
	pl.Checkin = &info
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return toSPICheckinState(info), nil
}

func (p *Plugin) PerformCheckinAll(ctx context.Context, trigger string) (spi.CheckinLogRecord, error) {
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return spi.CheckinLogRecord{}, err
	}
	var targets []spi.StoredAccount
	for _, acc := range accs {
		pl := decodePayload(acc)
		if specForPartition(pl.Partition).IsCN && !acc.RequiresReauth {
			targets = append(targets, acc)
		}
	}
	rec := spi.CheckinLogRecord{
		ID:        "chk_cb_" + spi.RandomHex(5),
		Platform:  PlatformID,
		Trigger:   spi.NonEmptyOr(strings.TrimSpace(trigger), "manual"),
		CreatedAt: time.Now().UnixMilli(),
	}
	if len(targets) == 0 {
		return rec, nil
	}
	taskID := "chk_cb_" + spi.RandomHex(4)
	parent := ctx
	ctx, finish := p.svc.Events.RegisterCancelableTask(parent, taskID)
	defer finish()
	p.svc.Events.BroadcastProgress(spi.ProgressEvent{
		TaskID: taskID, Kind: "batch_checkin", Platform: PlatformID, Status: "running", Total: len(targets),
	})
	for idx, acc := range targets {
		if ctx.Err() != nil {
			break
		}
		pl := decodePayload(acc)
		label := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(pl.Email, acc.Identity))
		accCtx := ctx
		if p.svc.Proxy != nil {
			accCtx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
		}
		// 以服务端状态为准：已签则不再请求签到接口（本地缓存的已签标记可能是昨天的）。
		if cur, sErr := p.GetCheckinStatus(accCtx, acc); sErr == nil && cur.CheckedInToday {
			rec.AppendAlready(acc.ID, label, i18n.T("codebuddy.checkedInToday"))
		} else {
			st, cErr := p.PerformCheckin(accCtx, acc)
			if cErr != nil && ctx.Err() != nil {
				break // 被终止的请求不算失败
			}
			rec.AppendResult(acc.ID, label, st, cErr)
		}
		p.svc.Events.BroadcastProgress(spi.CheckinProgress(taskID, PlatformID, "running", idx+1, len(targets), rec, label))
	}
	_ = p.svc.Store.AppendCheckinLog(parent, rec)
	finalStatus := "completed"
	if ctx.Err() != nil && parent.Err() == nil {
		finalStatus = "cancelled"
	}
	p.svc.Events.BroadcastProgress(spi.CheckinProgress(taskID, PlatformID, finalStatus, len(rec.Entries), len(targets), rec, ""))
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return rec, nil
}

func (p *Plugin) RunDueAutoCheckins(ctx context.Context) {
	cfg := p.loadSettings(ctx).AutoCheckin
	if !cfg.Enabled {
		return
	}
	today := time.Now().Format("2006-01-02")
	var sched checkinScheduleState
	if raw, err := p.svc.Store.GetCheckinSchedule(ctx); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &sched)
	}
	if sched.LastCheckedDate == today {
		return
	}
	if !withinTimeWindow(time.Now(), cfg.StartTime, cfg.EndTime) {
		return
	}
	if _, err := p.PerformCheckinAll(ctx, "auto"); err == nil {
		sched.Date = today
		sched.LastCheckedDate = today
		_ = p.svc.Store.SaveCheckinSchedule(ctx, hostenv.MustMarshalJSON(sched))
	}
}

func withinTimeWindow(now time.Time, startHHMM, endHHMM string) bool {
	cur := now.Hour()*60 + now.Minute()
	start := parseHHMM(startHHMM, 8*60+30)
	end := parseHHMM(endHHMM, 10*60+30)
	if start <= end {
		return cur >= start && cur <= end
	}
	return cur >= start || cur <= end
}

func parseHHMM(s string, fallback int) int {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return fallback
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil {
		return fallback
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil {
		return fallback
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return fallback
	}
	return h*60 + m
}
