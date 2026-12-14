package workbuddy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

type Plugin struct {
	svc              spi.RuntimeServices
	APIBase          string
	GlobalAPIBase    string
	wbKeyMu          sync.Mutex
	wbKeyCache       wbKeyState
	wbGlobalKeyCache wbKeyState
	WBKeyOverride    *wbOfficialKey
	scanner          *wbUsageScanner
	calibrator       *usage.QuotaCalibrator
}

var (
	_ spi.PlatformPlugin   = (*Plugin)(nil)
	_ spi.OAuthCapable     = (*Plugin)(nil)
	_ spi.CheckinCapable   = (*Plugin)(nil)
	_ spi.InstanceCapable  = (*Plugin)(nil)
	_ spi.UsageCapable            = (*Plugin)(nil)
	_ spi.UsageRecoveryCapable    = (*Plugin)(nil)
	_ spi.UsageCalibrationCapable = (*Plugin)(nil)
	_ spi.AutoGuardCapable = (*Plugin)(nil)
	_ spi.TransferCapable       = (*Plugin)(nil)
	_ spi.SettingsCapable       = (*Plugin)(nil)
	_ spi.TokenKeepaliveCapable = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{
		APIBase:       "https://copilot.tencent.com",
		GlobalAPIBase: wbAIBaseURL,
	}
}

func (p *Plugin) apiBaseFor(partition string) string {
	if NormalizePartition(partition) == PartitionGlobal {
		return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.GlobalAPIBase), wbAIBaseURL), "/")
	}
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.APIBase), "https://copilot.tencent.com"), "/")
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
	cacheDir := ""
	if svc.Host != nil && svc.Host.Paths().DataDir != "" {
		cacheDir = filepath.Join(svc.Host.Paths().DataDir, "ai_usage", PlatformID)
	}
	p.scanner = newWBUsageScanner(cacheDir)
	p.calibrator = usage.NewQuotaCalibrator(cacheDir)
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		AccessToken:  hostenv.FirstString(m, "accessToken"),
		RefreshToken: hostenv.FirstString(m, "refreshToken"),
		AuthRaw:      hostenv.FirstString(m, "authRaw"),
		ProfileRaw:   hostenv.FirstString(m, "profileRaw"),
		QuotaRaw:     hostenv.FirstString(m, "quotaRaw"),
	}
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := map[string]any{}
	if c.AccessToken != "" {
		m["accessToken"] = c.AccessToken
	}
	if c.RefreshToken != "" {
		m["refreshToken"] = c.RefreshToken
	}
	if c.AuthRaw != "" {
		m["authRaw"] = c.AuthRaw
	}
	if c.ProfileRaw != "" {
		m["profileRaw"] = c.ProfileRaw
	}
	if c.QuotaRaw != "" {
		m["quotaRaw"] = c.QuotaRaw
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) resolveExecutableForPartition(customPaths map[string]string, partition string) spi.ExecutableTarget {
	spec := specForPartition(partition)
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[spec.PathKey]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
		if spec.IsCN {
			if c := strings.TrimSpace(customPaths[PlatformID]); c != "" && hostenv.AppTargetExists(c) {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
			}
		}
	}
	if p.svc.Host != nil && runtime.GOOS != "windows" {
		if runtime.GOOS == "darwin" {
			if found := findWorkBuddyMacApp(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), spec.IsCN); found != "" {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
			}
		} else {
			linuxBins := []string{"workbuddy-ai", "workbuddy"}
			linuxPaths := []string{"/usr/bin/workbuddy-ai", "/opt/WorkBuddy AI/workbuddy-ai"}
			if spec.IsCN {
				linuxBins = []string{"workbuddy-cn", "workbuddy"}
				linuxPaths = []string{"/usr/bin/workbuddy-cn", "/usr/bin/workbuddy", "/opt/WorkBuddy/workbuddy"}
			}
			if found := hostenv.FindDesktopApp(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), nil, linuxBins, linuxPaths); found != "" {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
			}
		}
	}
	if runtime.GOOS == "windows" && p.svc.Host != nil {
		local := p.svc.Host.LocalAppDir()
		exeName := spec.ExeNames[0]
		var cands []string
		for _, dirName := range spec.InstallDirs {
			cands = append(cands,
				filepath.Join(local, "Programs", dirName, exeName),
				filepath.Join(local, dirName, exeName),
			)
		}
		if !p.svc.Host.IsolatedHost() {
			for _, envKey := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)"} {
				if pf := os.Getenv(envKey); pf != "" {
					for _, dirName := range spec.InstallDirs {
						cands = append(cands, filepath.Join(pf, dirName, exeName))
					}
				}
			}
		}
		for _, c := range cands {
			if hostenv.FileExistsRegular(c) {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
			}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	if t := p.resolveExecutableForPartition(customPaths, PartitionCN); t.ExePath != "" {
		return t
	}
	return p.resolveExecutableForPartition(customPaths, PartitionGlobal)
}

