package risk

import (
	"encoding/json"
	"testing"

	"motehalo/backend/internal/ai/spi"
)

func TestClassifyAccountRiskAndNoiseFilter(t *testing.T) {
	// 1. Validation required -> risk_triggered
	acc := spi.StoredAccount{
		Status:         "active",
		RequiresReauth: true,
		ReauthReason:   "VALIDATION_REQUIRED",
		QuotaError:     "Error: Eligibility check failed: account needs verification",
		Payload:        json.RawMessage(`{"validationUrl":"https://accounts.google.com/verify","errorReason":"VALIDATION_REQUIRED"}`),
		Quota:          json.RawMessage(`{"isForbidden":true}`),
	}
	sig := ClassifyAccount(acc, spi.AccountProjection{Health: "abnormal", StatusWarning: "需账号验证"})
	if !sig.AtRisk || sig.Kind != spi.RiskKindTriggered || sig.ReasonCode != "VALIDATION_REQUIRED" {
		t.Fatalf("unexpected validation signal: %+v", sig)
	}

	// 2. Banned / disabled account -> banned
	bannedAcc := spi.StoredAccount{
		Status:  "disabled",
		Payload: json.RawMessage(`{"disabledReason":"ACCOUNT_DISABLED: suspended"}`),
	}
	banSig := ClassifyAccount(bannedAcc, spi.AccountProjection{Health: "abnormal"})
	if !banSig.AtRisk || banSig.Kind != spi.RiskKindBanned {
		t.Fatalf("unexpected banned signal: %+v", banSig)
	}

	// 3. Transient network timeout -> ignored (not at risk)
	netAcc := spi.StoredAccount{
		Status:     "active",
		QuotaError: "Get https://example.com: dial tcp: i/o timeout",
	}
	netSig := ClassifyAccount(netAcc, spi.AccountProjection{Health: "abnormal", StatusWarning: "dial tcp: i/o timeout"})
	if netSig.AtRisk {
		t.Fatalf("expected transient network timeout to be filtered out, got %+v", netSig)
	}

	// 4. Healthy account -> not at risk
	okSig := ClassifyAccount(spi.StoredAccount{Status: "active"}, spi.AccountProjection{Health: "healthy"})
	if okSig.AtRisk {
		t.Fatalf("expected healthy account not at risk, got %+v", okSig)
	}

	// 5. Local CLI isolation guard / local CLI IO errors -> not server-side risk
	isolationAcc := spi.StoredAccount{
		Status:     "active",
		QuotaError: "CLI 未确认使用隔离文件存储或运行身份与目标账号不一致，已拒绝写入以防串号",
		Payload:    json.RawMessage(`{"errorReason":"DEMO_CLI_ISOLATION_MISMATCH"}`),
	}
	isolationSig := ClassifyAccount(isolationAcc, spi.AccountProjection{Health: "abnormal", StatusWarning: isolationAcc.QuotaError})
	if isolationSig.AtRisk {
		t.Fatalf("expected local isolation guard not to be classified as risk, got %+v", isolationSig)
	}
	for _, code := range []string{"DEMO_QUOTA_CLI_IO", "DEMO_QUOTA_PROXY_MISSING", "DEMO_QUOTA_CLI_TIMEOUT"} {
		cliAcc := spi.StoredAccount{
			Status:     "active",
			QuotaError: "local helper failed",
			Payload:    json.RawMessage(`{"errorReason":"` + code + `"}`),
		}
		if got := ClassifyAccount(cliAcc, spi.AccountProjection{Health: "abnormal"}); got.AtRisk {
			t.Fatalf("expected local CLI error %s to be filtered out, got %+v", code, got)
		}
	}
}
