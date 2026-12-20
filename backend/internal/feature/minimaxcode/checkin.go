package minimaxcode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	checkinStatusUpcoming  = 1
	checkinStatusClaimable = 2
	checkinStatusClaimed   = 3
	checkinStatusDisabled  = 4
)

type checkinScheduleState struct {
	Date            string `json:"date"`
	LastCheckedDate string `json:"lastCheckedDate,omitempty"`
}

func localIANATimezone() string {
	if tz := strings.TrimSpace(os.Getenv("TZ")); tz != "" && strings.Contains(tz, "/") {
		return tz
	}
	locName := strings.TrimSpace(time.Now().Location().String())
	if locName != "" && locName != "Local" && strings.Contains(locName, "/") {
		return locName
	}
	_, offSec := time.Now().Zone()
	offHours := offSec / 3600
	if offSec%3600 == 0 {
		switch offHours {
		case 8:
			return "Asia/Shanghai"
		case 9:
			return "Asia/Tokyo"
		case 0:
			return "UTC"
		case -5:
			return "America/New_York"
		case -6:
			return "America/Chicago"
		case -7:
			return "America/Denver"
		case -8:
			return "America/Los_Angeles"
		case 1:
			return "Europe/Berlin"
		case 2:
			return "Europe/Athens"
		case 7:
			return "Asia/Bangkok"
		case 10:
			return "Australia/Sydney"
		default:
			if offHours > 0 && offHours <= 14 {
				return fmt.Sprintf("Etc/GMT-%d", offHours)
			}
			if offHours < 0 && offHours >= -12 {
				return fmt.Sprintf("Etc/GMT+%d", -offHours)
			}
		}
	}
	return "Asia/Shanghai"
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

func computeCheckinStreak(days []map[string]any) int64 {
	sorted := make([]map[string]any, len(days))
	copy(sorted, days)
	sort.Slice(sorted, func(i, j int) bool {
		di, _ := hostenv.JSONInt64Field(sorted[i], "day_no")
		dj, _ := hostenv.JSONInt64Field(sorted[j], "day_no")
		return di < dj
	})
	todayIdx := -1
	for i, d := range sorted {
		if isToday, ok := hostenv.ParseJSONBool(d, "is_today"); ok && isToday {
			todayIdx = i
			break
		}
	}
	if todayIdx < 0 {
		return 0
	}
	todayStatus, _ := hostenv.JSONInt64Field(sorted[todayIdx], "status")
	idx := -1
	switch todayStatus {
	case checkinStatusClaimed:
		idx = todayIdx
	case checkinStatusClaimable:
		idx = todayIdx - 1
	}
	var streak int64
	for idx >= 0 {
		st, _ := hostenv.JSONInt64Field(sorted[idx], "status")
		if st != checkinStatusClaimed {
			break
		}
		streak++
		idx--
	}
	return streak
}

func extractDayMaps(raw any) []map[string]any {
	arr, _ := raw.([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func (p *Plugin) requestCheckinJSON(ctx context.Context, accessToken, region, path string, isPost bool) (map[string]any, error) {
	endpoint := fmt.Sprintf("%s%s?timezone_id=%s", p.agentOrigin(region), path, url.QueryEscape(localIANATimezone()))
	var req *http.Request
	var err error
	if isPost {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte("{}")))
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	}
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", minimaxCodeUA)
	if isPost {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("minimaxcode.parseRespFailed"), err)
	}
	if err := rejectAPIEnvelope(resp.StatusCode, body, i18n.T("minimaxcode.reqLabel")); err != nil {
		return nil, err
	}
	return body, nil
}

func (p *Plugin) fetchCheckinStatus(ctx context.Context, accessToken, region string) (CheckinInfo, error) {
	body, err := p.requestCheckinJSON(ctx, accessToken, region, "/minimax-cloud/api/v1/signin/status", false)
	if err != nil {
		return CheckinInfo{}, err
	}
	data, _ := body["data"].(map[string]any)
	days := extractDayMaps(data["days"])
	if len(days) == 0 {
		return CheckinInfo{}, errors.New(i18n.T("minimaxcode.respMissingDays"))
	}
	var today map[string]any
	for _, d := range days {
		if isToday, ok := hostenv.ParseJSONBool(d, "is_today"); ok && isToday {
			today = d
			break
		}
	}
	if today == nil {
		return CheckinInfo{Active: false, LastMessage: i18n.T("minimaxcode.upstreamNoToday")}, nil
	}
	status, hasStatus := hostenv.JSONInt64Field(today, "status")
	pts, _ := hostenv.JSONInt64Field(today, "points")
	bonus, _ := hostenv.JSONInt64Field(today, "bonus_points")
	dayNo, _ := hostenv.JSONInt64Field(today, "day_no")
	if !hasStatus || status < checkinStatusClaimable || status > checkinStatusDisabled || pts < 0 || bonus < 0 {
		return CheckinInfo{Active: false, LastMessage: i18n.T("minimaxcode.upstreamStatusAbnormal")}, fmt.Errorf("%s", i18n.T("minimaxcode.statusAbnormalFmt", status, pts, bonus))
	}
	totalPts := pts + bonus

	var checkedIn, active bool
	var msg string
	switch status {
	case checkinStatusClaimable:
		checkedIn, active, msg = false, true, i18n.T("minimaxcode.canCheckinPoints", totalPts)
	case checkinStatusClaimed:
		checkedIn, active, msg = true, true, i18n.T("minimaxcode.alreadyCheckedIn")
	case checkinStatusUpcoming:
		checkedIn, active, msg = false, false, i18n.T("minimaxcode.unavailableToday")
	case checkinStatusDisabled:
		checkedIn, active, msg = false, false, i18n.T("minimaxcode.checkinUnavailable")
	}
	return CheckinInfo{
		CheckedInToday: checkedIn,
		Active:         active,
		StreakDays:     computeCheckinStreak(days),
		Points:         totalPts,
		BonusPoints:    bonus,
		DayIndex:       dayNo,
		LastMessage:    msg,
	}, nil
}

func (p *Plugin) GetCheckinStatus(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	unlock := p.lockAccount(acc.ID)
	defer unlock()
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if creds.AccessToken == "" {
		return spi.CheckinState{}, errors.New(i18n.T("minimaxcode.missingAccessToken"))
	}
	info, err := p.fetchCheckinStatus(ctx, creds.AccessToken, pl.Region)
	if err != nil && isUnauthorizedErr(err) && creds.RefreshToken != "" {
		if changed, rErr := p.refreshOrSyncCredential(ctx, acc.ID, &pl, &creds, true); rErr == nil && changed {
			info, err = p.fetchCheckinStatus(ctx, creds.AccessToken, pl.Region)
		}
	}
	if err != nil {
		return spi.CheckinState{}, err
	}
	pl.Checkin = &info
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)})
	return toSPICheckinState(info), nil
}

