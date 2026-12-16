package safety

import (
	"context"
	"errors"
	"testing"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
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
}
