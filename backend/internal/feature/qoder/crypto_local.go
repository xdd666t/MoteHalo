package qoder

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
	"motehalo/backend/internal/feature/qoder/codec"
)

const (
	qoderDesktopAuthFile = codec.DesktopAuthFile
	qoderCLIUserFile     = codec.CLIUserFile
	qoderCLIMachineFile  = codec.CLIMachineFile

	qoderIDEKeyUserInfo        = "secret://aicoding.auth.userInfo"
	qoderIDEKeyUserPlan        = "secret://aicoding.auth.userPlan"
	qoderIDEKeyCreditUsage     = "secret://aicoding.auth.creditUsage"
	qoderIDEKeyEnterpriseUsage = "secret://aicoding.auth.enterpriseUsage"
)

var (
	qoderDesktopOverlayFiles = codec.DesktopOverlayFiles
	fromClientProfile        = codec.FromClientProfile
	parseQoderImportItems    = codec.ParseImportItems
)

type upsertInput = codec.UpsertInput

func (p *Plugin) detectLocalCredential(ch string) (bool, string) {
	spec := specForChannel(ch)
	deskFile := filepath.Join(p.desktopDir(spec.Channel), qoderDesktopAuthFile)
	if hostenv.FileExistsRegular(deskFile) {
		return true, deskFile
	}
	cliFile := filepath.Join(p.cliDir(spec.Channel), qoderCLIUserFile)
	if hostenv.FileExistsRegular(cliFile) {
		return true, cliFile
	}
	if spec.SupportsIDE {
		dbPath := p.ideStateDBPathForChannel(spec.Channel, nil)
		if hostenv.FileExistsRegular(dbPath) {
			return true, dbPath
		}
	}
	return false, deskFile
}

func (p *Plugin) readLocalForChannel(ch string) (upsertInput, error) {
	spec := specForChannel(ch)
	deskDir := p.desktopDir(spec.Channel)
	if raw, err := os.ReadFile(filepath.Join(deskDir, qoderDesktopAuthFile)); err == nil && len(raw) > 0 {
		if plain, dErr := platform.DecryptElectronSafeStorage(deskDir, raw); dErr == nil {
			var obj map[string]any
			if json.Unmarshal(plain, &obj) == nil && obj != nil {
				if in, pErr := fromClientProfile(obj, spec.Channel); pErr == nil {
					return in, nil
				}
			}
		}
	}
	cliDir := p.cliDir(spec.Channel)
	if raw, err := os.ReadFile(filepath.Join(cliDir, qoderCLIUserFile)); err == nil && len(raw) > 0 {
		if plain, dErr := decryptCLIBytes(cliDir, raw); dErr == nil {
			var obj map[string]any
			if json.Unmarshal(plain, &obj) == nil && obj != nil {
				if in, pErr := fromClientProfile(obj, spec.Channel); pErr == nil {
					return in, nil
				}
			}
		}
	}
	if spec.SupportsIDE {
		if in, err := p.readIDEStateDBForChannel(spec.Channel); err == nil {
			return in, nil
		}
	}
	return upsertInput{}, errors.New(i18n.T("qoder.localAuthNotFoundTarget", spec.DisplayName))
}

func (p *Plugin) readIDEStateDBForChannel(ch string) (upsertInput, error) {
	spec := specForChannel(ch)
	ideRoot := p.ideDataRootForChannel(spec.Channel, nil)
	dbPath := filepath.Join(ideRoot, "User", "globalStorage", "state.vscdb")
	if !hostenv.FileExistsRegular(dbPath) {
		return upsertInput{}, errors.New(i18n.T("qoder.ideStateDBMissing"))
	}
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro&_busy_timeout=2000", filepath.ToSlash(dbPath)))
	if err != nil {
		return upsertInput{}, err
	}
	defer db.Close()

	info := codec.ReadIDESecretJSON(db, ideRoot, qoderIDEKeyUserInfo)
	if info == nil {
		return upsertInput{}, errors.New(i18n.T("qoder.ideStateDBMissingCred"))
	}
	plan := codec.ReadIDESecretJSON(db, ideRoot, qoderIDEKeyUserPlan)
	personalUsage := codec.ReadIDESecretJSON(db, ideRoot, qoderIDEKeyCreditUsage)
	enterpriseUsage := codec.ReadIDESecretJSON(db, ideRoot, qoderIDEKeyEnterpriseUsage)
	usage := personalUsage
	if enterpriseUsage != nil {
		mode := "enterprise"
		if personalUsage != nil {
			mode = "hybrid"
		}
		usage = map[string]any{
			"displayMode":     mode,
			"qoderUsage":      personalUsage,
			"enterpriseUsage": enterpriseUsage,
		}
	}
	if err := validateChannelMarker(info, plan, spec.Channel); err != nil {
		return upsertInput{}, err
	}
	tok := hostenv.FirstString(info, "token", "securityOauthToken", "accessToken", "access_token")
	if tok == "" {
		return upsertInput{}, errors.New("QODER_NATIVE_TOKEN_MISSING")
	}
	return upsertInput{
		Email:          strings.ToLower(spi.NonEmptyOr(hostenv.FirstString(info, "email"), "unknown@qoder.local")),
		UserID:         hostenv.FirstString(info, "id", "user_id", "uid"),
		DisplayName:    hostenv.FirstString(info, "name", "nickname"),
		Channel:        spec.Channel,
		ExpiresAt:      parseQoderMillis(info["expireTime"]),
		AccessToken:    tok,
		RefreshToken:   hostenv.FirstString(info, "refreshToken", "refresh_token"),
		UserInfoRaw:    info,
		UserPlanRaw:    plan,
		CreditUsageRaw: usage,
	}, nil
}

