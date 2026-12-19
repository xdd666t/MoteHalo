package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"motehalo/backend/internal/cli/usercmd"
	"path/filepath"
	"strings"
	"testing"
	"time"

	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/app/desktopipc"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

type fakeAutoPlugin struct {
	svc        spi.RuntimeServices
	switchedTo string
	refreshed  int
}

func (p *fakeAutoPlugin) Init(svc spi.RuntimeServices) { p.svc = svc }

func (p *fakeAutoPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID:          "demoai",
		DisplayName: "DemoAI",
		ShortName:   "Demo",
		Order:       10,
	}
}

func (p *fakeAutoPlugin) ReconcileClient(_ context.Context, _ []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	return spi.ClientStatus{Platform: "demoai", DisplayName: "DemoAI", Detected: true, Running: true, DiskMatched: p.switchedTo != "", ActiveAccountID: p.switchedTo}, p.switchedTo
}

func (p *fakeAutoPlugin) ResolveExecutable(_ map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{}
}

func (p *fakeAutoPlugin) StopClient(_ context.Context, _ string) error   { return nil }
func (p *fakeAutoPlugin) LaunchClient(_ context.Context, _ string) error { return nil }

func (p *fakeAutoPlugin) ImportLocal(_ context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	return nil, nil
}

func (p *fakeAutoPlugin) SwitchAccount(_ context.Context, acc spi.StoredAccount, _ spi.SwitchOptions) (spi.SwitchResult, error) {
	p.switchedTo = acc.ID
	return spi.SwitchResult{
		Platform:      "demoai",
		AccountID:     acc.ID,
		AccountLabel:  acc.DisplayName,
		WrittenTarget: "demo-disk-auth.json", Restarted: true,
		Message: "switched ok",
	}, nil
}

func (p *fakeAutoPlugin) RefreshAccount(_ context.Context, _ spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	p.refreshed++
	return spi.AccountMutation{
		Quota:            json.RawMessage(`{"remaining":88}`),
		TouchedRefreshed: true,
	}, nil
}

func (p *fakeAutoPlugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	sum := spi.PlatformSummary{Platform: "demoai", Total: len(accs), Healthy: len(accs)}
	for _, a := range accs {
		if a.ID == activeID {
			proj := p.ProjectAccount(a, nowMs)
			sum.ActiveAccount = &proj
			break
		}
	}
	return sum
}

func (p *fakeAutoPlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	pct := 88
	return spi.AccountProjection{
		ID:            acc.ID,
		Platform:      acc.Platform,
		Title:         acc.DisplayName,
		PlanLabel:     "PRO",
		TierKey:       "PRO",
		Health:        "healthy",
		RemainingPct:  &pct,
		PrimaryMetric: "剩余 88%",
		QuotaChips:    []spi.QuotaChip{{Label: "月度", Percentage: 88}},
		CanRefresh:    true,
		CanSwitch:     true,
	}
}

