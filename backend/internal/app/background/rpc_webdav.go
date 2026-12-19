package background

import (
	"context"
	"encoding/json"

	"motehalo/backend/internal/app/desktopipc"
	"motehalo/backend/internal/feature/webdav"
)

func (g *RuntimeGraph) registerWebdavRPC() {
	reg := g.RPCServer.Register

	reg("webdav.snapshot", func(_ context.Context, _ json.RawMessage) (any, error) {
		return g.WebdavRuntime.Snapshot(), nil
	})
	reg("webdav.updateConfig", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := desktopipc.DecodeParams[webdav.ConfigInput](raw)
		if err != nil {
			return nil, err
		}
		return g.WebdavRuntime.UpdateConfig(ctx, p)
	})
	reg("webdav.testConnection", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var override *webdav.ConfigInput
		if len(raw) > 0 && string(raw) != "{}" && string(raw) != "null" {
			p, err := desktopipc.DecodeParams[webdav.ConfigInput](raw)
			if err != nil {
				return nil, err
			}
			override = &p
		}
		return g.WebdavRuntime.TestConnection(ctx, override)
	})
	reg("webdav.listBackups", func(ctx context.Context, _ json.RawMessage) (any, error) {
		items, err := g.WebdavRuntime.ListBackups(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": items}, nil
	})
	reg("webdav.uploadNow", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := desktopipc.DecodeParams[struct {
			Force bool `json:"force"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return g.WebdavRuntime.UploadNow(ctx, p.Force)
	})
	reg("webdav.previewRestore", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := desktopipc.DecodeParams[struct {
			FileName   string `json:"fileName"`
			Passphrase string `json:"passphrase"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return g.WebdavRuntime.PreviewRemoteBackup(ctx, p.FileName, p.Passphrase)
	})
	reg("webdav.applyRestore", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := desktopipc.DecodeParams[struct {
			FileName   string `json:"fileName"`
			Mode       string `json:"mode"`
			Passphrase string `json:"passphrase"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return g.WebdavRuntime.ApplyRemoteRestore(ctx, p.FileName, p.Mode, p.Passphrase)
	})
	reg("webdav.deleteBackup", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := desktopipc.DecodeParams[struct {
			FileName string `json:"fileName"`
		}](raw)
		if err != nil {
			return nil, err
		}
		if err = g.WebdavRuntime.DeleteBackup(ctx, p.FileName); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	})
	reg("webdav.exportDecryptor", func(ctx context.Context, raw json.RawMessage) (any, error) {
		p, err := desktopipc.DecodeParams[struct {
			FileName string `json:"fileName"`
		}](raw)
		if err != nil {
			return nil, err
		}
		outPath, err := g.WebdavRuntime.ExportOfflineDecryptor(ctx, p.FileName)
		if err != nil {
			return nil, err
		}
		return map[string]any{"htmlPath": outPath}, nil
	})
	reg("webdav.dismissNotice", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return g.WebdavRuntime.DismissRemoteNotice(ctx)
	})
}
