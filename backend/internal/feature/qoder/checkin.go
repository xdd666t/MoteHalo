package qoder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	qoderCampaignsPath  = "/sash/api/v1/me/campaigns"
	qoderCampaignsQuery = "?forceRefresh=true"
	qoderSashClientType = "10"
	qoderSashUserAgent  = "Qoder"
)

type qoderCampaign struct {
	CampaignID   string
	CampaignKey  string
	ActionType   string
	ClaimStatus  string
	Amount       float64
	ValidityDays int64
	EndAtSec     int64
}

type qoderCheckinSchedule struct {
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

func (p *Plugin) sashRequest(ctx context.Context, acc spi.StoredAccount, method, pathAndQuery string, body any) (int, []byte, spi.StoredAccount, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	endpoint := p.openAPIBase(pl.Channel)
	creds := p.openCredentials(acc)
	renewed := false
	for {
		accessTok := strings.TrimSpace(creds.AccessToken)
		if accessTok == "" {
			return 0, nil, acc, errors.New(i18n.T("qoder.missingAccessToken"))
		}
		var bodyReader io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			bodyReader = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(endpoint, "/")+pathAndQuery, bodyReader)
		if err != nil {
			return 0, nil, acc, err
		}
		req.Header.Set("Authorization", "Bearer "+accessTok)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("cosy-clienttype", qoderSashClientType)
		req.Header.Set("User-Agent", qoderSashUserAgent)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := p.svc.Host.HTTPClient().Do(req)
		if err != nil {
			return 0, nil, acc, err
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusUnauthorized && !renewed {
			refreshTok := strings.TrimSpace(creds.RefreshToken)
			if refreshTok == "" {
				return resp.StatusCode, raw, acc, errQoderUnauthorized
			}
			newAT, newRT, newExp, rErr := p.renewDeviceToken(ctx, endpoint, accessTok, refreshTok)
			if rErr != nil {
				return resp.StatusCode, raw, acc, rErr
			}
			creds.AccessToken = newAT
			if newRT != "" {
				creds.RefreshToken = newRT
			}
			if newExp > 0 {
				pl.ExpiresAt = newExp
			}
			sealed := p.sealCredentials(creds)
			if updated, uErr := p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
				CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
			}); uErr == nil {
				acc = updated
			}
			renewed = true
			continue
		}
		return resp.StatusCode, raw, acc, nil
	}
}

func parseQoderCampaigns(raw []byte) ([]qoderCampaign, error) {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	arr, _ := root["campaigns"].([]any)
	if arr == nil {
		if data, ok := root["data"].(map[string]any); ok {
			arr, _ = data["campaigns"].([]any)
		}
	}
	out := make([]qoderCampaign, 0, len(arr))
	for _, it := range arr {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		cid := hostenv.FirstString(m, "campaignId")
		if cid == "" {
			continue
		}
		c := qoderCampaign{
			CampaignID: cid, CampaignKey: hostenv.FirstString(m, "campaignKey"),
			ActionType: hostenv.FirstString(m, "actionType"), ClaimStatus: hostenv.FirstString(m, "claimStatus"),
		}
		if ben, ok := m["benefit"].(map[string]any); ok {
			if amt, ok := hostenv.AnyFloat(ben["amount"]); ok {
				c.Amount = amt
			}
			if val, ok := ben["validity"].(map[string]any); ok && hostenv.FirstString(val, "mode") == "RELATIVE_DAYS" {
				if d, ok := hostenv.AnyFloat(val["days"]); ok {
					c.ValidityDays = int64(d)
				}
			}
		}
		if c.Amount == 0 {
			if amt, ok := hostenv.AnyFloat(m["amount"]); ok {
				c.Amount = amt
			}
		}
		if endAt, ok := hostenv.AnyFloat(m["endAt"]); ok {
			c.EndAtSec = int64(endAt)
		}
		out = append(out, c)
	}
	return out, nil
}

