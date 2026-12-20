package zed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
)

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	creds := p.openCredentials(acc)
	pl := decodePayload(acc)
	userID := spi.NonEmptyOr(creds.UserID, pl.UserID)
	if userID == "" || creds.AccessToken == "" {
		return spi.SwitchResult{}, errors.New(i18n.T("zed.missingCredRelogin"))
	}
	label := spi.NonEmptyOr(pl.GitHubLogin, spi.NonEmptyOr(acc.DisplayName, acc.Identity))

	restart := opts.ShouldRestartClient()
	taskID := opts.OperationID
	credTarget := zedCredTarget()
	p.svc.SwitchSafety.EmitStage(taskID, 1, 4, label, i18n.T("zed.stageSnapshot"))
	snapID := p.svc.SwitchSafety.CaptureSnapshot(PlatformID, nil, []platform.CredentialSpec{zedCredSpec("")})

	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	if restart && exe.ExePath != "" {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 4, label, i18n.T("zed.stageClosing"))
		if stopErr := p.StopClient(ctx, ""); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("zed.closeClientFailed"), stopErr)
		}
	}

	p.svc.SwitchSafety.EmitStage(taskID, 3, 4, label, i18n.T("zed.stageWriting")+hostenv.OSCredentialStoreLabel())
	if err := p.svc.Host.Creds().Write(zedCredSpec(userID), []byte(creds.AccessToken)); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, fmt.Errorf("%s: %w", i18n.T("zed.writeCredFailed"), err)
	}

	var warn string
	restarted := false
	if restart && exe.ExePath != "" {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitStage(taskID, 4, 4, label, i18n.T("zed.stageRestarting"))
		if err := p.LaunchClient(ctx, ""); err != nil {
			warn = err.Error()
		} else {
			restarted = true
		}
	}

	return spi.SwitchResult{
		Platform:      PlatformID,
		AccountID:     acc.ID,
		AccountLabel:  label,
		SnapshotID:    snapID,
		WrittenTarget: i18n.T("zed.wroteCred", hostenv.OSCredentialStoreLabel(), credTarget),
		Restarted:     restarted,
		RestartWarn:   warn,
	}, nil
}

func (p *Plugin) ImportLocal(ctx context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	if p.svc.Host == nil || p.svc.Host.Creds() == nil {
		return nil, errors.New(i18n.T("zed.credServiceUnavailable"))
	}
	credTarget := zedCredTarget()
	userID, accessTokenBytes, found, err := p.svc.Host.Creds().ReadWithUser(zedCredSpec(""))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("zed.readCredFailed"), err)
	}
	if !found {
		return nil, fmt.Errorf("%s", i18n.T("zed.localCredNotFound", credTarget))
	}
	userID = strings.TrimSpace(userID)
	accessToken := strings.TrimSpace(string(accessTokenBytes))
	if userID == "" || accessToken == "" {
		return nil, fmt.Errorf("%s", i18n.T("zed.localCredNotFound", credTarget))
	}
	cmd, err := p.buildUpsertFromCredentials(ctx, userID, accessToken, "")
	if err != nil {
		pl := Payload{UserID: userID, GitHubLogin: userID}
		cmd = spi.UpsertAccountCmd{
			Platform:          PlatformID,
			Identity:          userID,
			DisplayName:       userID,
			CredentialsSealed: p.sealCredentials(Credentials{UserID: userID, AccessToken: accessToken}),
			Payload:           hostenv.MustMarshalJSON(pl),
		}
	}
	cmd.SetActive = true
	return []spi.UpsertAccountCmd{cmd}, nil
}

func (p *Plugin) ImportAliases() []string {
	return []string{"zed"}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return []string{"zed_groups"}
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	pl, _ := hostenv.UnmarshalJSON[Payload](cmd.Payload)
	return strings.ToLower(spi.NonEmptyOr(pl.UserID, spi.NonEmptyOr(pl.GitHubLogin, spi.NonEmptyOr(cmd.Identity, cmd.ID))))
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}

