package trae

import (
	"bytes"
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

const (
	traeCheckinStatusPath = "/trae/api/v2/ug/checkin_credits/status"
	traeCheckinClaimPath  = "/trae/api/v2/ug/checkin_credits/claim"
)

type traeCheckinSchedule struct {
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

func (p *Plugin) callCheckinAPI(ctx context.Context, path, accessTok, deviceID string) ([]byte, error) {
	base := strings.TrimRight(spi.NonEmptyOr(p.CNAPIBase, traeAPIOriginCN), "/")
	body, _ := json.Marshal(map[string]any{"req_source": 1})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://www.trae.cn")
	req.Header.Set("Referer", "https://www.trae.cn/")
	req.Header.Set("User-Agent", "Trae/1.0.0 motehalo-ai")
	req.Header.Set("x-app-type", "trae")
	req.Header.Set("x-user-region", "cn")
	req.Header.Set("Authorization", "Cloud-IDE-JWT "+accessTok)
	if strings.TrimSpace(deviceID) != "" {
		req.Header.Set("x-device-id", strings.TrimSpace(deviceID))
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func (p *Plugin) deviceIDFor(acc spi.StoredAccount) string {
	creds := p.openCredentials(acc)
	if m := parseJSONStr(creds.AuthRaw); m != nil {
		if id := hostenv.FirstString(m, "deviceId", "device_id"); id != "" {
			return id
		}
		if di, ok := m["deviceInfo"].(map[string]any); ok {
			if id := hostenv.FirstString(di, "DeviceID"); id != "" {
				return id
			}
		}
	}
	return acc.ID
}

func (p *Plugin) GetCheckinStatus(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	if !IsCNVariant(pl.Variant) {
		return spi.CheckinState{}, errors.New(i18n.T("trae.cnCheckinOnly"))
	}
	accessTok := p.openCredentials(acc).AccessToken
	if accessTok == "" {
		return spi.CheckinState{}, errors.New(i18n.T("trae.missingAccessToken"))
	}
	raw, err := p.callCheckinAPI(ctx, traeCheckinStatusPath, accessTok, p.deviceIDFor(acc))
	if err != nil {
		return spi.CheckinState{}, err
	}
	var parsed struct {
		CheckedIn bool   `json:"checked_in"`
		Credits   int64  `json:"credits"`
		Code      int    `json:"code"`
		Enable    bool   `json:"enable"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return spi.CheckinState{}, err
	}
	if parsed.Code != 0 {
		return spi.CheckinState{}, errors.New(i18n.T("trae.checkinStatusAbnormal", parsed.Code, parsed.Message))
	}
	msg := i18n.T("trae.notCheckedInToday")
	if parsed.CheckedIn {
		msg = i18n.T("trae.checkedInTodayCredits", parsed.Credits)
	}
	st := CheckinInfo{CheckedInToday: parsed.CheckedIn, Active: parsed.Enable, TotalCredits: parsed.Credits, LastMessage: msg}
	if parsed.CheckedIn {
		st.LastCheckinAt = time.Now().UnixMilli()
	}
	pl.Checkin = &st
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return toSPICheckinState(st), nil
}

func (p *Plugin) PerformCheckin(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	if !IsCNVariant(pl.Variant) {
		return spi.CheckinState{}, errors.New(i18n.T("trae.cnCheckinOnly"))
	}
	accessTok := p.openCredentials(acc).AccessToken
	if accessTok == "" {
		return spi.CheckinState{}, errors.New(i18n.T("trae.missingAccessToken"))
	}
	devID := p.deviceIDFor(acc)
	raw, err := p.callCheckinAPI(ctx, traeCheckinClaimPath, accessTok, devID)
	if err != nil {
		return spi.CheckinState{}, err
	}
	var claim struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &claim); err != nil {
		return spi.CheckinState{}, err
	}
	if claim.Code != 0 && claim.Code != 9095 {
		return spi.CheckinState{}, errors.New(i18n.T("trae.checkinFailed", claim.Code, claim.Message))
	}
	st := CheckinInfo{CheckedInToday: true, Active: true, LastCheckinAt: time.Now().UnixMilli(), LastMessage: i18n.T("trae.checkinSuccess")}
	alreadyDone := claim.Code == 9095
	if claim.Code == 9095 {
		st.LastMessage = i18n.T("trae.checkedInToday")
	}
	if sRaw, sErr := p.callCheckinAPI(ctx, traeCheckinStatusPath, accessTok, devID); sErr == nil {
		var statusResp struct {
			Credits int64 `json:"credits"`
			Code    int   `json:"code"`
			Enable  bool  `json:"enable"`
		}
		if json.Unmarshal(sRaw, &statusResp) == nil && statusResp.Code == 0 {
			st.TotalCredits = statusResp.Credits
			st.Active = statusResp.Enable || claim.Code == 9095
			if claim.Code == 0 {
				st.LastMessage = i18n.T("trae.checkinSuccessCredits", statusResp.Credits)
			} else {
				st.LastMessage = i18n.T("trae.checkedInTodayCredits", statusResp.Credits)
			}
		}
	}
	pl.Checkin = &st
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	out := toSPICheckinState(st)
	out.Already = alreadyDone
	return out, nil
}

func (p *Plugin) PerformCheckinAll(ctx context.Context, trigger string) (spi.CheckinLogRecord, error) {
	trig := spi.NonEmptyOr(strings.TrimSpace(trigger), "manual")
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return spi.CheckinLogRecord{}, err
	}
	var targets []spi.StoredAccount
	seenUID := map[string]bool{}
	for _, a := range accs {
		pl := decodePayload(a)
		if !IsCNVariant(pl.Variant) {
			continue
		}
		if pl.UserID != "" {
			if seenUID[pl.UserID] {
				continue
			}
			seenUID[pl.UserID] = true
		}
		targets = append(targets, a)
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	rec := spi.CheckinLogRecord{ID: "chk_tr_" + spi.RandomHex(5), Platform: PlatformID, Trigger: trig, CreatedAt: now.UnixMilli()}
	if len(targets) == 0 {
		return rec, nil
	}
	taskID := "chk_tr_" + spi.RandomHex(4)
	parent := ctx
	ctx, finish := p.svc.Events.RegisterCancelableTask(parent, taskID)
	defer finish()
	p.svc.Events.BroadcastProgress(spi.ProgressEvent{TaskID: taskID, Kind: "batch_checkin", Platform: PlatformID, Status: "running", Total: len(targets)})
	for idx, a := range targets {
		if ctx.Err() != nil {
			break
		}
		pl := decodePayload(a)
		label := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(a.DisplayName, a.Identity))
		if pl.Checkin != nil && pl.Checkin.CheckedInToday && pl.Checkin.LastCheckinAt > 0 && time.UnixMilli(pl.Checkin.LastCheckinAt).Format("2006-01-02") == today {
			rec.AppendAlready(a.ID, label, i18n.T("trae.checkedInToday"))
		} else {
			if idx > 0 && !p.svc.Host.SleepWithJitter(ctx, 1200, 2600) {
				break
			}
			accCtx := ctx
			if p.svc.Proxy != nil {
				accCtx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, a.ID)
			}
			st, cErr := p.PerformCheckin(accCtx, a)
			if cErr != nil && ctx.Err() != nil {
				break // 被终止的请求不算失败
			}
			rec.AppendResult(a.ID, label, st, cErr)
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
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil || len(accs) == 0 {
		return
	}
	schedules := map[string]traeCheckinSchedule{}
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
	seenUID := map[string]bool{}
	dirty := false
	for _, a := range accs {
		pl := decodePayload(a)
		if !IsCNVariant(pl.Variant) {
			continue
		}
		if pl.UserID != "" {
			if seenUID[pl.UserID] {
				continue
			}
			seenUID[pl.UserID] = true
		}
		sc, ok := schedules[a.ID]
		if !ok || sc.Date != today {
			span := endMin - startMin
			off := 0
			if span > 0 {
				off = hostenv.CryptoRandIntn(span + 1)
			}
			sc = traeCheckinSchedule{Date: today, ScheduledMinute: startMin + off, LastCheckedDate: sc.LastCheckedDate}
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
	rec := spi.CheckinLogRecord{ID: "chk_tr_" + spi.RandomHex(5), Platform: PlatformID, Trigger: "auto", CreatedAt: now.UnixMilli()}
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
