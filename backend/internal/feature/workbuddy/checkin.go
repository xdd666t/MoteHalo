package workbuddy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type wbCheckinSchedule struct {
	Date            string `json:"date"`
	ScheduledMinute int    `json:"scheduledMinute"`
	LastCheckedDate string `json:"lastCheckedDate,omitempty"`
}

func toSPICheckinState(c CheckinInfo) spi.CheckinState {
	return spi.CheckinState{
		CheckedInToday: c.CheckedInToday, Active: c.Active,
		LastCheckinAt: c.LastCheckinAt, LastMessage: c.LastMessage,
		Extra: hostenv.MustMarshalJSON(c),
	}
}

func (p *Plugin) fetchCheckinStatus(ctx context.Context, access, uid, entID, domain string) (CheckinInfo, error) {
	var lastErr error
	for _, path := range []string{"/v2/billing/meter/checkin-activity-status", "/v2/billing/meter/checkin-status"} {
		doc, err := p.postBilling(ctx, PartitionCN, path, map[string]any{}, access, uid, entID, domain)
		if err != nil {
			lastErr = err
			continue
		}
		if code, ok := hostenv.JSONInt64Field(doc, "code"); ok && code != 0 {
			lastErr = fmt.Errorf("%s code=%d", path, code)
			continue
		}
		data, _ := doc["data"].(map[string]any)
		if data == nil {
			continue
		}
		checked, _ := hostenv.ParseJSONBool(data, "today_checked_in", "todayCheckedIn")
		activeVal, hasActive := hostenv.ParseJSONBool(data, "active", "Active")
		if !hasActive {
			activeVal = true
		}
		st := CheckinInfo{CheckedInToday: checked, Active: activeVal}
		if v, ok := hostenv.JSONInt64Field(data, "streak_days", "streakDays"); ok {
			st.StreakDays = int(v)
		}
		if v, ok := hostenv.JSONInt64Field(data, "daily_credit", "dailyCredit"); ok {
			st.DailyCredit = v
		}
		if v, ok := hostenv.JSONInt64Field(data, "today_credit", "todayCredit"); ok {
			st.TodayCredit = v
		}
		if v, ok := hostenv.JSONInt64Field(data, "next_streak_day", "nextStreakDay"); ok {
			st.NextStreakDay = int(v)
		}
		if v, ok := hostenv.JSONInt64Field(data, "streak_bonus_credit", "streakBonusCredit"); ok {
			st.StreakBonusCredit = v
		}
		return st, nil
	}
	if lastErr == nil {
		lastErr = errors.New(i18n.T("workbuddy.queryCheckinStatusFailed"))
	}
	return CheckinInfo{}, lastErr
}

func (p *Plugin) GetCheckinStatus(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	if !specForPartition(pl.Partition).IsCN {
		return spi.CheckinState{Active: false, LastMessage: i18n.T("workbuddy.intlCheckinUnsupported")}, nil
	}
	creds := p.openCredentials(acc)
	st, err := p.fetchCheckinStatus(ctx, creds.AccessToken, pl.UID, strings.TrimSpace(pl.EnterpriseID), pl.Domain)
	if err != nil {
		return spi.CheckinState{}, err
	}
	pl.Checkin = &st
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return toSPICheckinState(st), nil
}

// confirmCheckedToday 以服务端状态接口为准确认今日是否已签到。
// 签到接口对“今日已签”的返回形态不固定（HTTP 错误码 / 业务 code / 文案各异），不能靠文案判断。
func (p *Plugin) confirmCheckedToday(ctx context.Context, acc spi.StoredAccount, pl Payload, access string) (spi.CheckinState, bool) {
	info, err := p.fetchCheckinStatus(ctx, access, pl.UID, strings.TrimSpace(pl.EnterpriseID), pl.Domain)
	if err != nil || !info.CheckedInToday {
		return spi.CheckinState{}, false
	}
	info.LastCheckinAt = time.Now().UnixMilli()
	info.LastMessage = i18n.T("workbuddy.checkedInToday")
	pl.Checkin = &info
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	st := toSPICheckinState(info)
	st.Already = true
	return st, true
}