func stateFromCampaigns(list []qoderCampaign, forceClaimed bool) CheckinInfo {
	var daily *qoderCampaign
	for i := range list {
		if strings.EqualFold(list[i].ActionType, "CLAIM_BENEFIT") {
			daily = &list[i]
			break
		}
	}
	if daily == nil {
		return CheckinInfo{LastMessage: i18n.T("qoder.noClaimableCampaign")}
	}
	claimed := strings.EqualFold(daily.ClaimStatus, "CLAIMED")
	claimable := strings.EqualFold(daily.ClaimStatus, "CLAIMABLE")
	checkedIn := forceClaimed || claimed
	msg := i18n.T("qoder.claimableThisCycle")
	if checkedIn {
		msg = i18n.T("qoder.claimedThisCycle")
	} else if !claimable {
		msg = i18n.T("qoder.currentStatusPrefix") + spi.NonEmptyOr(daily.ClaimStatus, i18n.T("qoder.notClaimable"))
	}
	st := CheckinInfo{
		CheckedInToday: checkedIn, Active: checkedIn || claimable,
		Amount: daily.Amount, ValidityDays: daily.ValidityDays,
		CampaignKey: daily.CampaignKey, LastMessage: msg,
	}
	if daily.EndAtSec > 0 {
		st.NextRefreshAt = daily.EndAtSec * 1000
	}
	if checkedIn {
		st.LastCheckinAt = time.Now().UnixMilli()
	}
	return st
}

func (p *Plugin) saveCheckinInfo(ctx context.Context, acc spi.StoredAccount, st CheckinInfo) {
	pl := decodePayload(acc)
	cp := st
	pl.Checkin = &cp
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	p.svc.Events.NotifyPlatformChanged(PlatformID)
}

func (p *Plugin) GetCheckinStatus(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	if decodePayload(acc).Channel != ChannelCN {
		return spi.CheckinState{}, errors.New(i18n.T("qoder.cnCheckinOnly"))
	}
	code, raw, acc, err := p.sashRequest(ctx, acc, http.MethodGet, qoderCampaignsPath+qoderCampaignsQuery, nil)
	if err != nil {
		return spi.CheckinState{}, err
	}
	if code < 200 || code >= 300 {
		return spi.CheckinState{}, errors.New(i18n.T("qoder.queryCampaignsHTTP", code))
	}
	list, err := parseQoderCampaigns(raw)
	if err != nil {
		return spi.CheckinState{}, err
	}
	st := stateFromCampaigns(list, false)
	p.saveCheckinInfo(ctx, acc, st)
	return toSPICheckinState(st), nil
}

