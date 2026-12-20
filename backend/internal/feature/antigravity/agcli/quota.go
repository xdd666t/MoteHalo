package agcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/proxy"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
	_ "motehalo/backend/internal/feature/antigravity/locales"
	"motehalo/backend/internal/feature/antigravity/proto"
)

const (
	agCLIMinMajor        = 1
	agCLIMinMinor        = 5
	agCLIMinPatch        = 22
	agCLIUsageTimeout    = 30 * time.Second
	agCLICreditsTimeout  = 12 * time.Second
	agCLIVersionTimeout  = 8 * time.Second
	agCLIMaxConcurrent   = 2
	agCLIRegionRejection = "your current account is not eligible for antigravity, because it is not currently available in your location"
)

var (
	agCLISemaphore  = make(chan struct{}, agCLIMaxConcurrent)
	agSemverRe      = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)
	agTokenRedactRe = regexp.MustCompile(`(?i)(Bearer\s+[A-Za-z0-9._~+/=-]{8,}|ya29\.[A-Za-z0-9._-]{8,}|1//[A-Za-z0-9._-]{8,}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{4,})`)
	agProxyRedactRe = regexp.MustCompile(`(?i)((?:https?|socks5h?)://)([^:@/\s]+:[^@/\s]+@)`)
)

type QuotaOutcome struct {
	Quota              *proto.Quota
	RenewedAccess      string
	RenewedRef         string
	RenewedIDTok       string
	RenewedExpiry      int64
	MissingAICodeScope bool
}

type QuotaError struct {
	Code          string
	Message       string
	ValidationURL string
}

func (e *QuotaError) Error() string { return e.Message }

func defaultCLIRunner(ctx context.Context, binary string, args []string, workDir string, extraEnv, removeEnv []string) (process.CaptureResult, error) {
	return process.RunCaptured(ctx, process.CaptureOptions{
		Name: "agy-cli", Executable: binary, Args: args, WorkDir: workDir,
		ExtraEnv: extraEnv, RemoveEnvKeys: removeEnv, MaxOutputBytes: 256 * 1024,
	})
}

func (m *Manager) getCLIRunner() CLIRunner {
	if m.AgyRunner != nil {
		return m.AgyRunner
	}
	return defaultCLIRunner
}

func ParseVersion(raw []byte) (string, [3]int, bool) {
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(line), "agy "), "v")
		if trimmed == "" {
			continue
		}
		if match := agSemverRe.FindStringSubmatch(trimmed); len(match) == 4 {
			maj, _ := strconv.Atoi(match[1])
			minor, _ := strconv.Atoi(match[2])
			pat, _ := strconv.Atoi(match[3])
			return fmt.Sprintf("%d.%d.%d", maj, minor, pat), [3]int{maj, minor, pat}, true
		}
	}
	return "", [3]int{}, false
}

func IsVersionCompatible(ver [3]int) bool {
	if ver[0] != agCLIMinMajor {
		return ver[0] > agCLIMinMajor
	}
	if ver[1] != agCLIMinMinor {
		return ver[1] > agCLIMinMinor
	}
	return ver[2] >= agCLIMinPatch
}