func workbuddyMacAppPathFilters(partition string) []string {
	if strings.TrimSpace(partition) != "" {
		if NormalizePartition(partition) == PartitionGlobal {
			return []string{"WorkBuddyAI.app/", "WorkBuddy Global.app/"}
		}
		return []string{"WorkBuddy.app/"}
	}
	return []string{"WorkBuddy.app/", "WorkBuddyAI.app/", "WorkBuddy Global.app/"}
}

func (p *Plugin) StopClient(ctx context.Context, target string) error {
	if strings.TrimSpace(target) != "" {
		return p.svc.Host.Launcher().StopProcessTree(ctx, specForPartition(target).ExeNames, workbuddyMacAppPathFilters(target), 6*time.Second)
	}
	return p.svc.Host.Launcher().StopProcessTree(ctx, []string{"WorkBuddy.exe", "WorkBuddy-app.exe", "WorkBuddyAI.exe", "WorkBuddyAI-app.exe"}, workbuddyMacAppPathFilters(""), 6*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, target string) error {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	var exe spi.ExecutableTarget
	if strings.TrimSpace(target) != "" {
		exe = p.resolveExecutableForPartition(gs.CustomClientPaths, target)
	} else {
		exe = p.ResolveExecutable(gs.CustomClientPaths)
	}
	if exe.ExePath == "" {
		return errors.New("未检测到本机 WorkBuddy 客户端路径，请在设置中指定")
	}
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, nil, nil, "")
	return err
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	exe := p.ResolveExecutable(gs.CustomClientPaths)
	hasCred, credPath := p.detectLocalCredential()
	running := p.svc.Host.Launcher().IsAnyMatchingRunning(
		[]string{"WorkBuddy.exe", "WorkBuddy-app.exe", "WorkBuddyAI.exe", "WorkBuddyAI-app.exe"},
		workbuddyMacAppPathFilters(""),
	)
	matchedID := p.identifyDiskAccount(ctx, accs)

	st := spi.ClientStatus{
		Platform: PlatformID, DisplayName: "WorkBuddy",
		Detected: hasCred || exe.ExePath != "", Running: running,
		CredentialPath: credPath, ClientExePath: exe.ExePath, ClientExeExists: exe.ExePath != "",
		InstallKind: exe.InstallKind, ActiveAccountID: spi.NonEmptyOr(matchedID, activeID),
		DiskMatched: matchedID != "",
	}
	for _, a := range accs {
		if a.ID == st.ActiveAccountID {
			pl := decodePayload(a)
			st.ActiveLabel = spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(a.DisplayName, a.Identity))
			break
		}
	}
	return st, matchedID
}

func (p *Plugin) identifyDiskAccount(ctx context.Context, accs []spi.StoredAccount) string {
	for _, part := range []string{PartitionCN, PartitionGlobal} {
		authFile := p.authFilePathFor(part)
		if !hostenv.FileExistsRegular(authFile) || hostenv.FileExistsRegular(logoutMarkerPath(authFile)) {
			continue
		}
		raw, err := os.ReadFile(authFile)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		if containsWBEncryptedWrapper(doc) {
			cached := p.cachedOfficialKey(part)
			if cached == nil && p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
				fetchCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				if key, kErr := p.getOfficialKeyFor(fetchCtx, part); kErr == nil {
					cached = key
				}
				cancel()
			}
			if cached != nil {
				_ = decodeWBSessionWithKey(doc, cached)
			}
		}
		accObj, _ := doc["account"].(map[string]any)
		uid := spi.NonEmptyOr(hostenv.FirstString(doc, "uid"), hostenv.FirstString(accObj, "uid", "id"))
		email := spi.NonEmptyOr(hostenv.FirstString(doc, "email"), hostenv.FirstString(accObj, "email"))
		if uid == "" {
			if tok := extractWBJSONAccessToken(doc); tok != "" {
				uid, _ = extractWBTokenParts(tok)
			}
		}
		for _, a := range accs {
			pl := decodePayload(a)
			if pl.Partition != part {
				continue
			}
			if (uid != "" && strings.EqualFold(pl.UID, uid)) || (strings.Contains(email, "@") && strings.EqualFold(a.Identity, email)) {
				return a.ID
			}
		}
	}
	return ""
}