func (p *Plugin) buildUpsertCmd(in upsertInput, forceID string) (spi.UpsertAccountCmd, error) {
	ch := NormalizeChannel(in.Channel)
	spec := specForChannel(ch)
	if err := validateChannelMarker(in.UserInfoRaw, in.UserPlanRaw, ch); err != nil {
		return spi.UpsertAccountCmd{}, err
	}
	info := hostenv.DeepCloneJSONMap(in.UserInfoRaw)
	if info == nil {
		info = map[string]any{}
	}
	info["login_source"] = spec.Marker
	if in.AccessToken != "" {
		info["token"] = in.AccessToken
	}
	if in.RefreshToken != "" {
		info["refreshToken"] = in.RefreshToken
	}

	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" {
		email = "unknown@qoder.local"
	}
	pl := Payload{
		UserID: in.UserID, DisplayName: in.DisplayName, Channel: ch,
		PlanType: in.PlanType, VerifiedOpenAPIHost: in.VerifiedOpenAPIHost, ExpiresAt: in.ExpiresAt,
	}
	var quotaRaw json.RawMessage
	if in.CreditUsageRaw != nil || in.UserPlanRaw != nil {
		q := parseQoderQuota(info, in.UserPlanRaw, in.CreditUsageRaw, pl.PlanType)
		if q != nil && q.PlanTag != "" && q.PlanTag != "UNKNOWN" {
			pl.PlanType = q.PlanTag
		}
		quotaRaw = hostenv.MustMarshalJSON(q)
	}
	seed := ch + ":" + strings.ToLower(spi.NonEmptyOr(in.UserID, spi.NonEmptyOr(email, in.AccessToken)))
	id := spi.NonEmptyOr(strings.TrimSpace(forceID), spi.StableID("qd", seed))
	return spi.UpsertAccountCmd{
		ID:           id,
		Platform:     PlatformID,
		Identity:     email,
		DisplayName:  spi.NonEmptyOr(in.DisplayName, email),
		PartitionKey: ch,
		CredentialsSealed: p.sealCredentials(Credentials{
			AccessToken: strings.TrimSpace(in.AccessToken), RefreshToken: strings.TrimSpace(in.RefreshToken),
			UserInfoRaw: info, UserPlanRaw: in.UserPlanRaw, CreditUsageRaw: in.CreditUsageRaw,
		}),
		Payload:  hostenv.MustMarshalJSON(pl),
		Quota:    quotaRaw,
		MarkUsed: true,
	}, nil
}

func (p *Plugin) ImportLocal(_ context.Context, target string) ([]spi.UpsertAccountCmd, error) {
	channels := allQoderChannels
	if c := strings.TrimSpace(target); c != "" && c != "all" && c != PlatformID {
		channels = []string{NormalizeChannel(c)}
	}
	var cmds []spi.UpsertAccountCmd
	var lastErr error
	for _, ch := range channels {
		in, err := p.readLocalForChannel(ch)
		if err != nil {
			lastErr = err
			continue
		}
		cmd, err := p.buildUpsertCmd(in, "")
		if err != nil {
			lastErr = err
			continue
		}
		cmd.SetActive = true
		cmds = append(cmds, cmd)
	}
	if len(cmds) == 0 {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, errors.New(i18n.T("qoder.localAuthNotFound"))
	}
	return cmds, nil
}

func (p *Plugin) ImportTokens(ctx context.Context, text, channelHint string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New(i18n.T("qoder.enterExportJSON"))
	}
	items := parseQoderImportItems(trimmed)
	if len(items) == 0 {
		return 0, 0, errors.New(i18n.T("qoder.noValidJSONCred"))
	}
	added, updated := 0, 0
	var lastErr error
	for _, m := range items {
		cmd, ok, err := p.ClaimImportItem(m, spi.NonEmptyOr(channelHint, PlatformID))
		if err != nil {
			lastErr = err
			continue
		}
		if !ok {
			continue
		}
		acc, isNew, err := p.svc.Store.UpsertAccount(ctx, cmd)
		if err != nil {
			lastErr = err
			continue
		}
		if isNew {
			added++
		} else {
			updated++
		}
		_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
	}
	if added+updated == 0 {
		if lastErr != nil {
			return 0, 0, lastErr
		}
		return 0, 0, errors.New(i18n.T("qoder.importNone"))
	}
	return added, updated, nil
}