func (p *Plugin) ClaimImportItem(raw map[string]any, sourceHint string) (spi.UpsertAccountCmd, bool, error) {
	hint := strings.ToLower(strings.TrimSpace(sourceHint))
	userID := hostenv.FirstString(raw, "user_id", "userId")
	accessToken := hostenv.FirstString(raw, "access_token", "accessToken")
	if accessToken == "" && hint == "zed" {
		accessToken = hostenv.FirstString(raw, "token")
	}
	if pub, ok := raw["public_account"].(map[string]any); ok {
		if userID == "" {
			userID = hostenv.FirstString(pub, "user_id", "userId")
		}
		if accessToken == "" {
			accessToken = hostenv.FirstString(pub, "access_token", "accessToken")
		}
	}
	if accessToken == "" || userID == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if hint != "" && hint != "zed" && hint != "auto" {
		if hostenv.FirstString(raw, "github_login", "plan_raw") == "" && !strings.HasPrefix(hostenv.FirstString(raw, "id"), "zed_") {
			return spi.UpsertAccountCmd{}, false, nil
		}
	}
	if hostenv.FirstString(raw, "windsurf_api_key", "github_access_token", "oidc_client_id") != "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	githubLogin := hostenv.FirstString(raw, "github_login", "githubLogin")
	displayName := hostenv.FirstString(raw, "display_name", "displayName")
	planRaw := hostenv.FirstString(raw, "plan_raw", "planRaw")
	avatarURL := hostenv.FirstString(raw, "avatar_url", "avatarUrl")
	pl := Payload{
		UserID:      userID,
		GitHubLogin: githubLogin,
		DisplayName: displayName,
		AvatarURL:   avatarURL,
		PlanRaw:     planRaw,
	}
	identity := spi.NonEmptyOr(githubLogin, userID)
	idSeed := spi.NonEmptyOr(hostenv.FirstString(raw, "id"), "zed_"+strings.ToLower(userID))
	return spi.UpsertAccountCmd{
		ID:                idSeed,
		Platform:          PlatformID,
		Identity:          identity,
		DisplayName:       spi.NonEmptyOr(displayName, identity),
		CredentialsSealed: p.sealCredentials(Credentials{UserID: userID, AccessToken: accessToken}),
		Payload:           hostenv.MustMarshalJSON(pl),
		Tags:              hostenv.ExtractStringSlice(raw, "tags"),
		Notes:             hostenv.FirstString(raw, "notes"),
		ImportRefKeys:     []string{userID, githubLogin, hostenv.FirstString(raw, "id")},
		CreatedAt:         hostenv.ParseTimestampMs(raw["created_at"]),
		LastUsedAt:        hostenv.ParseTimestampMs(raw["last_used"]),
	}, true, nil
}

func (p *Plugin) ImportTokens(ctx context.Context, text string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New(i18n.T("zed.pastePrompt"))
	}
	cmds := p.parseZedJSONImportCmds(trimmed)
	if len(cmds) == 0 {
		cmds = p.parseZedLineImportCmds(ctx, trimmed)
	}
	if len(cmds) == 0 {
		return 0, 0, errors.New(i18n.T("zed.unrecognizedCred"))
	}
	var added, updated int
	for _, cmd := range cmds {
		_, created, err := p.svc.Store.UpsertAccount(ctx, cmd)
		if err != nil {
			return added, updated, err
		}
		if created {
			added++
		} else {
			updated++
		}
	}
	return added, updated, nil
}

func (p *Plugin) parseZedJSONImportCmds(trimmed string) []spi.UpsertAccountCmd {
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return nil
	}
	var anyVal any
	if err := json.Unmarshal([]byte(trimmed), &anyVal); err != nil {
		return nil
	}
	var cmds []spi.UpsertAccountCmd
	for _, it := range extractZedJSONObjects(anyVal) {
		if cmd, ok, err := p.ClaimImportItem(it, "zed"); err == nil && ok {
			cmds = append(cmds, cmd)
		}
	}
	return cmds
}

func extractZedJSONObjects(anyVal any) []map[string]any {
	var items []map[string]any
	switch x := anyVal.(type) {
	case []any:
		for _, el := range x {
			if m, ok := el.(map[string]any); ok {
				items = append(items, m)
			}
		}
	case map[string]any:
		if arr, ok := x["accounts"].([]any); ok {
			return extractZedJSONObjects(arr)
		}
		items = append(items, x)
	}
	return items
}

func (p *Plugin) parseZedLineImportCmds(ctx context.Context, trimmed string) []spi.UpsertAccountCmd {
	var cmds []spi.UpsertAccountCmd
	for _, line := range strings.Split(trimmed, "\n") {
		uid, tok, ok := splitZedCredentialLine(line)
		if !ok {
			continue
		}
		cmd, err := p.buildUpsertFromCredentials(ctx, uid, tok, "")
		if err != nil {
			cmd = spi.UpsertAccountCmd{
				Platform:          PlatformID,
				Identity:          uid,
				DisplayName:       uid,
				CredentialsSealed: p.sealCredentials(Credentials{UserID: uid, AccessToken: tok}),
				Payload:           hostenv.MustMarshalJSON(Payload{UserID: uid, GitHubLogin: uid}),
			}
		}
		cmds = append(cmds, cmd)
	}
	return cmds
}

func splitZedCredentialLine(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", "", false
	}
	if idx := strings.Index(line, ":"); idx > 0 {
		uid, tok := strings.TrimSpace(line[:idx]), strings.TrimSpace(line[idx+1:])
		return uid, tok, uid != "" && tok != ""
	}
	if parts := strings.Fields(line); len(parts) >= 2 {
		uid, tok := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		return uid, tok, uid != "" && tok != ""
	}
	return "", "", false
}