func setupAutomationTestDaemon(t *testing.T) (string, string, *fakeAutoPlugin) {
	t.Helper()
	dir := t.TempDir()
	db, err := persistence.OpenStore(filepath.Join(dir, "motehalo.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	vault, err := persistence.OpenSecretVault(dir)
	if err != nil {
		t.Fatalf("OpenSecretVault: %v", err)
	}
	plug := &fakeAutoPlugin{}
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, db, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	t.Cleanup(func() { rt.Close() })

	const secretCanary = "SUPER_SECRET_TOKEN_CANARY_999"
	sealed, err := vault.Seal(`{"accessToken":"` + secretCanary + `"}`)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	_, _, err = rt.Repo.UpsertAccount(context.Background(), spi.UpsertAccountCmd{
		ID:                "acc-demo-1",
		Platform:          "demoai",
		Identity:          "alice@example.com",
		DisplayName:       "Alice Demo",
		CredentialsSealed: sealed,
		Payload:           json.RawMessage(`{"email":"alice@example.com","rawSecret":"` + secretCanary + `"}`),
		LastRefreshedAt:   time.Now().UnixMilli(),
		SetActive:         true,
	})
	if err != nil {
		t.Fatalf("UpsertAccount 1: %v", err)
	}
	_, _, err = rt.Repo.UpsertAccount(context.Background(), spi.UpsertAccountCmd{
		ID:                "acc-demo-2",
		Platform:          "demoai",
		Identity:          "bob@example.com",
		DisplayName:       "Bob Demo",
		CredentialsSealed: sealed,
		Payload:           json.RawMessage(`{"email":"bob@example.com"}`),
		LastRefreshedAt:   time.Now().UnixMilli(),
	})
	if err != nil {
		t.Fatalf("UpsertAccount 2: %v", err)
	}

	sessionToken := desktopipc.GenerateSessionToken()
	srv := desktopipc.NewServer(desktopipc.ServerConfig{
		ListenAddr:   "127.0.0.1:0",
		DataDir:      dir,
		SessionToken: sessionToken,
		RequireToken: true,
	})
	srv.Register("host.windowStatus", func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]any{"appVersion": "0.9.9-test", "platformKey": "test-os", "attached": false}, nil
	})
	rt.RegisterRPC(srv, airuntime.RPCDeps{})
	if err := srv.Start(); err != nil {
		t.Fatalf("Start server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })

	return dir, sessionToken, plug
}

func TestUserCLIAutomationCommandsAndZeroSecretLeak(t *testing.T) {
	dir, sessionToken, plug := setupAutomationTestDaemon(t)
	const secretCanary = "SUPER_SECRET_TOKEN_CANARY_999"

	var out, errBuf bytes.Buffer
	if code := usercmd.RunDoctorCommand([]string{"--data-dir", dir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("doctor exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	doctorRaw := out.String()
	if strings.Contains(doctorRaw, sessionToken) || strings.Contains(doctorRaw, secretCanary) {
		t.Fatalf("secret leaked in doctor output: %s", doctorRaw)
	}
	var doc usercmd.DoctorReport
	if err := json.Unmarshal([]byte(doctorRaw), &doc); err != nil || !doc.Connected || doc.TotalAccounts != 2 || doc.PlatformCount != 1 {
		t.Fatalf("unexpected doctor report: %+v err=%v", doc, err)
	}

	out.Reset()
	errBuf.Reset()
	if code := usercmd.RunAccountCommand([]string{"platforms", "--data-dir", dir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("platforms exit=%d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"id":"demoai"`) {
		t.Fatalf("expected demoai in platforms output: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := usercmd.RunAccountCommand([]string{"list", "demoai", "--data-dir", dir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("list exit=%d stderr=%s", code, errBuf.String())
	}
	listRaw := out.String()
	if strings.Contains(listRaw, secretCanary) || strings.Contains(listRaw, sessionToken) {
		t.Fatalf("secret leaked in list output: %s", listRaw)
	}
	var listOut usercmd.AccountListOutput
	if err := json.Unmarshal([]byte(listRaw), &listOut); err != nil || len(listOut.Accounts) != 2 || listOut.ActiveAccountID != "acc-demo-1" {
		t.Fatalf("unexpected list output: %+v err=%v", listOut, err)
	}

	out.Reset()
	errBuf.Reset()
	if code := usercmd.RunAccountCommand([]string{"quota", "demoai", "alice@example.com", "--refresh", "--data-dir", dir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("quota exit=%d stderr=%s", code, errBuf.String())
	}
	if strings.Contains(out.String(), secretCanary) || plug.refreshed != 1 {
		t.Fatalf("quota failed or leaked: refreshed=%d out=%s", plug.refreshed, out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := usercmd.RunAccountCommand([]string{"switch", "demoai", "acc-demo-2", "--data-dir", dir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("switch exit=%d stderr=%s", code, errBuf.String())
	}
	if plug.switchedTo != "acc-demo-2" || !strings.Contains(out.String(), "已核对目标凭据") {
		t.Fatalf("expected switchedTo acc-demo-2, got %q", plug.switchedTo)
	}
}

func TestMCPStdioServerBothFramingsAndAllTools(t *testing.T) {
	dir, sessionToken, plug := setupAutomationTestDaemon(t)
	const secretCanary = "SUPER_SECRET_TOKEN_CANARY_999"

	// 1. NDJSON framing across initialize -> notifications/initialized -> ping -> tools/list -> all 5 tools/call
	ndjsonInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientInfo":{"name":"test"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"check_connection","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_platforms","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"list_accounts","arguments":{"platform":"demoai"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"get_quota","arguments":{"platform":"demoai","account_id":"acc-demo-1"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"switch_account","arguments":{"platform":"demoai","account_id":"acc-demo-2"}}}`,
	}, "\n") + "\n"

	var ndjsonOut bytes.Buffer
	if err := ServeMCP(context.Background(), strings.NewReader(ndjsonInput), &ndjsonOut, dir); err != nil {
		t.Fatalf("ServeMCP NDJSON: %v", err)
	}
	allOut := ndjsonOut.String()
	if strings.Contains(allOut, secretCanary) || strings.Contains(allOut, sessionToken) {
		t.Fatalf("secret leaked in MCP output: %s", allOut)
	}
	lines := strings.Split(strings.TrimSpace(allOut), "\n")
	if len(lines) != 8 {
		t.Fatalf("expected 8 JSON-RPC responses (notification omitted), got %d:\n%s", len(lines), allOut)
	}
	if !strings.Contains(lines[0], `"motehalo-mcp"`) || !strings.Contains(lines[2], `"switch_account"`) {
		t.Fatalf("unexpected initialize/tools/list responses:\n%s\n%s", lines[0], lines[2])
	}
	if plug.switchedTo != "acc-demo-2" {
		t.Fatalf("MCP switch_account did not switch target account, got %q", plug.switchedTo)
	}

	// 2. Content-Length LSP-style framing compatibility check
	reqBody := `{"jsonrpc":"2.0","id":"cl-1","method":"tools/call","params":{"name":"list_platforms","arguments":{}}}`
	framedIn := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(reqBody), reqBody)
	var framedOut bytes.Buffer
	if err := ServeMCP(context.Background(), strings.NewReader(framedIn), &framedOut, dir); err != nil {
		t.Fatalf("ServeMCP Content-Length: %v", err)
	}
	payload, framing, err := readMCPMessage(bufio.NewReader(&framedOut))
	if err != nil || framing != framingContentLength || !strings.Contains(string(payload), `"demoai"`) {
		t.Fatalf("expected Content-Length framed reply containing demoai, got framing=%d err=%v payload=%s", framing, err, string(payload))
	}
}
