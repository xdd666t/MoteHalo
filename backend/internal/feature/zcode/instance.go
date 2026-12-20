package zcode

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func (p *Plugin) HostDataRoots() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{p.defaultElectronUserDataDir(), filepath.Dir(p.defaultV2Dir())}
}

func (p *Plugin) HostExtensionsDirs() []string { return nil }

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.FileExistsRegular(filepath.Join(profileDir, "data", ".zcode", "v2", credentialsFileName)) ||
		hostenv.FileExistsRegular(filepath.Join(profileDir, "data", ".zcode", "v2", configFileName))
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{
			Key: "zcode_auth", Label: i18n.T("zcode.authTitle"), Status: "block", Message: i18n.T("zcode.sessionExpiredReauth"),
		}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(_ context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	electronDir := filepath.Join(req.Instance.ProfileDir, "electron")
	sessionDir := filepath.Join(electronDir, "session")
	dataRoot := filepath.Join(req.Instance.ProfileDir, "data")
	v2Dir := filepath.Join(dataRoot, ".zcode", "v2")
	settingsPath := filepath.Join(v2Dir, settingsFileName)
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		return spi.InstanceLaunchSpec{}, err
	}
	if err := os.MkdirAll(v2Dir, 0o700); err != nil {
		return spi.InstanceLaunchSpec{}, err
	}
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		if _, err := p.injectAccountIntoDirs(v2Dir, settingsPath, *req.BoundAccount); err != nil {
			return spi.InstanceLaunchSpec{}, err
		}
	}
	exe := p.ResolveExecutable(req.CustomPaths)
	if exe.ExePath == "" {
		return spi.InstanceLaunchSpec{}, hostenv.MissingClientPathError(i18n.T("zcode.clientLabel"))
	}
	env := append([]string{}, req.ProxyEnv...)
	env = append(env,
		"ZCODE_DESKTOP_USER_DATA_DIR="+electronDir,
		"ZCODE_DESKTOP_SESSION_DATA_DIR="+sessionDir,
		"ZCODE_DATA_BASE_DIR="+dataRoot,
		"ZCODE_DESKTOP_HOME_DIR="+dataRoot,
		"ZCODE_CREDENTIAL_SECRET="+credentialSecretForHome(p.svc.Host.HomeDir()),
		fmt.Sprintf("ZCODE_DESKTOP_APPLICATION_NAME=ZCode [%s]", req.Instance.Name),
	)
	if runtime.GOOS != "windows" {
		env = append(env, "HOME="+dataRoot, "USERPROFILE="+dataRoot)
	}
	args := append([]string{}, req.ProxyFlags...)
	args = append(args, req.ExtraArgs...)
	return spi.InstanceLaunchSpec{
		ExePath:            exe.ExePath,
		Args:               args,
		WorkDir:            req.Instance.WorkDir,
		ExtraEnv:           env,
		RemoveEnv:          req.ProxyRemoveEnv,
		ImageNames:         zcodeProcessNames(),
		SkipEditorPrefSync: true,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	pl := decodePayload(acc)
	if pl.AuthMode != AuthModeOAuth {
		return false
	}
	v2Dir := filepath.Join(profileDir, "data", ".zcode", "v2")
	credsPath := filepath.Join(v2Dir, credentialsFileName)
	rawMap, err := readJSONMapFile(credsPath)
	if err != nil || len(rawMap) == 0 {
		return false
	}
	_, diskCreds, err := p.readAccountFromCredentialsMap(rawMap, credsPath, filepath.Join(v2Dir, settingsFileName))
	if err != nil || diskCreds.ZCodeJWTToken == "" {
		return false
	}
	cur := p.openCredentials(acc)
	if cur.ZCodeJWTToken == diskCreds.ZCodeJWTToken && cur.AccessToken == diskCreds.AccessToken {
		return false
	}
	sealed := p.sealCredentials(diskCreds)
	_, err = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed})
	return err == nil
}