func (p *Plugin) PerformCheckin(ctx context.Context, acc spi.StoredAccount) (spi.CheckinState, error) {
	unlock := p.lockAccount(acc.ID)
	defer unlock()
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if creds.AccessToken == "" {
		return spi.CheckinState{}, errors.New(i18n.T("minimaxcode.missingAccessTokenRelogin"))
	}
	if creds.RefreshToken != "" && pl.ExpiresAt > 0 && pl.ExpiresAt-time.Now().UnixMilli() <= 5*60*1000 {
		_, _ = p.refreshOrSyncCredential(ctx, acc.ID, &pl, &creds, false)
	}
	body, err := p.requestCheckinJSON(ctx, creds.AccessToken, pl.Region, "/minimax-cloud/api/v1/signin/claim", true)
	if err != nil && isUnauthorizedErr(err) && creds.RefreshToken != "" {
		if changed, rErr := p.refreshOrSyncCredential(ctx, acc.ID, &pl, &creds, true); rErr == nil && changed {
			body, err = p.requestCheckinJSON(ctx, creds.AccessToken, pl.Region, "/minimax-cloud/api/v1/signin/claim", true)
		}
	}
	if err != nil {
		return spi.CheckinState{}, err
	}
	data, _ := body["data"].(map[string]any)
	claimRes, ok := hostenv.JSONInt64Field(data, "claim_result")
	if !ok || (claimRes != 1 && claimRes != 2) {
		return spi.CheckinState{}, errors.New(i18n.T("minimaxcode.noValidClaimResult"))
	}
	pts, _ := hostenv.JSONInt64Field(data, "points")
	panel, _ := data["panel"].(map[string]any)
	days := extractDayMaps(panel["days"])
	already := claimRes == 2
	msg := i18n.T("minimaxcode.checkinSuccessPoints", pts)
	if already {
		msg = i18n.T("minimaxcode.alreadyCheckedIn")
	}
	info := CheckinInfo{
		CheckedInToday: true,
		Active:         true,
		StreakDays:     computeCheckinStreak(days),
		Points:         pts,
		LastCheckinAt:  time.Now().UnixMilli(),
		LastMessage:    msg,
	}
	pl.Checkin = &info
	mut := spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl)}
	if !already {
		if q, qErr := p.fetchQuota(ctx, creds.AccessToken, pl.Region); qErr == nil && q != nil {
			if q.Plan != "" {
				pl.PlanType = q.Plan
				mut.Payload = hostenv.MustMarshalJSON(pl)
			}
			mut.Quota = hostenv.MustMarshalJSON(q)
			mut.TouchedRefreshed = true
		}
	}
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, mut)
	if p.svc.Events != nil {
		p.svc.Events.NotifyPlatformChanged(PlatformID)
	}
	out := toSPICheckinState(info)
	out.Already = already
	return out, nil
}