func (m *Manager) FetchQuotaViaCLI(ctx context.Context, acc spi.StoredAccount, pl proto.Payload, creds proto.Credentials, force bool) (*QuotaOutcome, *QuotaError) {
	binary := strings.TrimSpace(m.AgyBinaryOverride)
	if binary == "" {
		binary = m.DetectBinary()
	}
	if binary == "" {
		return nil, &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_REQUIRED", Message: i18n.T("antigravity.cliRequired")}
	}
	if pl.PendingOAuth || creds.RefreshToken == "" {
		return nil, &QuotaError{Code: "ANTIGRAVITY_QUOTA_AUTH_REQUIRED", Message: i18n.T("antigravity.missingRefreshToken")}
	}
	select {
	case agCLISemaphore <- struct{}{}:
		defer func() { <-agCLISemaphore }()
	case <-ctx.Done():
		return nil, &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_TIMEOUT", Message: ctx.Err().Error()}
	}
	tmpHome, cleanupHome, err := m.prepareCLIHome(acc)
	if err != nil {
		return nil, &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_IO", Message: i18n.T("antigravity.createIsolatedDirFailedPrefix") + err.Error()}
	}
	defer cleanupHome()

	extraEnv, proxyEnv, removeEnv, closeBridge, proxyErr := m.buildCLIRunEnv(ctx, acc.ID, tmpHome)
	if proxyErr != nil {
		return nil, proxyErr
	}
	defer closeBridge()

	runner := m.getCLIRunner()
	if verErr := m.verifyCLIVersionCached(ctx, runner, binary, tmpHome, extraEnv, removeEnv); verErr != nil {
		return nil, verErr
	}
	profileDir, tokenFile, credBytes, expSec, writeErr := writeCLISessionCreds(tmpHome, acc.Identity, pl, creds)
	if writeErr != nil {
		return nil, writeErr
	}
	quota, qErr := runCLIUsageQuery(ctx, runner, binary, tmpHome, profileDir, acc.Identity, creds, extraEnv, removeEnv)
	if qErr != nil {
		return nil, qErr
	}
	out := &QuotaOutcome{
		Quota:              quota,
		MissingAICodeScope: HasMissingAICodeScopeLog(profileDir),
	}
	if renewed, ok := readCLIRenewedToken(tokenFile, creds.AccessToken, creds.RefreshToken, creds.IDToken, expSec); ok {
		out.RenewedAccess, out.RenewedRef, out.RenewedIDTok, out.RenewedExpiry = renewed.access, renewed.refresh, renewed.idToken, renewed.expirySec
	}
	// 仅显式单账号手动强刷同步套餐/模型/Credits；全部后台、前台、智能、批量与全量刷新均严格仅跑 agy usage --json。
	if force && !spi.IsAutoVerifyRefresh(ctx) && !spi.IsQuotaOnlyRefresh(ctx) {
		skipCredits := ShouldSkipCreditsProbe(pl, out.MissingAICodeScope)
		if m.enrichQuotaWithACPAndCredits(ctx, runner, binary, tmpHome, profileDir, tokenFile, credBytes, extraEnv, proxyEnv, removeEnv, acc.Identity, quota, skipCredits) {
			out.MissingAICodeScope = true
		}
	}
	return out, nil
}

func (m *Manager) buildCLIRunEnv(ctx context.Context, accID, tmpHome string) (extraEnv, proxyEnv, removeEnv []string, closeFn func(), qErr *QuotaError) {
	extraEnv = []string{
		"HOME=" + tmpHome, "USERPROFILE=" + tmpHome, "TMPDIR=" + tmpHome, "TMP=" + tmpHome, "TEMP=" + tmpHome,
		"GEMINI_HOME=" + filepath.Join(tmpHome, ".gemini"),
		proto.DesktopForceEnv + "=1", proto.CLIForceProfileEnv + "=1",
		"AGY_CLI_NONINTERACTIVE_HEADLESS=1", "AGY_CLI_DISABLE_AUTO_UPDATE=true",
	}
	removeEnv = []string{
		"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "AGY_ADC_AUTH",
		"GOOGLE_GEMINI_BASE_URL", "CLOUD_CODE_URL", "ANTIGRAVITY_GEMINI_DIR", "ANTIGRAVITY_APP_DATA_DIR", "JETSKI_OAUTH_TOKEN",
		"GOOGLE_CLOUD_PROJECT", "GOOGLE_CLOUD_QUOTA_PROJECT", "AGY_ACP_CCPA_PROJECT",
	}
	proxySpec, hasCtxProxy := proxy.ResolvedProxyFromContext(ctx)
	if !hasCtxProxy && m.deps.Svc.Proxy != nil {
		proxySpec = m.deps.Svc.Proxy.ResolveEffectiveForAccount(proto.PlatformID, accID)
	}
	if proxySpec.FailClosed && proxySpec.Mode == spi.ProxyModeProfile && proxySpec.Host == "" {
		return nil, nil, nil, func() {}, &QuotaError{Code: "ANTIGRAVITY_QUOTA_PROXY_MISSING", Message: i18n.T("antigravity.failClosedProxyMissing")}
	}
	closeFn = func() {}
	bridgeURL := ""
	if proxySpec.NeedsLocalBridge() {
		br, brErr := proxy.StartLocalProxyBridge(proxySpec)
		if brErr != nil {
			return nil, nil, nil, closeFn, &QuotaError{Code: "ANTIGRAVITY_QUOTA_PROXY_BRIDGE", Message: brErr.Error()}
		}
		closeFn = br.Close
		bridgeURL = br.ProxyURL()
	}
	_, proxyEnv, proxyRemoveEnv := proxy.BuildLaunchArtifacts(proxySpec, bridgeURL)
	extraEnv = append(extraEnv, proxyEnv...)
	removeEnv = append(removeEnv, proxyRemoveEnv...)
	return extraEnv, proxyEnv, removeEnv, closeFn, nil
}

