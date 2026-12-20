package antigravity

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/antigravity/hub"
	"motehalo/backend/internal/feature/antigravity/proto"
)

var (
	_ spi.CockpitExportCapable   = (*Plugin)(nil)
	_ spi.InstanceProcessCapable = (*Plugin)(nil)
	_ spi.TaskbarQuotaCapable    = (*Plugin)(nil)
)

func (p *Plugin) ProcessImageNames(targetVariant string) []string {
	if strings.EqualFold(strings.TrimSpace(targetVariant), "ide") {
		return []string{"Antigravity IDE.exe", "Antigravity.exe"}
	}
	return []string{"Antigravity.exe", "Antigravity IDE.exe"}
}

func (p *Plugin) ExportCockpitItem(acc spi.StoredAccount, rawCreds json.RawMessage) (map[string]any, bool) {
	pl := decodePayload(acc)
	var cm map[string]any
	_ = json.Unmarshal(rawCreds, &cm)
	rt := strings.TrimSpace(hostenv.FirstString(cm, "refreshToken", "refresh_token"))
	at := strings.TrimSpace(hostenv.FirstString(cm, "accessToken", "access_token"))
	item := map[string]any{
		"email": acc.Identity,
	}
	if rt != "" && !pl.PendingOAuth {
		item["refresh_token"] = rt
	}
	if at != "" && !pl.PendingOAuth {
		tokObj := map[string]any{"access_token": at}
		if rt != "" {
			tokObj["refresh_token"] = rt
		}
		if pl.TokenExpirySec > 0 {
			tokObj["expiry_timestamp"] = pl.TokenExpirySec
		}
		if pl.ProjectID != "" {
			tokObj["project_id"] = pl.ProjectID
		}
		if pl.IsGCPTos {
			tokObj["is_gcp_tos"] = true
		}
		item["token"] = tokObj
	}
	if pl.PendingOAuth {
		item["pending_oauth"] = true
	}
	if len(acc.Tags) > 0 {
		item["tags"] = acc.Tags
	}
	if acc.Notes != "" {
		item["notes"] = acc.Notes
	}
	if pl.ProjectID != "" {
		item["project_id"] = pl.ProjectID
	}
	if pl.IsGCPTos {
		item["is_gcp_tos"] = true
	}
	return item, true
}

func (p *Plugin) readKeyringCredentialMeta() (string, string) {
	if raw, found, err := p.svc.Host.Creds().Read(agCredSpec()); err == nil && found {
		return proto.ParseSystemCredentialMeta(raw)
	}
	return "", ""
}

func (p *Plugin) readFallbackCredentialMeta() (string, string) {
	if raw, err := os.ReadFile(p.fallbackPath()); err == nil {
		return proto.ParseSystemCredentialMeta(raw)
	}
	return "", ""
}

func (p *Plugin) readCLICredentialMeta() (string, string) {
	cliPath := filepath.Join(p.svc.Host.HomeDir(), ".gemini", "antigravity-cli", agCLISessionFileName)
	raw, err := os.ReadFile(cliPath)
	if err != nil {
		return "", ""
	}
	return proto.ParseSystemCredentialMeta(raw)
}

func (p *Plugin) matchAccountByRefreshToken(accs []spi.StoredAccount, rt string) (string, string) {
	if strings.TrimSpace(rt) == "" {
		return "", ""
	}
	for _, a := range accs {
		if p.openCredentials(a).RefreshToken == rt {
			return a.ID, spi.NonEmptyOr(a.Identity, a.DisplayName)
		}
	}
	return "", ""
}

func darwinCustomBundlePrefix(exePath string) string {
	norm := strings.ToLower(filepath.ToSlash(strings.TrimRight(strings.TrimSpace(exePath), "/")))
	if strings.HasSuffix(norm, ".app") {
		return norm + "/"
	}
	return ""
}

