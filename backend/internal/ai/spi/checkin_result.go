package spi

import "motehalo/backend/internal/core/i18n"

// 统一的单账号签到结果口径：
//   - ok      本次新签成功
//   - already 服务端确认今日此前已签（不是失败，也不算新签）
//   - failed  请求出错或请求后仍未签到
const (
	CheckinStatusOK      = "ok"
	CheckinStatusAlready = "already"
	CheckinStatusFailed  = "failed"
)

// AppendResult 按统一口径归类单账号签到结果并累加计数。
// 已签由 CheckinState.Already 显式声明，不再依赖提示文案猜测。
func (r *CheckinLogRecord) AppendResult(accountID, label string, st CheckinState, err error) CheckinAccountLog {
	ent := CheckinAccountLog{AccountID: accountID, Label: label}
	switch {
	case err != nil:
		ent.Status, ent.Message = CheckinStatusFailed, err.Error()
		r.FailedCount++
	case st.Already:
		ent.Status, ent.Message = CheckinStatusAlready, NonEmptyOr(st.LastMessage, i18n.T("ai.spi.checkinAlready"))
		r.AlreadyCheckedCount++
	case st.CheckedInToday:
		ent.Status, ent.Message = CheckinStatusOK, NonEmptyOr(st.LastMessage, i18n.T("ai.spi.checkinOK"))
		r.SuccessCount++
	default:
		ent.Status, ent.Message = CheckinStatusFailed, NonEmptyOr(st.LastMessage, i18n.T("ai.spi.checkinIncomplete"))
		r.FailedCount++
	}
	r.Entries = append(r.Entries, ent)
	return ent
}

// CheckinProgress 构造批量签到进度事件（新签 / 已签 / 失败分开统计）。终止时 status=cancelled。
func CheckinProgress(taskID, platform, status string, done, total int, rec CheckinLogRecord, label string) ProgressEvent {
	ev := ProgressEvent{
		TaskID: taskID, Kind: "batch_checkin", Platform: platform, Status: status,
		Done: done, Completed: done, Total: total,
		Succeeded: rec.SuccessCount, Already: rec.AlreadyCheckedCount, Failed: rec.FailedCount, Label: label,
	}
	if status == "cancelled" {
		ev.Message = i18n.T("ai.spi.checkinCancelled", i18n.Vars{"done": done, "total": total})
	}
	return ev
}

// AppendAlready 记录无需发起签到请求即可确认今日已签的账号。
func (r *CheckinLogRecord) AppendAlready(accountID, label, msg string) CheckinAccountLog {
	return r.AppendResult(accountID, label, CheckinState{CheckedInToday: true, Already: true, LastMessage: msg}, nil)
}