func (p *Plugin) PerformCheckin(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	if !specForPartition(pl.Partition).IsCN {
		return spi.CheckinState{}, errors.New(i18n.T("workbuddy.cnCheckinOnly"))
	}
	creds := p.openCredentials(acc)
	req, err := p.newRequestFor(ctx, PartitionCN, http.MethodPost, "/v2/billing/meter/daily-checkin", map[string]any{}, creds.AccessToken, pl.UID, strings.TrimSpace(pl.EnterpriseID), pl.Domain, false)
	if err != nil {
		return spi.CheckinState{}, err
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return spi.CheckinState{}, fmt.Errorf("%s: %w", i18n.T("workbuddy.dailyCheckinReqFailed"), err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	var doc map[string]any
	_ = json.Unmarshal(raw, &doc)
	code, _ := hostenv.JSONInt64Field(doc, "code")
	apiMsg := hostenv.FirstString(doc, "message", "msg")
	httpOK := resp.StatusCode >= 200 && resp.StatusCode < 300
	if !httpOK || code != 0 {
		if confirmed, ok := p.confirmCheckedToday(ctx, acc, pl, creds.AccessToken); ok {
			return confirmed, nil
		}
		if !httpOK {
			return spi.CheckinState{}, errors.New(i18n.T("workbuddy.checkinReqFailed", spi.NonEmptyOr(apiMsg, fmt.Sprintf("HTTP %d", resp.StatusCode))))
		}
	}
	st := CheckinInfo{Active: true, LastCheckinAt: time.Now().UnixMilli()}
	if pl.Checkin != nil {
		st = *pl.Checkin
		st.LastCheckinAt = time.Now().UnixMilli()
	}
	alreadyDone := false
	if code != 0 {
		// 状态接口未确认已签：以本次请求为准，不沿用旧的已签标记。
		st.CheckedInToday = false
		st.LastMessage = spi.NonEmptyOr(apiMsg, i18n.T("workbuddy.checkinIncomplete", code))
		// @i18n-ignore: upstream Chinese check-in message matcher
		if strings.Contains(st.LastMessage, "已签到") || strings.Contains(strings.ToLower(st.LastMessage), "already") {
			st.CheckedInToday, alreadyDone = true, true
		}
	} else {
		data, _ := doc["data"].(map[string]any)
		st.CheckedInToday = true
		if streak, ok := hostenv.JSONInt64Field(data, "streak_days", "streakDays"); ok {
			st.StreakDays = int(streak)
		} else {
			st.StreakDays++
		}
		if credit, ok := hostenv.JSONInt64Field(data, "credit", "today_credit", "todayCredit"); ok {
			st.TodayCredit = credit
		}
		st.LastMessage = spi.NonEmptyOr(hostenv.FirstString(data, "message"), i18n.T("workbuddy.checkinSuccessToday"))
	}
	pl.Checkin = &st
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	if code == 0 {
		_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
	}
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	out := toSPICheckinState(st)
	out.Already = alreadyDone
	return out, nil
}

func (p *Plugin) PerformCheckinAll(ctx context.Context, trigger string) (spi.CheckinLogRecord, error) {
	trig := spi.NonEmptyOr(strings.TrimSpace(trigger), "manual")
	allAccs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return spi.CheckinLogRecord{}, err
	}
	var accs []spi.StoredAccount
	for _, a := range allAccs {
		if specForPartition(decodePayload(a).Partition).IsCN {
			accs = append(accs, a)
		}
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	rec := spi.CheckinLogRecord{
		ID: "chk_" + spi.RandomHex(5), Platform: PlatformID, Trigger: trig,
		Entries: make([]spi.CheckinAccountLog, 0, len(accs)), CreatedAt: now.UnixMilli(),
	}
	if len(accs) == 0 {
		return rec, nil
	}
	taskID := "chk_" + spi.RandomHex(4)
	parent := ctx
	ctx, finish := p.svc.Events.RegisterCancelableTask(parent, taskID)
	defer finish()
	p.svc.Events.BroadcastProgress(spi.ProgressEvent{TaskID: taskID, Kind: "batch_checkin", Platform: PlatformID, Status: "running", Total: len(accs)})

	for idx, acc := range accs {
		if ctx.Err() != nil {
			break
		}
		pl := decodePayload(acc)
		label := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(acc.Identity, pl.UID)))
		if pl.Checkin != nil && pl.Checkin.CheckedInToday && pl.Checkin.LastCheckinAt > 0 && time.UnixMilli(pl.Checkin.LastCheckinAt).Format("2006-01-02") == today {
			rec.AppendAlready(acc.ID, label, i18n.T("workbuddy.checkedInToday"))
		} else {
			if idx > 0 && !p.svc.Host.SleepWithJitter(ctx, 1200, 2800) {
				break
			}
			accCtx := ctx
			if p.svc.Proxy != nil {
				accCtx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
			}
			// 先以服务端状态为准：已签则不再请求签到接口，避免把“已签”误判为失败。
			if cur, sErr := p.GetCheckinStatus(accCtx, acc); sErr == nil && cur.CheckedInToday {
				rec.AppendAlready(acc.ID, label, i18n.T("workbuddy.checkedInToday"))
			} else {
				st, cErr := p.PerformCheckin(accCtx, acc)
				if cErr != nil && ctx.Err() != nil {
					break // 被终止的请求不算失败
				}
				rec.AppendResult(acc.ID, label, st, cErr)
			}
		}
		p.svc.Events.BroadcastProgress(spi.CheckinProgress(taskID, PlatformID, "running", idx+1, len(accs), rec, label))
	}
	_ = p.svc.Store.AppendCheckinLog(parent, rec)
	finalStatus := "completed"
	if ctx.Err() != nil && parent.Err() == nil {
		finalStatus = "cancelled"
	}
	p.svc.Events.BroadcastProgress(spi.CheckinProgress(taskID, PlatformID, finalStatus, len(rec.Entries), len(accs), rec, ""))
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return rec, nil
}

