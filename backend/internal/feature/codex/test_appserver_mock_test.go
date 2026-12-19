package codex

import (
	"context"
	"strings"

	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/proto"
)

type fakeAppServerSession struct {
	initFn       func(ctx context.Context) error
	readAccFn    func(ctx context.Context, refreshToken bool) (appserver.AccountReadResult, error)
	readLimitsFn func(ctx context.Context) (appserver.RateLimitsResult, error)
	listModelsFn func(ctx context.Context) ([]proto.CodexModelOption, error)
	consumeFn    func(ctx context.Context, creditID, idempotencyKey string) (appserver.ConsumeResetResult, error)
	runTurnFn    func(ctx context.Context, req appserver.TurnRequest) (appserver.TurnResult, error)
	closeFn      func() error
}

func (f *fakeAppServerSession) Initialize(ctx context.Context) error {
	if f.initFn != nil {
		return f.initFn(ctx)
	}
	return nil
}

func (f *fakeAppServerSession) ReadAccount(ctx context.Context, refreshToken bool) (appserver.AccountReadResult, error) {
	if f.readAccFn != nil {
		return f.readAccFn(ctx, refreshToken)
	}
	return appserver.AccountReadResult{AccountType: "chatgpt"}, nil
}

func (f *fakeAppServerSession) ReadRateLimits(ctx context.Context) (appserver.RateLimitsResult, error) {
	if f.readLimitsFn != nil {
		return f.readLimitsFn(ctx)
	}
	return appserver.RateLimitsResult{}, nil
}

func (f *fakeAppServerSession) ListModels(ctx context.Context) ([]proto.CodexModelOption, error) {
	if f.listModelsFn != nil {
		return f.listModelsFn(ctx)
	}
	return appserver.FallbackModelCatalog().Models, nil
}

func (f *fakeAppServerSession) ConsumeResetCredit(ctx context.Context, creditID, idempotencyKey string) (appserver.ConsumeResetResult, error) {
	if f.consumeFn != nil {
		return f.consumeFn(ctx, creditID, idempotencyKey)
	}
	return appserver.ConsumeResetResult{Outcome: "reset"}, nil
}

func (f *fakeAppServerSession) RunTurn(ctx context.Context, req appserver.TurnRequest) (appserver.TurnResult, error) {
	if f.runTurnFn != nil {
		return f.runTurnFn(ctx, req)
	}
	return appserver.TurnResult{Reply: "ok", ResponseModel: req.Model}, nil
}

func (f *fakeAppServerSession) Close() error {
	if f.closeFn != nil {
		return f.closeFn()
	}
	return nil
}

func attachFakeCodexCLI(plug *Plugin, ver string, factory appserver.SessionFactory) {
	if ver == "" {
		ver = "0.172.0"
	}
	plug.AppServer.CodexCLIBinaryOverride = "/fake/bin/codex.exe"
	plug.AppServer.CommandRunner = func(_ context.Context, _ string, args []string, _ string, _, _ []string) (process.CaptureResult, error) {
		if len(args) == 1 && args[0] == "--version" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("codex-cli " + ver + "\n")}, nil
		}
		if len(args) >= 2 && args[0] == "app-server" && strings.Contains(args[1], "help") {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("Run Codex app-server --listen stdio://\n")}, nil
		}
		return process.CaptureResult{ExitCode: 0}, nil
	}
	if factory != nil {
		plug.AppServer.SessionFactory = factory
	}
}