func (p *Plugin) PerformCheckinAll(ctx context.Context, trigger string) (spi.CheckinLogRecord, error) {
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return spi.CheckinLogRecord{}, err
	}
	rec := spi.CheckinLogRecord{
		ID:        "chk_mm_" + spi.RandomHex(5),
		Platform:  PlatformID,
		Trigger:   spi.NonEmptyOr(trigger, "manual"),
		CreatedAt: time.Now().UnixMilli(),
	}
	var targets []spi.StoredAccount
	for _, acc := range accs {
		if !(acc.RequiresReauth || acc.Status == "disabled" || acc.Status == "banned") {
			targets = append(targets, acc)
		}
	}
	if len(targets) == 0 {
		return rec, nil
	}
	taskID := "chk_mm_" + spi.RandomHex(4)
	parent := ctx
	var finish func()
	if p.svc.Events != nil {
		ctx, finish = p.svc.Events.RegisterCancelableTask(parent, taskID)
		defer finish()
		p.svc.Events.BroadcastProgress(spi.ProgressEvent{TaskID: taskID, Kind: "batch_checkin", Platform: PlatformID, Status: "running", Total: len(targets)})
	}
	for idx, acc := range targets {
		if ctx.Err() != nil {
			break
		}
		if idx > 0 && p.svc.Host != nil {
			if !p.svc.Host.SleepWithJitter(ctx, 250, 600) {
				break
			}
		}
		label := spi.NonEmptyOr(acc.DisplayName, acc.Identity)
		accCtx := ctx
		if p.svc.Proxy != nil {
			accCtx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
		}
		st, err := p.PerformCheckin(accCtx, acc)
		if err != nil && ctx.Err() != nil {
			break // 被终止的请求不算失败
		}
		rec.AppendResult(acc.ID, label, st, err)
		if p.svc.Events != nil {
			p.svc.Events.BroadcastProgress(spi.CheckinProgress(taskID, PlatformID, "running", idx+1, len(targets), rec, label))
		}
	}
	if p.svc.Store != nil {
		_ = p.svc.Store.AppendCheckinLog(parent, rec)
	}
	if p.svc.Events != nil {
		finalStatus := "completed"
		if ctx.Err() != nil && parent.Err() == nil {
			finalStatus = "cancelled"
		}
		p.svc.Events.BroadcastProgress(spi.CheckinProgress(taskID, PlatformID, finalStatus, len(rec.Entries), len(targets), rec, ""))
	}
	return rec, nil
}

func (p *Plugin) RunDueAutoCheckins(ctx context.Context) {
	if p.svc.Store == nil {
		return
	}
	cfg := p.loadSettings(ctx).AutoCheckin
	if !cfg.Enabled {
		return
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	var st checkinScheduleState
	if raw, err := p.svc.Store.GetCheckinSchedule(ctx); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &st)
	}
	if st.LastCheckedDate == today {
		return
	}
	hhmm := now.Format("15:04")
	if hhmm < cfg.StartTime || hhmm > cfg.EndTime {
		return
	}
	_, _ = p.PerformCheckinAll(ctx, "auto")
	st.Date = today
	st.LastCheckedDate = today
	_ = p.svc.Store.SaveCheckinSchedule(ctx, hostenv.MustMarshalJSON(st))
}