func (p *Plugin) RunDueAutoCheckins(ctx context.Context) {
	cfg := p.loadSettings(ctx).AutoCheckin
	if !cfg.Enabled {
		return
	}
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil || len(accs) == 0 {
		return
	}
	schedules := map[string]wbCheckinSchedule{}
	if raw, err := p.svc.Store.GetCheckinSchedule(ctx); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &schedules)
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	curMin := now.Hour()*60 + now.Minute()
	startMin := parseClockMinute(cfg.StartTime, 8*60+30)
	endMin := parseClockMinute(cfg.EndTime, 10*60+30)
	if endMin < startMin {
		endMin = startMin + 60
	}
	var due []spi.StoredAccount
	dirty := false
	for _, a := range accs {
		if !specForPartition(decodePayload(a).Partition).IsCN {
			continue
		}
		sc, ok := schedules[a.ID]
		if !ok || sc.Date != today {
			span := endMin - startMin
			off := 0
			if span > 0 {
				off = hostenv.CryptoRandIntn(span + 1)
			}
			sc = wbCheckinSchedule{Date: today, ScheduledMinute: startMin + off, LastCheckedDate: sc.LastCheckedDate}
			schedules[a.ID] = sc
			dirty = true
		}
		if sc.LastCheckedDate != today && curMin >= sc.ScheduledMinute && curMin <= endMin+15 {
			due = append(due, a)
		}
	}
	if dirty {
		_ = p.svc.Store.SaveCheckinSchedule(ctx, hostenv.MustMarshalJSON(schedules))
	}
	if len(due) == 0 {
		return
	}
	rec := spi.CheckinLogRecord{ID: "chk_" + spi.RandomHex(5), Platform: PlatformID, Trigger: "auto", CreatedAt: now.UnixMilli()}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for _, a := range due {
		pl := decodePayload(a)
		label := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(a.DisplayName, a.Identity))
		st, cErr := p.PerformCheckin(runCtx, a)
		rec.AppendResult(a.ID, label, st, cErr)
		sc := schedules[a.ID]
		sc.Date, sc.LastCheckedDate = today, today
		schedules[a.ID] = sc
	}
	_ = p.svc.Store.SaveCheckinSchedule(ctx, hostenv.MustMarshalJSON(schedules))
	_ = p.svc.Store.AppendCheckinLog(ctx, rec)
}

func parseClockMinute(hhmm string, fallback int) int {
	parts := strings.Split(strings.TrimSpace(hhmm), ":")
	if len(parts) != 2 {
		return fallback
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return fallback
	}
	return h*60 + m
}