func (p *Plugin) ImportAliases() []string {
	return []string{PlatformID, PartitionGlobal}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return nil
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	return strings.ToLower(cmd.ID)
}

// ClaimImportItem 认领 cockpit-tools / JSON 导出的 WorkBuddy 账号（保留 auth_raw / profile_raw / quota_raw / 签到与标签）。
func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	hintLow := strings.ToLower(strings.TrimSpace(hint))
	isWBHint := hintLow == PlatformID || strings.Contains(hintLow, "workbuddy")

	authRawObj, _ := raw["auth_raw"].(map[string]any)
	if authRawObj == nil {
		authRawObj, _ = raw["auth"].(map[string]any)
	}
	if authRawObj == nil {
		if rawStr := hostenv.FirstString(raw, "authRaw"); rawStr != "" {
			_ = json.Unmarshal([]byte(rawStr), &authRawObj)
		}
	}
	profileRawObj, _ := raw["profile_raw"].(map[string]any)
	if profileRawObj == nil {
		profileRawObj, _ = raw["account"].(map[string]any)
	}
	if profileRawObj == nil {
		if rawStr := hostenv.FirstString(raw, "profileRaw"); rawStr != "" {
			_ = json.Unmarshal([]byte(rawStr), &profileRawObj)
		}
	}
	quotaRawObj, _ := raw["quota_raw"].(map[string]any)

	tok := hostenv.FirstString(raw, "access_token", "accessToken", "token")
	if tok == "" && authRawObj != nil {
		tok = hostenv.FirstString(authRawObj, "accessToken", "access_token")
	}
	if tok == "" && isWBHint {
		tok = hostenv.FirstString(raw, "raw_token")
	}
	if tok == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	hasWBShape := isWBHint ||
		hostenv.FirstString(raw, "enterprise_id", "enterpriseId", "domain") == wbDefaultDomain ||
		quotaRawObj != nil || profileRawObj != nil || authRawObj != nil ||
		raw["payment_type"] != nil || raw["dosage_notify_code"] != nil || raw["checkin_streak"] != nil
	if !hasWBShape {
		return spi.UpsertAccountCmd{}, false, nil
	}

	uidFromTok, cleanTok := extractWBTokenParts(tok)
	uid := spi.NonEmptyOr(hostenv.FirstString(raw, "uid"), spi.NonEmptyOr(hostenv.FirstString(profileRawObj, "uid", "id"), uidFromTok))
	nick := spi.NonEmptyOr(hostenv.FirstString(raw, "nickname", "name", "displayName"), hostenv.FirstString(profileRawObj, "nickname", "label"))
	email := spi.NonEmptyOr(hostenv.FirstString(raw, "email"), spi.NonEmptyOr(hostenv.FirstString(profileRawObj, "email"), spi.NonEmptyOr(nick, spi.NonEmptyOr(uid, "unknown"))))
	entID := spi.NonEmptyOr(hostenv.FirstString(raw, "enterprise_id", "enterpriseId"), hostenv.FirstString(profileRawObj, "enterpriseId", "enterprise_id"))
	entName := spi.NonEmptyOr(hostenv.FirstString(raw, "enterprise_name", "enterpriseName"), hostenv.FirstString(profileRawObj, "enterpriseName", "enterprise_name"))
	domain := spi.NonEmptyOr(hostenv.FirstString(raw, "domain"), hostenv.FirstString(authRawObj, "domain"))
	payType := hostenv.FirstString(raw, "payment_type", "paymentType")
	expAt := parseWBTokenExpiryMs(raw)
	if expAt == 0 && authRawObj != nil {
		expAt = parseWBTokenExpiryMs(authRawObj)
	}

	var checkin *CheckinInfo
	if streak, hasStreak := hostenv.JSONInt64Field(raw, "checkin_streak", "checkinStreak"); hasStreak || raw["last_checkin_time"] != nil {
		lastTs, _ := hostenv.JSONInt64Field(raw, "last_checkin_time", "lastCheckinTime")
		lastMs := hostenv.ParseTimestampMs(lastTs)
		checkedToday := lastMs > 0 && time.UnixMilli(lastMs).Format("2006-01-02") == time.Now().Format("2006-01-02")
		var todayCredit int64
		if rw, ok := raw["checkin_rewards"].(map[string]any); ok {
			todayCredit, _ = hostenv.JSONInt64Field(rw, "credit", "todayCredit")
		}
		checkin = &CheckinInfo{
			CheckedInToday: checkedToday,
			Active:         true,
			StreakDays:     int(streak),
			TodayCredit:    todayCredit,
			LastCheckinAt:  lastMs,
		}
	}

	rawID := hostenv.FirstString(raw, "id")
	part := PartitionCN
	if hintLow == PartitionGlobal || strings.HasPrefix(strings.ToLower(rawID), "workbuddy_ai_") || strings.Contains(strings.ToLower(domain), "workbuddy.ai") {
		part = PartitionGlobal
	} else if rawPart := hostenv.FirstString(raw, "partition", "partitionKey"); rawPart != "" {
		part = NormalizePartition(rawPart)
	}
	if !specForPartition(part).IsCN {
		checkin = nil
	}
	pl := Payload{
		Partition: part,
		UID: uid, Nickname: nick, EnterpriseID: entID, EnterpriseName: entName,
		Domain: domain, TokenType: spi.NonEmptyOr(hostenv.FirstString(raw, "token_type", "tokenType"), spi.NonEmptyOr(hostenv.FirstString(authRawObj, "tokenType", "token_type"), "Bearer")),
		ExpiresAt: expAt, PaymentType: payType, Checkin: checkin,
	}
	creds := Credentials{
		AccessToken:  cleanTok,
		RefreshToken: spi.NonEmptyOr(hostenv.FirstString(raw, "refresh_token", "refreshToken"), hostenv.FirstString(authRawObj, "refreshToken", "refresh_token")),
	}
	if authRawObj != nil {
		if b, err := json.Marshal(authRawObj); err == nil {
			creds.AuthRaw = string(b)
		}
	}
	if profileRawObj != nil {
		if b, err := json.Marshal(profileRawObj); err == nil {
			creds.ProfileRaw = string(b)
		}
	}
	var quotaRaw json.RawMessage
	if quotaRawObj != nil {
		if b, err := json.Marshal(quotaRawObj); err == nil {
			creds.QuotaRaw = string(b)
		}
		if q := buildQuotaFromRaw(quotaRawObj, profileRawObj, payType, time.Now().UnixMilli()); q != nil {
			quotaRaw = hostenv.MustMarshalJSON(q)
		}
	} else if qm, ok := raw["quota"].(map[string]any); ok && len(qm) > 0 {
		if b, err := json.Marshal(qm); err == nil {
			var q Quota
			if json.Unmarshal(b, &q) == nil {
				quotaRaw = b
			}
		}
	}
	var refs []string
	for _, r := range []string{email, uid, hostenv.FirstString(raw, "id")} {
		if r != "" {
			refs = append(refs, strings.ToLower(r))
		}
	}
	seed := spi.NonEmptyOr(uid, spi.NonEmptyOr(email, cleanTok))
	idPrefix := "workbuddy"
	if part == PartitionGlobal {
		idPrefix = PartitionGlobal
	}
	return spi.UpsertAccountCmd{
		ID: spi.StableID(idPrefix, seed), Platform: PlatformID, PartitionKey: part, Identity: email, DisplayName: nick,
		Tags:  hostenv.ExtractStringSlice(raw, "tags"),
		Notes: hostenv.FirstString(raw, "notes", "note", "account_note"),
		CredentialsSealed: p.sealCredentials(creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		Quota:             quotaRaw,
		ImportRefKeys:     refs,
	}, true, nil
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	acc.Credentials = hostenv.StripJSONKeys(acc.Credentials, "quotaRaw")
	return acc
}
