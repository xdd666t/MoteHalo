package workbuddy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
)

func (p *Plugin) authFilePath() string {
	return p.authFilePathFor(PartitionCN)
}

func (p *Plugin) authFilePathFor(partition string) string {
	fileName := specForPartition(partition).AuthFile
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", "CodeBuddyExtension", "Data", "Public", "auth", fileName)
	case "linux":
		return filepath.Join(p.svc.Host.HomeDir(), ".local", "share", "CodeBuddyExtension", "Data", "Public", "auth", fileName)
	default:
		return filepath.Join(p.svc.Host.LocalAppDir(), "CodeBuddyExtension", "Data", "Public", "auth", fileName)
	}
}

func (p *Plugin) electronDataDirForPartition(partition string) string {
	if p.svc.Host == nil {
		return ""
	}
	dirName := "WorkBuddy"
	if NormalizePartition(partition) == PartitionGlobal {
		dirName = "WorkBuddy AI"
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", dirName)
	case "linux":
		return filepath.Join(p.svc.Host.HomeDir(), ".config", dirName)
	default:
		return filepath.Join(p.svc.Host.AppDataDir(), dirName)
	}
}

func (p *Plugin) configRootForPartition(partition string) string {
	if p.svc.Host == nil {
		return ""
	}
	if NormalizePartition(partition) == PartitionGlobal {
		return filepath.Join(p.svc.Host.HomeDir(), ".workbuddy-ai")
	}
	return filepath.Join(p.svc.Host.HomeDir(), ".workbuddy")
}

func (p *Plugin) extensionDataDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	var base string
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support")
	case "linux":
		base = filepath.Join(p.svc.Host.HomeDir(), ".local", "share")
	default:
		base = p.svc.Host.LocalAppDir()
	}
	return []string{
		filepath.Join(base, "WorkBuddyExtension", "Data"),
		filepath.Join(base, "CodeBuddyExtension", "Data"),
	}
}

func (p *Plugin) readDiskUIDForPartition(ctx context.Context, authFile, partition string) (string, string) {
	raw, err := os.ReadFile(authFile)
	if err != nil || len(raw) == 0 {
		return "", ""
	}
	parsed, err := p.parseLocalSecretFor(ctx, partition, string(raw))
	if err != nil {
		return "", ""
	}
	return strings.TrimSpace(parsed.UID), strings.TrimSpace(parsed.EnterpriseID)
}

func (p *Plugin) captureSourceUIDBeforeSwitch(ctx context.Context, authFile, partition, targetUID string) (string, string) {
	cfg := p.loadSettings(ctx)
	if !cfg.ShareSessionsOnSwitch || strings.TrimSpace(targetUID) == "" {
		return "", ""
	}
	if uid, ent := p.readDiskUIDForPartition(ctx, authFile, partition); uid != "" && uid != targetUID {
		return uid, ent
	}
	return p.resolvePrevDiskUID(ctx, partition, targetUID)
}

func (p *Plugin) maybeTransferSessionsOnSwitch(ctx context.Context, sourceUID, sourceEnt string, target Payload) (string, string) {
	cfg := p.loadSettings(ctx)
	if !cfg.ShareSessionsOnSwitch || p.svc.Host == nil {
		return "", ""
	}
	targetUID := strings.TrimSpace(target.UID)
	if targetUID == "" || sourceUID == "" || sourceUID == targetUID {
		return "", ""
	}
	ns := "workbuddy"
	if NormalizePartition(target.Partition) == PartitionGlobal {
		ns = "workbuddy_ai"
	}
	backupRoot := filepath.Join(p.svc.Host.Paths().BackupsDir, "session_transfer", ns, fmt.Sprintf("%d", time.Now().UnixNano()))
	configDir := p.configRootForPartition(target.Partition)
	electronDir := p.electronDataDirForPartition(target.Partition)
	var extDirs []string
	if NormalizePartition(target.Partition) == PartitionCN {
		extDirs = p.extensionDataDirs()
	}
	rep, err := TransferLocalSessions(configDir, electronDir, extDirs, sourceUID, sourceEnt, targetUID, target.EnterpriseID, backupRoot)
	if err != nil {
		return "", i18n.T("workbuddy.sessionShareFailedPrefix") + err.Error()
	}
	total := rep.AddedConversations + rep.ReplacedConversations + rep.UpdatedSessionRows + rep.AddedPins
	if total == 0 {
		return "", ""
	}
	return i18n.T("workbuddy.sessionShareNote", rep.AddedConversations, rep.UpdatedSessionRows, rep.AddedPins), ""
}

