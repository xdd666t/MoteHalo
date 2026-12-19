package background

import (
	"context"
	"encoding/json"

	"motehalo/backend/internal/app/desktopipc"
)

func (g *RuntimeGraph) registerUpdaterRPC() {
	reg := g.RPCServer.Register

	reg("updater.status", func(_ context.Context, _ json.RawMessage) (any, error) {
		return g.UpdaterRuntime.StatusSnapshot(), nil
	})
	reg("updater.check", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := desktopipc.DecodeParams[struct {
			Manual *bool `json:"manual"`
		}](raw)
		if err != nil {
			return nil, err
		}
		manual := true
		if p.Manual != nil {
			manual = *p.Manual
		}
		st, checkErr := g.UpdaterRuntime.CheckAndPrepareUpdate(ctx, manual)
		if checkErr != nil && st.Phase == "Failed" {
			return st, nil
		}
		return st, checkErr
	})
	reg("updater.install", func(_ context.Context, _ json.RawMessage) (any, error) {
		return g.UpdaterRuntime.InstallAndRestart(), nil
	})
	reg("updater.skipVersion", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := desktopipc.DecodeParams[struct {
			Version string `json:"version"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return g.UpdaterRuntime.SkipVersion(ctx, p.Version), nil
	})
}