func writeCLISessionCreds(tmpHome, identity string, pl proto.Payload, creds proto.Credentials) (profileDir, tokenFile string, credBytes []byte, expSec int64, qErr *QuotaError) {
	profileDir = filepath.Join(tmpHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return "", "", nil, 0, &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_IO", Message: err.Error()}
	}
	expSec = pl.TokenExpirySec
	if expSec <= 0 {
		expSec = time.Now().Unix() + 300
	}
	credMap := map[string]any{
		"token": map[string]any{
			"access_token":  creds.AccessToken,
			"token_type":    "Bearer",
			"refresh_token": creds.RefreshToken,
			"expiry":        time.Unix(expSec, 0).UTC().Format("2006-01-02T15:04:05.000000Z"),
		},
		"auth_method":    "consumer",
		"id_token_email": identity,
	}
	if creds.IDToken != "" {
		credMap["id_token"] = creds.IDToken
	}
	credBytes, _ = json.Marshal(credMap)
	tokenFile = filepath.Join(profileDir, proto.CLISessionFileName)
	if err := persistence.AtomicWriteFile(tokenFile, credBytes, 0o600); err != nil {
		return "", "", nil, 0, &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_IO", Message: err.Error()}
	}
	return profileDir, tokenFile, credBytes, expSec, nil
}

func runCLIUsageQuery(ctx context.Context, runner CLIRunner, binary, tmpHome, profileDir, identity string, creds proto.Credentials, extraEnv, removeEnv []string) (*proto.Quota, *QuotaError) {
	resetRunCLILog(profileDir)
	usageCtx, usageCancel := context.WithTimeout(ctx, agCLIUsageTimeout)
	usageRes, usageErr := runner(usageCtx, binary, []string{"usage", "--json"}, tmpHome, extraEnv, removeEnv)
	usageCancel()
	if errors.Is(usageErr, context.DeadlineExceeded) {
		return nil, &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_TIMEOUT", Message: i18n.T("antigravity.usageTimeout")}
	}
	quota, parseErr := ParseUsageOutput(usageRes.Stdout, usageRes.Stderr, usageErr == nil && usageRes.ExitCode == 0)
	if parseErr != nil {
		return nil, enrichCLIUsageError(parseErr, profileDir, identity, creds, usageRes.Stdout, usageRes.Stderr)
	}
	if !VerifyProfileIdentity(profileDir, identity) {
		return nil, &QuotaError{
			Code:    "AGY_CLI_ISOLATION_MISMATCH",
			Message: i18n.T("antigravity.isolationMismatch"),
		}
	}
	return quota, nil
}

func enrichCLIUsageError(parseErr *QuotaError, profileDir, identity string, creds proto.Credentials, stdout, stderr []byte) *QuotaError {
	var cliLogBytes []byte
	if parseErr.Code == "VALIDATION_REQUIRED" || parseErr.Code == "ANTIGRAVITY_QUOTA_CLI_FAILED" || parseErr.Code == "ANTIGRAVITY_QUOTA_AUTH_REQUIRED" {
		cliLogBytes, _ = readTailBytes(filepath.Join(profileDir, "cli.log"), 64*1024)
		if parseErr.Code != "VALIDATION_REQUIRED" {
			if logErr := classifySpecificError(string(cliLogBytes)); logErr != nil {
				logErr.Message = parseErr.Message
				parseErr = logErr
			}
		}
	}
	if parseErr.Code == "VALIDATION_REQUIRED" {
		parseErr.ValidationURL = proto.ExtractGoogleValidationURL(identity, stdout, stderr, cliLogBytes)
	}
	parseErr.Message = SanitizeDiagnosticText(parseErr.Message, creds.AccessToken, creds.RefreshToken, creds.IDToken)
	return parseErr
}

