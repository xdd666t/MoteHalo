package safety

import (
	"context"
	"errors"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

func TestSwitchProgressTimelineTransitionsAndFailure(t *testing.T) {
	var events []spi.ProgressEvent
	env := &hostenv.Env{
		Isolated: true,
		OnBroadcast: func(topic string, payload any) {
			if topic != "ai.progress" {
				return
			}
			if ev, ok := payload.(spi.ProgressEvent); ok {
				events = append(events, ev)
			}
		},
	}
	ss := NewSwitchSafety(nil, env)
	ss.beginSwitchProgress("sw_1", "demo", "acc_1", "user@example.com", "manual", true)
	ss.EmitPhase("sw_1", "stop_client", "user@example.com", "正在等待 2 个伴生进程优雅退出")
	ss.EmitStage("sw_1", 3, 4, "user@example.com", "正在原子写入凭据")
	if err := ss.WaitSwitchCooldown(context.Background(), "sw_1", "user@example.com"); err != nil {
		t.Fatalf("WaitSwitchCooldown: %v", err)
	}
	ss.EmitPhase("sw_1", "launch_client", "user@example.com", "正在通过系统桌面拉起客户端")
	ss.EmitPhase("sw_1", "verify", "user@example.com", "正在核验目标凭据")
	ss.finishSwitchProgress("sw_1", "demo", "acc_1", "user@example.com", "manual", "切号完成", "", nil)

	if len(events) < 6 {
		t.Fatalf("expected >=6 progress events, got %d", len(events))
	}
	last := events[len(events)-1]
	if last.Status != "completed" || len(last.Steps) != 6 {
		t.Fatalf("unexpected final event: %+v", last)
	}
	for _, st := range last.Steps {
		if st.Status != "done" {
			t.Fatalf("expected step %s done, got %s", st.Key, st.Status)
		}
	}

	// 验证失败态精确定位到失败步骤
	events = nil
	ss.beginSwitchProgress("sw_2", "demo", "acc_2", "fail@example.com", "manual", true)
	ss.EmitPhase("sw_2", "stop_client", "fail@example.com", "正在关闭客户端")
	ss.finishSwitchProgress("sw_2", "demo", "acc_2", "fail@example.com", "manual", "关闭超时", "", errors.New("timeout"))
	failedEv := events[len(events)-1]
	if failedEv.Status != "failed" || failedEv.Steps[1].Status != "failed" || failedEv.Steps[1].Detail != "关闭超时" {
		t.Fatalf("expected stop_client marked failed, got %+v", failedEv.Steps)
	}

	// 验证自定义切换流程（如反代切入）完整闭环与空 taskID 防孤立 1/6 泄漏
	events = nil
	ss.EmitStage("", 4, 4, "orphan", "正在重启客户端")
	if len(events) != 0 {
		t.Fatalf("empty taskID without active run must NOT broadcast orphan running event, got %+v", events)
	}
	ss.BeginCustomSwitchProgress("rev_1", "codex", "__codex_revproxy__", "Codex 反代池", "manual", []spi.SwitchProgressStep{
		{Key: "prepare", Title: "校验号池与 OAuth 绑定", Status: "running", Detail: "正在校验"},
		{Key: "start_proxy", Title: "启动本地反代网关", Status: "pending"},
		{Key: "write_creds", Title: "写入反代配置", Status: "pending"},
		{Key: "verify", Title: "核验状态就绪", Status: "pending"},
	})
	ss.EmitPhase("rev_1", "start_proxy", "Codex 反代池", "正在拉起网关")
	ss.EmitPhase("rev_1", "write_creds", "Codex 反代池", "正在写入双轨配置")
	ss.FinishCustomSwitchProgress("rev_1", "codex", "__codex_revproxy__", "Codex 反代池", "manual", "已切入反代池", "", nil)
	if len(events) < 4 {
		t.Fatalf("expected >=4 custom progress events, got %d", len(events))
	}
	finalCustom := events[len(events)-1]
	if finalCustom.Status != "completed" || len(finalCustom.Steps) != 4 || finalCustom.Steps[1].Key != "start_proxy" {
		t.Fatalf("unexpected custom switch final event: %+v", finalCustom)
	}
}