func (p *Plugin) resolvePrevDiskUID(ctx context.Context, partition, targetUID string) (string, string) {
	if p.svc.Store == nil {
		return "", ""
	}
	prevID := p.svc.Store.GetActiveAccountID(ctx)
	if prevID == "" {
		return "", ""
	}
	prevAcc, ok, _ := p.svc.Store.GetAccount(ctx, prevID)
	if !ok {
		return "", ""
	}
	prevPl := decodePayload(prevAcc)
	if prevPl.Partition != NormalizePartition(partition) || strings.TrimSpace(prevPl.UID) == "" || prevPl.UID == targetUID {
		return "", ""
	}
	return strings.TrimSpace(prevPl.UID), strings.TrimSpace(prevPl.EnterpriseID)
}

func (p *Plugin) keyCachePtr(partition string) *wbKeyState {
	if NormalizePartition(partition) == PartitionGlobal {
		return &p.wbGlobalKeyCache
	}
	return &p.wbKeyCache
}

func (p *Plugin) cachedOfficialKey(partition string) *wbOfficialKey {
	p.wbKeyMu.Lock()
	defer p.wbKeyMu.Unlock()
	if p.WBKeyOverride != nil {
		return p.WBKeyOverride
	}
	return p.keyCachePtr(partition).Key
}

func (p *Plugin) getOfficialKeyFor(ctx context.Context, partition string) (*wbOfficialKey, error) {
	p.wbKeyMu.Lock()
	defer p.wbKeyMu.Unlock()
	if p.WBKeyOverride != nil {
		return p.WBKeyOverride, nil
	}
	cache := p.keyCachePtr(partition)
	if cache.Key != nil && time.Since(cache.LoadedAt) < wbKeyTTL {
		return cache.Key, nil
	}
	if cache.LastErrMsg != "" && time.Since(cache.FailedAt) < wbKeyRetryCooldown {
		return nil, errors.New(cache.LastErrMsg)
	}
	var customPaths map[string]string
	if p.svc.Store != nil {
		customPaths = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	spec := specForPartition(partition)
	exe := p.resolveExecutableForPartition(customPaths, partition).ExePath
	if exe == "" {
		msg := i18n.T("workbuddy.exeNotFoundForDecrypt", spec.DisplayName, hostenv.ClientPathSettingsHint(), spec.ExeNames[0])
		cache.FailedAt, cache.LastErrMsg = time.Now(), msg
		return nil, errors.New(msg)
	}
	nodeExe := officialWorkBuddyNodeExecutableFor(exe, partition)
	runCtx, cancel := context.WithTimeout(ctx, wbKeyTimeout)
	defer cancel()
	stdout, exitCode, err := process.RunCaptureWithEnv(runCtx, nodeExe, []string{"-e", wbOfficialKeyScript}, []string{"ELECTRON_RUN_AS_NODE=1"}, []string{"NODE_OPTIONS"}, 128)
	defer func() {
		for i := range stdout {
			stdout[i] = 0
		}
	}()
	if exitCode == wbBindingMissingExit {
		msg := i18n.T("workbuddy.keyVersionUnsupported")
		cache.FailedAt, cache.LastErrMsg = time.Now(), msg
		return nil, errors.New(msg)
	}
	if err != nil {
		msg := i18n.T("workbuddy.readOfficialKeyFailed", spec.DisplayName, nodeExe, err)
		cache.FailedAt, cache.LastErrMsg = time.Now(), msg
		return nil, errors.New(msg)
	}
	encoded := strings.TrimSpace(string(stdout))
	decoded, decErr := decodeStrictBase64(encoded)
	if len(encoded) != 44 || decErr != nil || len(decoded) != 32 {
		invalidMsg := wbCryptoInvalidMsg()
		cache.FailedAt, cache.LastErrMsg = time.Now(), invalidMsg
		return nil, errors.New(invalidMsg)
	}
	var raw [32]byte
	copy(raw[:], decoded)
	for i := range decoded {
		decoded[i] = 0
	}
	key := newWBOfficialKey(raw)
	*cache = wbKeyState{Key: key, LoadedAt: time.Now()}
	return key, nil
}

func (p *Plugin) invalidateOfficialKey(partition string) {
	p.wbKeyMu.Lock()
	cache := p.keyCachePtr(partition)
	cache.Key.Zeroize()
	cache.Key, cache.LoadedAt = nil, time.Time{}
	p.wbKeyMu.Unlock()
}
