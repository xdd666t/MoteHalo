package trae

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func (p *Plugin) storagePathForVariant(variant string) string {
	spec := specForVariant(variant)
	baseDir := p.svc.Host.AppDataDir()
	switch runtime.GOOS {
	case "darwin":
		baseDir = filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support")
	case "linux":
		baseDir = filepath.Join(p.svc.Host.HomeDir(), ".config")
	}
	dirNames := []string{spec.DataDirName}
	switch spec.Variant {
	case VariantCN:
		dirNames = append(dirNames, "TraeWork CN", "TraeWork")
	case VariantGlobal:
		dirNames = append(dirNames, "TraeWork")
	}
	for _, dn := range dirNames {
		cand := filepath.Join(baseDir, dn, "User", "globalStorage", "storage.json")
		if hostenv.FileExistsRegular(cand) {
			return cand
		}
	}
	return filepath.Join(baseDir, spec.DataDirName, "User", "globalStorage", "storage.json")
}

func (p *Plugin) capturePrevTraeUID(storagePath, variant string) string {
	if !hostenv.FileExistsRegular(storagePath) {
		return ""
	}
	local, err := readTraeLocalAuth(storagePath, variant)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(local.UserID)
}

func (p *Plugin) maybeTransferSessionsOnSwitch(ctx context.Context, storagePath, sourceUID string, target Payload) (string, string) {
	cfg := p.loadSettings(ctx)
	if !cfg.ShareSessionsOnSwitch || p.svc.Host == nil {
		return "", ""
	}
	targetUID := strings.TrimSpace(target.UserID)
	if sourceUID == "" || targetUID == "" || sourceUID == targetUID {
		return "", ""
	}
	userDataDir := filepath.Dir(filepath.Dir(filepath.Dir(storagePath)))
	backupRoot := filepath.Join(p.svc.Host.Paths().BackupsDir, "session_transfer", "trae", fmt.Sprintf("%d", time.Now().UnixNano()))
	rep, err := TransferWorkspaceSessionState(userDataDir, sourceUID, targetUID, backupRoot)
	if err != nil {
		return "", i18n.T("trae.sessionShareFailedPrefix") + err.Error()
	}
	if rep.CopiedKeys+rep.MergedKeys == 0 {
		return "", ""
	}
	return i18n.T("trae.sessionShareNote", rep.CopiedKeys, rep.MergedKeys), ""
}

func preferFresherLocalTokens(storagePath string, acc spi.StoredAccount, pl Payload, accessTok, refreshTok string) (string, string) {
	if !hostenv.FileExistsRegular(storagePath) {
		return accessTok, refreshTok
	}
	local, err := readTraeLocalAuth(storagePath, pl.Variant)
	if err != nil || local.ExpiresAt <= pl.ExpiresAt || local.AccessToken == "" {
		return accessTok, refreshTok
	}
	sameUser := (pl.UserID != "" && local.UserID == pl.UserID) || (acc.Identity != "" && acc.Identity != "unknown" && strings.EqualFold(acc.Identity, local.Email))
	if !sameUser {
		return accessTok, refreshTok
	}
	return local.AccessToken, spi.NonEmptyOr(local.RefreshToken, refreshTok)
}