func matchesDarwinTargetProc(proc process.ProcessSnapshotEntry, target, customBundlePrefix string) bool {
	normCmd := strings.ToLower(strings.ReplaceAll(proc.Cmdline, `\`, "/"))
	if strings.Contains(normCmd, "/ai_instances/") {
		return false
	}
	if hub.AppBundleOwnerFromPath(proc.Exe) == target || hub.AppBundleOwnerFromPath(proc.Cmdline) == target {
		return true
	}
	if customBundlePrefix == "" {
		return false
	}
	normExe := strings.ToLower(strings.ReplaceAll(proc.Exe, `\`, "/"))
	return strings.Contains(normExe, customBundlePrefix) || strings.Contains(normCmd, customBundlePrefix)
}

func (p *Plugin) isTargetRunning(target, exePath string) bool {
	img := "Antigravity.exe"
	if target == "ide" {
		img = "Antigravity IDE.exe"
	}
	if p.svc.Host.Launcher().IsAnyImageRunning([]string{img}) {
		return true
	}
	if runtime.GOOS == "darwin" && p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		customPrefix := darwinCustomBundlePrefix(exePath)
		for _, proc := range process.SnapshotProcesses() {
			if matchesDarwinTargetProc(proc, target, customPrefix) {
				return true
			}
		}
	}
	return false
}

func (p *Plugin) reconcileClientTargets(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	deskExe := p.resolveTargetExecutable("desktop", gs.CustomClientPaths)
	ideExe := p.resolveTargetExecutable("ide", gs.CustomClientPaths)
	cliExe := p.resolveTargetExecutable("cli", gs.CustomClientPaths)
	stateDBs := p.stateDBPaths()
	hasCred, credPath := p.detectLocalCredential()
	deskRun := p.isTargetRunning("desktop", deskExe.ExePath)
	ideRun := p.isTargetRunning("ide", ideExe.ExePath)

	keyringRT, keyringEmail := p.readKeyringCredentialMeta()
	fbRT, fbEmail := p.readFallbackCredentialMeta()
	keyringID, keyringLabel := p.matchAccountByRefreshToken(accs, keyringRT)
	fbID, fbLabel := p.matchAccountByRefreshToken(accs, fbRT)

	deskRT := spi.NonEmptyOr(keyringRT, fbRT)
	deskID, deskLabel := keyringID, keyringLabel
	if deskID == "" {
		deskID, deskLabel = fbID, fbLabel
	}

	ideRT := ""
	for _, db := range stateDBs {
		if rt, err := readRefreshTokenFromStateDB(db); err == nil && rt != "" {
			ideRT = rt
			break
		}
	}
	ideID, ideLabel := p.matchAccountByRefreshToken(accs, ideRT)

	cliRT, cliEmail := p.readCLICredentialMeta()
	cliID, cliLabel := p.matchAccountByRefreshToken(accs, cliRT)

	matchedID := spi.NonEmptyOr(deskID, spi.NonEmptyOr(ideID, cliID))
	effectiveActive := spi.NonEmptyOr(matchedID, activeID)

	credSplit, splitMsg := detectDesktopCredentialSplit(keyringRT, keyringID, keyringLabel, keyringEmail, fbRT, fbID, fbLabel, fbEmail)
	if credSplit && p.svc.Events != nil {
		p.svc.Events.RecordUsageDrift(PlatformID, time.Now().UnixMilli())
	}
	if p.svc.Events != nil {
		if cliKey := strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(cliLabel, cliEmail))); cliKey != "" {
			p.svc.Events.RecordUsageTimeline(PlatformID+":cli", cliKey, time.Now().UnixMilli(), len(accs))
		}
	}
	warnings, detail := p.buildReconcileWarningsAndDetail(credSplit, splitMsg, deskID, ideID, ideRun, cliID, cliEmail, keyringEmail, effectiveActive)

	st := spi.ClientStatus{
		Platform:         PlatformID,
		DisplayName:      "Antigravity",
		Detected:         hasCred || deskExe.ExePath != "" || ideExe.ExePath != "" || cliExe.ExePath != "",
		Running:          deskRun || ideRun,
		CredentialPath:   credPath,
		ClientExePath:    spi.NonEmptyOr(deskExe.ExePath, ideExe.ExePath),
		ClientExeExists:  deskExe.ExePath != "" || ideExe.ExePath != "",
		InstallKind:      spi.NonEmptyOr(deskExe.InstallKind, ideExe.InstallKind),
		InstalledVersion: hub.ResolveInstalledDesktopVersion(spi.NonEmptyOr(deskExe.ExePath, ideExe.ExePath)),
		ActiveAccountID:  effectiveActive,
		DiskMatched:      matchedID != "",
		SyncWarning:      strings.Join(warnings, "；"),
		Detail:           detail,
		Targets: []spi.ClientTargetStatus{
			{
				ID: "desktop", Label: "Desktop",
				Detected: deskExe.ExePath != "" || deskRT != "", Running: deskRun, Path: deskExe.ExePath,
				ActiveAccountID: deskID, ActiveLabel: deskLabel,
				Synced: !credSplit && deskID != "" && deskID == effectiveActive,
				Detail: splitMsg,
			},
			{
				ID: "ide", Label: "IDE",
				Detected: ideExe.ExePath != "" || len(stateDBs) > 0, Running: ideRun, Path: ideExe.ExePath,
				ActiveAccountID: ideID, ActiveLabel: ideLabel,
				Synced: ideID != "" && ideID == effectiveActive,
			},
			{
				ID: "cli", Label: "agy CLI",
				Detected: cliExe.ExePath != "" || cliRT != "", Path: cliExe.ExePath,
				ActiveAccountID: cliID, ActiveLabel: cliLabel,
				Synced: cliID != "" && cliID == effectiveActive,
			},
		},
	}
	for _, a := range accs {
		if a.ID == st.ActiveAccountID {
			st.ActiveLabel = spi.NonEmptyOr(a.Identity, a.DisplayName)
			break
		}
	}
	return st, matchedID
}

func (p *Plugin) buildReconcileWarningsAndDetail(
	credSplit bool,
	splitMsg, deskID, ideID string,
	ideRun bool,
	cliID, cliEmail, keyringEmail, effectiveActive string,
) ([]string, string) {
	var warnings []string
	if credSplit {
		warnings = append(warnings, splitMsg)
	}
	if deskID != "" && ideID != "" && deskID != ideID {
		msg := i18n.T("antigravity.desktopIDEMismatch")
		if ideRun {
			msg += i18n.T("antigravity.ideRunningRestartHint")
		}
		warnings = append(warnings, msg)
	} else if ideRun && ideID != "" && effectiveActive != "" && ideID != effectiveActive {
		warnings = append(warnings, i18n.T("antigravity.ideMismatchActive"))
	}
	if cliID != "" && effectiveActive != "" && cliID != effectiveActive {
		warnings = append(warnings, i18n.T("antigravity.cliMismatchActive"))
	} else if cliEmail != "" && keyringEmail != "" && !strings.EqualFold(cliEmail, keyringEmail) {
		warnings = append(warnings, i18n.T("antigravity.cliKeyringMismatch", cliEmail, keyringEmail))
	}
	var detail string
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		if extSummary := hub.FormatExternalSharedSummary(hub.FindRunningExternalACPProcesses()); extSummary != "" {
			detail = i18n.T("antigravity.externalACPDetailPrefix") + extSummary
			if len(warnings) > 0 {
				warnings = append(warnings, i18n.T("antigravity.externalACPWarning", extSummary))
			}
		}
	}
	return warnings, detail
}

func detectDesktopCredentialSplit(keyringRT, keyringID, keyringLabel, keyringEmail, fbRT, fbID, fbLabel, fbEmail string) (bool, string) {
	if keyringRT == "" || fbRT == "" {
		return false, ""
	}
	mismatch := (keyringID != "" && fbID != "" && keyringID != fbID) ||
		(keyringEmail != "" && fbEmail != "" && !strings.EqualFold(keyringEmail, fbEmail)) ||
		((keyringID != "" || fbID != "") && keyringID != fbID)
	if !mismatch {
		return false, ""
	}
	left := spi.NonEmptyOr(keyringLabel, spi.NonEmptyOr(keyringEmail, i18n.T("antigravity.keyringAccountFallback")))
	right := spi.NonEmptyOr(fbLabel, spi.NonEmptyOr(fbEmail, i18n.T("antigravity.fallbackAccountFallback")))
	return true, i18n.T("antigravity.credentialSplitMsg", left, right)
}

func shortAGBucketTag(b QuotaBucket) string {
	raw := strings.ToLower(strings.TrimSpace(b.Label + " " + b.Key + " " + b.Group))
	switch {
	case strings.Contains(raw, "gemini"):
		return "G"
	case strings.Contains(raw, "claude"):
		return "C"
	default:
		r := []rune(strings.TrimSpace(spi.NonEmptyOr(b.Label, b.Key)))
		if len(r) == 0 {
			return "AI"
		}
		return strings.ToUpper(string(r[:1]))
	}
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, _ spi.AccountProjection, nowMs int64) contract.TaskbarAIPlatformQuota {
	q := decodeQuota(active)
	item := base
	item.ShortName = "AG"
	item.PrimaryLabel = "5h"
	item.PrimaryPct = -1
	item.PrimaryText = "--"
	item.SecondaryLabel = "7d"
	item.SecondaryPct = -1
	item.SecondaryText = "--"
	item.HasAlert = false
	if q == nil {
		return item
	}
	if tier := formatAntigravityDisplayTier(q.SubscriptionTier); strings.TrimSpace(q.SubscriptionTier) != "" && tier != "" {
		item.PlanBadge = tier
	}
	if len(q.Buckets) == 0 {
		return item
	}
	min5h, has5h, minWk, hasWk, minAll, effList := effectiveBuckets(q, nowMs)
	if has5h || hasWk {
		if has5h {
			item.PrimaryLabel = "5h"
			item.PrimaryPct = min5h
			item.PrimaryText = fmt.Sprintf("%d%%", min5h)
			if min5h < 20 {
				item.HasAlert = true
			}
		}
		if hasWk {
			item.SecondaryLabel = "7d"
			item.SecondaryPct = minWk
			item.SecondaryText = fmt.Sprintf("%d%%", minWk)
			if minWk < 20 {
				item.HasAlert = true
			}
		}
		if !has5h && hasWk {
			item.PrimaryLabel = "7d"
			item.PrimaryPct = minWk
			item.PrimaryText = fmt.Sprintf("%d%%", minWk)
			item.SecondaryLabel = ""
			item.SecondaryPct = -1
			item.SecondaryText = spi.NonEmptyOr(item.PlanBadge, item.AccountLabel)
		}
		return item
	}
	if minAll >= 0 && len(effList) > 0 {
		p0 := effList[0].Percentage
		item.PrimaryLabel = shortAGBucketTag(effList[0].Bucket)
		item.PrimaryPct = p0
		item.PrimaryText = fmt.Sprintf("%d%%", p0)
		if len(effList) >= 2 {
			p1 := effList[1].Percentage
			item.SecondaryLabel = shortAGBucketTag(effList[1].Bucket)
			item.SecondaryPct = p1
			item.SecondaryText = fmt.Sprintf("%d%%", p1)
		} else {
			item.SecondaryLabel = ""
			item.SecondaryPct = -1
			item.SecondaryText = spi.NonEmptyOr(item.PlanBadge, item.AccountLabel)
		}
		item.HasAlert = minAll < 20
	}
	return item
}

func (p *Plugin) FlushUsageCalibration() { p.Calibrator.Flush() }