func (m *Manager) enrichQuotaWithACPAndCredits(ctx context.Context, runner CLIRunner, binary, tmpHome, profileDir, tokenFile string, credBytes []byte, extraEnv, proxyEnv, removeEnv []string, identity string, quota *proto.Quota, skipCredits bool) bool {
	acpCredBytes := credBytes
	if freshBytes, readErr := os.ReadFile(tokenFile); readErr == nil && len(freshBytes) > 0 {
		acpCredBytes = freshBytes
	}
	var wg sync.WaitGroup
	var creditsOut uint64
	var hasCredits bool
	var missingScope bool
	var acpMeta *ACPMetadata

	if !skipCredits {
		wg.Add(1)
		go func() {
			defer wg.Done()
			credCtx, credCancel := context.WithTimeout(ctx, agCLICreditsTimeout)
			credRes, credErr := runner(credCtx, binary, []string{"-p", "/credits", "--output-format", "json", "--print-timeout", "10s"}, tmpHome, extraEnv, removeEnv)
			credCancel()
			if credErr == nil && credRes.ExitCode == 0 {
				if credits, ok := parseCreditsOutput(credRes.Stdout); ok {
					creditsOut, hasCredits = credits, true
				}
			}
			if !hasCredits && HasMissingAICodeScopeLog(profileDir) {
				missingScope = true
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		acpMeta = m.fetchACPMetadataViaCLI(ctx, binary, tmpHome, acpCredBytes, proxyEnv, removeEnv, identity)
	}()
	wg.Wait()

	if hasCredits {
		quota.Credits = append(quota.Credits, proto.Credit{CreditType: "AI_CREDITS", Amount: strconv.FormatUint(creditsOut, 10)})
	}
	ApplyACPMetadataToQuota(quota, acpMeta)
	return missingScope
}

func (m *Manager) verifyCLIVersionCached(ctx context.Context, runner CLIRunner, binary, tmpHome string, extraEnv, removeEnv []string) *QuotaError {
	useCache := m.AgyRunner == nil
	var statSize, statModNano int64
	if useCache {
		if info, err := os.Stat(binary); err == nil {
			statSize, statModNano = info.Size(), info.ModTime().UnixNano()
			m.verMu.Lock()
			if m.verChecked && m.verBin == binary && m.verSize == statSize && m.verModNano == statModNano {
				cachedErr := m.verErr
				m.verMu.Unlock()
				return cachedErr
			}
			m.verMu.Unlock()
		} else {
			useCache = false
		}
	}
	verCtx, verCancel := context.WithTimeout(ctx, agCLIVersionTimeout)
	verRes, verErr := runner(verCtx, binary, []string{"--version"}, tmpHome, extraEnv, removeEnv)
	verCancel()
	if verErr != nil || verRes.ExitCode != 0 {
		return &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_IO", Message: i18n.T("antigravity.probeLocalCLIVersionFailed")}
	}
	var resultErr *QuotaError
	if _, parsedVer, okVer := ParseVersion(verRes.Stdout); !okVer || !IsVersionCompatible(parsedVer) {
		resultErr = &QuotaError{
			Code:    "ANTIGRAVITY_QUOTA_CLI_OUTDATED",
			Message: i18n.T("antigravity.cliVersionOutdated", agCLIMinMajor, agCLIMinMinor, agCLIMinPatch),
		}
	}
	if useCache {
		m.verMu.Lock()
		m.verBin, m.verSize, m.verModNano, m.verChecked, m.verErr = binary, statSize, statModNano, true, resultErr
		m.verMu.Unlock()
	}
	return resultErr
}

type usageEnvelope struct {
	Status  string `json:"status"`
	Error   string `json:"error"`
	Command *struct {
		Name string `json:"name"`
		Data struct {
			Groups []struct {
				Buckets []usageEnvelopeBucket `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type usageEnvelopeBucket struct {
	ID                string   `json:"id"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
	Disabled          bool     `json:"disabled"`
}

func ParseUsageOutput(stdout, stderr []byte, success bool) (*proto.Quota, *QuotaError) {
	var envelope usageEnvelope
	if json.Unmarshal(stdout, &envelope) != nil || !success || !strings.EqualFold(envelope.Status, "SUCCESS") || envelope.Command == nil {
		return nil, classifyFailedUsageEnvelope(envelope.Error, stdout, stderr)
	}
	if strings.TrimPrefix(strings.TrimSpace(envelope.Command.Name), "/") != "usage" {
		return nil, &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_INVALID_RESPONSE", Message: i18n.T("antigravity.usageResponseMismatch")}
	}
	q := &proto.Quota{UpdatedAt: time.Now().UnixMilli()}
	for _, grp := range envelope.Command.Data.Groups {
		for _, b := range grp.Buckets {
			if bucket, ok := decodeUsageBucket(b); ok {
				q.Buckets = append(q.Buckets, bucket)
			}
		}
	}
	if len(q.Buckets) == 0 {
		return nil, &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_INVALID_RESPONSE", Message: i18n.T("antigravity.usageBucketsEmpty")}
	}
	sort.Slice(q.Buckets, func(i, j int) bool { return proto.BucketOrder(q.Buckets[i].Key) < proto.BucketOrder(q.Buckets[j].Key) })
	return q, nil
}

func classifyFailedUsageEnvelope(envelopeErr string, stdout, stderr []byte) *QuotaError {
	combined := envelopeErr + "\n" + string(stdout) + "\n" + string(stderr)
	detail := extractSanitizedStderr(envelopeErr, stdout, stderr)
	if specErr := classifySpecificError(combined); specErr != nil {
		specErr.Message = spi.NonEmptyOr(detail, specErr.Message)
		return specErr
	}
	low := strings.ToLower(combined)
	if strings.Contains(low, "auth required") || strings.Contains(low, "authentication required") || strings.Contains(low, "re-authenticate") ||
		strings.Contains(low, "unauthenticated") || strings.Contains(low, "not authenticated") ||
		strings.Contains(low, "you are not logged into antigravity") || strings.Contains(low, "please sign in") {
		return &QuotaError{Code: "ANTIGRAVITY_QUOTA_AUTH_REQUIRED", Message: spi.NonEmptyOr(detail, i18n.T("antigravity.cliAuthRequired"))}
	}
	return &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_FAILED", Message: spi.NonEmptyOr(detail, i18n.T("antigravity.cliFailedFallback"))}
}

func decodeUsageBucket(b usageEnvelopeBucket) (proto.QuotaBucket, bool) {
	if b.Disabled || strings.TrimSpace(b.ID) == "" || b.RemainingFraction == nil || proto.IsRetiredArgonBucket(b.ID) {
		return proto.QuotaBucket{}, false
	}
	frac := *b.RemainingFraction
	if frac < 0 || frac > 1 {
		return proto.QuotaBucket{}, false
	}
	period := strings.TrimSpace(b.Window)
	if period == "" {
		if strings.HasSuffix(b.ID, "weekly") {
			period = "weekly"
		} else if strings.HasSuffix(b.ID, "5h") {
			period = "5h"
		}
	}
	groupKey := proto.NormalizeBucketGroupKey(b.ID, period)
	canonicalKey := groupKey
	if period != "" {
		canonicalKey = groupKey + ":" + period
	}
	resetRaw := strings.TrimSpace(b.ResetTime)
	fracCopy := frac
	return proto.QuotaBucket{
		Key: canonicalKey, Group: groupKey, Period: period, Label: proto.FormatBucketLabel(groupKey, period),
		Percentage: int(frac*100 + 0.5), RemainingFraction: &fracCopy,
		ResetAt: hostenv.ParseTimestampMs(resetRaw), ResetRaw: resetRaw, Exhausted: frac == 0,
	}, true
}

func classifySpecificError(text string) *QuotaError {
	low := strings.ToLower(text)
	switch {
	case strings.Contains(low, "invalid_grant"):
		return &QuotaError{Code: "INVALID_GRANT", Message: i18n.T("antigravity.invalidGrant")}
	case strings.Contains(low, "account_disabled") || strings.Contains(low, "account has been disabled"):
		return &QuotaError{Code: "ACCOUNT_DISABLED", Message: i18n.T("antigravity.accountDisabled")}
	case strings.Contains(low, "validation_required") || strings.Contains(low, "verify your account"):
		return &QuotaError{Code: "VALIDATION_REQUIRED", Message: "Verify your account to continue."}
	case strings.Contains(low, "subscription_required") || strings.Contains(low, "subscription required"):
		return &QuotaError{Code: "SUBSCRIPTION_REQUIRED", Message: i18n.T("antigravity.subscriptionRequired")}
	case strings.Contains(low, agCLIRegionRejection):
		return &QuotaError{Code: "ANTIGRAVITY_QUOTA_CLI_REGION_INELIGIBLE", Message: i18n.T("antigravity.regionIneligible")}
	default:
		return nil
	}
}

func parseCreditsOutput(stdout []byte) (uint64, bool) {
	var doc struct {
		Status  string `json:"status"`
		Command *struct {
			Name string `json:"name"`
			Data struct {
				RemainingCredits uint64 `json:"remaining_credits"`
			} `json:"data"`
		} `json:"command"`
	}
	if json.Unmarshal(stdout, &doc) != nil || !strings.EqualFold(doc.Status, "SUCCESS") || doc.Command == nil {
		return 0, false
	}
	if strings.TrimPrefix(strings.TrimSpace(doc.Command.Name), "/") != "credits" {
		return 0, false
	}
	return doc.Command.Data.RemainingCredits, true
}

func SanitizeDiagnosticText(raw string, extraSecrets ...string) string {
	s := raw
	for _, sec := range extraSecrets {
		if trimmed := strings.TrimSpace(sec); len(trimmed) >= 8 {
			s = strings.ReplaceAll(s, trimmed, "[REDACTED]")
		}
	}
	s = agTokenRedactRe.ReplaceAllString(s, "[REDACTED]")
	s = agProxyRedactRe.ReplaceAllString(s, "${1}***:***@")
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if len(s) > 240 {
		s = s[:240] + "…"
	}
	return s
}

func extractSanitizedStderr(envelopeErr string, stdout, stderr []byte) string {
	if s := SanitizeDiagnosticText(envelopeErr); s != "" {
		return s
	}
	for _, src := range [][]byte{stderr, stdout} {
		if line := findDiagnosticErrorLine(src); line != "" {
			return SanitizeDiagnosticText(line)
		}
	}
	return ""
}

func findDiagnosticErrorLine(src []byte) string {
	var lastNonEmpty string
	for _, line := range strings.Split(string(src), "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		lastNonEmpty = t
		up := strings.ToUpper(t)
		if strings.Contains(up, "AGY_ERROR:") || strings.HasPrefix(up, "ERROR:") || strings.Contains(up, " ERROR:") {
			return t
		}
	}
	if lastNonEmpty != "" && !strings.HasPrefix(lastNonEmpty, "{") {
		return lastNonEmpty
	}
	return ""
}

func readTailBytes(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, sErr := f.Stat(); sErr == nil && st.Size() > maxBytes {
		_, _ = f.Seek(st.Size()-maxBytes, 0)
	}
	buf := make([]byte, maxBytes)
	n, err := f.Read(buf)
	if n <= 0 {
		return nil, err
	}
	return buf[:n], nil
}

func VerifyProfileIdentity(profileDir, expectedEmail string) bool {
	buf, err := readTailBytes(filepath.Join(profileDir, "cli.log"), 512*1024)
	if err != nil || len(buf) == 0 {
		return false
	}
	lines := strings.Split(string(buf), "\n")
	if !hasFileTokenStorageLog(lines) {
		return false
	}
	target := strings.ToLower(strings.TrimSpace(expectedEmail))
	if target == "" || strings.HasSuffix(target, "@pending.local") {
		return true
	}
	return matchLatestLoggedEmail(lines, target)
}

func hasFileTokenStorageLog(lines []string) bool {
	for _, line := range lines {
		if strings.Contains(line, "composite_token_storage.go:") && strings.Contains(line, "Using file-based token storage") {
			return true
		}
	}
	return false
}

func matchLatestLoggedEmail(lines []string, target string) bool {
	for i := len(lines) - 1; i >= 0; i-- {
		if !strings.Contains(lines[i], "server_oauth.go:") {
			continue
		}
		_, tail, found := strings.Cut(lines[i], "applyAuthResult: email=")
		if !found {
			continue
		}
		if fields := strings.Fields(tail); len(fields) > 0 {
			cand := strings.ToLower(strings.Trim(fields[0], `",;`))
			if strings.Contains(cand, "@") {
				return cand == target
			}
		}
	}
	return false
}