func (p *Plugin) PerformCheckin(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	if decodePayload(acc).Channel != ChannelCN {
		return spi.CheckinState{}, errors.New(i18n.T("qoder.cnCheckinOnly"))
	}
	code, raw, acc, err := p.sashRequest(ctx, acc, http.MethodGet, qoderCampaignsPath+qoderCampaignsQuery, nil)
	if err != nil {
		return spi.CheckinState{}, err
	}
	if code < 200 || code >= 300 {
		return spi.CheckinState{}, errors.New(i18n.T("qoder.fetchCampaignsHTTP", code))
	}
	list, err := parseQoderCampaigns(raw)
	if err != nil {
		return spi.CheckinState{}, err
	}
	var daily *qoderCampaign
	for i := range list {
		if strings.EqualFold(list[i].ActionType, "CLAIM_BENEFIT") {
			daily = &list[i]
			break
		}
	}
	if daily == nil || strings.EqualFold(daily.ClaimStatus, "CLAIMED") || !strings.EqualFold(daily.ClaimStatus, "CLAIMABLE") {
		claimed := daily != nil && strings.EqualFold(daily.ClaimStatus, "CLAIMED")
		st := stateFromCampaigns(list, claimed)
		p.saveCheckinInfo(ctx, acc, st)
		out := toSPICheckinState(st)
		out.Already = claimed
		return out, nil
	}

	claimPath := fmt.Sprintf("%s/%s/claim", qoderCampaignsPath, url.PathEscape(daily.CampaignID))
	cCode, cRaw, acc, err := p.sashRequest(ctx, acc, http.MethodPost, claimPath, map[string]any{})
	if err != nil {
		return spi.CheckinState{}, err
	}
	if cCode == http.StatusConflict {
		st := stateFromCampaigns(list, true)
		st.LastMessage = i18n.T("qoder.claimedThisCycle")
		p.saveCheckinInfo(ctx, acc, st)
		out := toSPICheckinState(st)
		out.Already = true
		return out, nil
	}
	if cCode < 200 || cCode >= 300 {
		return spi.CheckinState{}, errors.New(i18n.T("qoder.claimCreditsHTTP", cCode))
	}
	var cBody map[string]any
	_ = json.Unmarshal(cRaw, &cBody)
	upStatus := strings.ToUpper(hostenv.FirstString(cBody, "status"))
	confirmed := upStatus == "CLAIMED" || upStatus == "SUCCESS" || cBody["success"] == true || cBody["replayed"] == true
	if !confirmed {
		return spi.CheckinState{}, errors.New(i18n.T("qoder.claimIncomplete", spi.NonEmptyOr(upStatus, i18n.T("qoder.unknown"))))
	}
	st := stateFromCampaigns(list, true)
	if st.Amount > 0 {
		st.LastMessage = i18n.T("qoder.checkinSuccessAmount", st.Amount)
	} else {
		st.LastMessage = i18n.T("qoder.checkinSuccess")
	}
	p.saveCheckinInfo(ctx, acc, st)
	return toSPICheckinState(st), nil
}

func (p *Plugin) PerformCheckinAll(ctx context.Context, trigger string) (spi.CheckinLogRecord, error) {
	trig := spi.NonEmptyOr(strings.TrimSpace(trigger), "manual")
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return spi.CheckinLogRecord{}, err
	}
	var targets []spi.StoredAccount
	for _, a := range accs {
		if decodePayload(a).Channel == ChannelCN {
			targets = append(targets, a)
		}
	}
	now := time.Now()
	rec := spi.CheckinLogRecord{ID: "chk_qd_" + spi.RandomHex(5), Platform: PlatformID, Trigger: trig, CreatedAt: now.UnixMilli()}
	if len(targets) == 0 {
		return rec, nil
	}
	taskID := "chk_qd_" + spi.RandomHex(4)
	parent := ctx
	ctx, finish := p.svc.Events.RegisterCancelableTask(parent, taskID)
	defer finish()
	p.svc.Events.BroadcastProgress(spi.ProgressEvent{TaskID: taskID, Kind: "batch_checkin", Platform: PlatformID, Status: "running", Total: len(targets)})
	for idx, a := range targets {
		if ctx.Err() != nil {
			break
		}
		pl := decodePayload(a)
		label := spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(a.DisplayName, a.Identity))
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
	schedules := map[string]qoderCheckinSchedule{}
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
		if decodePayload(a).Channel != ChannelCN {
			continue
		}
		sc, ok := schedules[a.ID]
		if !ok || sc.Date != today {
			span := endMin - startMin
			off := 0
			if span > 0 {
				off = hostenv.CryptoRandIntn(span + 1)
			}
			sc = qoderCheckinSchedule{Date: today, ScheduledMinute: startMin + off, LastCheckedDate: sc.LastCheckedDate}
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
	rec := spi.CheckinLogRecord{ID: "chk_qd_" + spi.RandomHex(5), Platform: PlatformID, Trigger: "auto", CreatedAt: now.UnixMilli()}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for _, a := range due {
		pl := decodePayload(a)
		label := spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(a.DisplayName, a.Identity))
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
