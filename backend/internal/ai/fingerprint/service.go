package fingerprint

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

// Service 管理粘性设备指纹档案生成、宿主采集与账号绑定（完全平台无关，目录由平台插件提供）。
type Service struct {
	repo          *store.Repository
	HostDataRoots func(platformID string) []string
}

func NewService(repo *store.Repository, hostDataRoots func(platformID string) []string) *Service {
	return &Service{repo: repo, HostDataRoots: hostDataRoots}
}

func RandomHex64() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func FormatSqmUUID(uuidLower string) string {
	clean := strings.Trim(strings.TrimSpace(uuidLower), "{}")
	if clean == "" {
		clean = spi.RandomUUIDv4()
	}
	return "{" + strings.ToUpper(clean) + "}"
}

func NewGeneratedProfile(name, platformHint string) spi.DeviceFingerprintProfile {
	now := time.Now().UnixMilli()
	devID := spi.RandomUUIDv4()
	sqmRaw := spi.RandomUUIDv4()
	if strings.TrimSpace(name) == "" {
		name = i18n.T("ai.fingerprint.defaultIsolatedName", i18n.Vars{"id": devID[:6]})
	}
	return spi.DeviceFingerprintProfile{
		ID:               "fp_" + spi.RandomHex(5),
		Name:             strings.TrimSpace(name),
		Source:           "generated",
		PlatformHint:     strings.ToLower(strings.TrimSpace(platformHint)),
		MachineID:        RandomHex64(),
		MacMachineID:     RandomHex64(),
		DevDeviceID:      devID,
		SqmID:            FormatSqmUUID(sqmRaw),
		ServiceMachineID: devID,
		CLIMachineID:     spi.RandomUUIDv4(),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
}

func NormalizeProfile(fp spi.DeviceFingerprintProfile) spi.DeviceFingerprintProfile {
	if strings.TrimSpace(fp.MachineID) == "" {
		fp.MachineID = RandomHex64()
	}
	if strings.TrimSpace(fp.MacMachineID) == "" {
		fp.MacMachineID = RandomHex64()
	}
	if strings.TrimSpace(fp.DevDeviceID) == "" {
		fp.DevDeviceID = spi.RandomUUIDv4()
	}
	if strings.TrimSpace(fp.SqmID) == "" {
		fp.SqmID = FormatSqmUUID(spi.RandomUUIDv4())
	} else if !strings.HasPrefix(fp.SqmID, "{") {
		fp.SqmID = FormatSqmUUID(fp.SqmID)
	}
	if strings.TrimSpace(fp.ServiceMachineID) == "" {
		fp.ServiceMachineID = fp.DevDeviceID
	}
	if strings.TrimSpace(fp.CLIMachineID) == "" {
		fp.CLIMachineID = fp.DevDeviceID
	}
	if strings.TrimSpace(fp.Source) == "" {
		fp.Source = "generated"
	}
	return fp
}

func NormalizeMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case spi.FingerprintModeBoundProfile:
		return spi.FingerprintModeBoundProfile
	case spi.FingerprintModeSystemDefault:
		return spi.FingerprintModeSystemDefault
	default:
		return spi.FingerprintModeAutoIsolated
	}
}

func ShortLabel(fp *spi.DeviceFingerprintProfile) string {
	if fp == nil {
		return ""
	}
	if len(fp.DevDeviceID) >= 8 {
		return fp.DevDeviceID[:8]
	}
	if len(fp.MachineID) >= 8 {
		return fp.MachineID[:8]
	}
	return fp.ID
}

func (s *Service) ListProfiles(ctx context.Context) []spi.DeviceFingerprintProfile {
	list, _ := s.repo.ListFingerprintProfiles(ctx)
	return list
}

func (s *Service) GenerateProfile(ctx context.Context, name, platformHint string) (spi.DeviceFingerprintProfile, error) {
	fp := NewGeneratedProfile(name, platformHint)
	return fp, s.repo.SaveFingerprintProfile(ctx, fp)
}

func (s *Service) UpsertProfile(ctx context.Context, in spi.FingerprintProfileInput) (spi.DeviceFingerprintProfile, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return spi.DeviceFingerprintProfile{}, errors.New(i18n.T("ai.fingerprint.nameRequired"))
	}
	now := time.Now().UnixMilli()
	existingList, _ := s.repo.ListFingerprintProfiles(ctx)
	var existing *spi.DeviceFingerprintProfile
	if strings.TrimSpace(in.ID) != "" {
		for i := range existingList {
			if existingList[i].ID == strings.TrimSpace(in.ID) {
				cp := existingList[i]
				existing = &cp
				break
			}
		}
	}
	var fp spi.DeviceFingerprintProfile
	if existing != nil {
		fp = *existing
		fp.Name = name
		if strings.TrimSpace(in.PlatformHint) != "" {
			fp.PlatformHint = strings.ToLower(strings.TrimSpace(in.PlatformHint))
		}
		if strings.TrimSpace(in.MachineID) != "" {
			fp.MachineID = strings.TrimSpace(in.MachineID)
		}
		if strings.TrimSpace(in.MacMachineID) != "" {
			fp.MacMachineID = strings.TrimSpace(in.MacMachineID)
		}
		if strings.TrimSpace(in.DevDeviceID) != "" {
			fp.DevDeviceID = strings.TrimSpace(in.DevDeviceID)
		}
		if strings.TrimSpace(in.SqmID) != "" {
			fp.SqmID = FormatSqmUUID(in.SqmID)
		}
		if strings.TrimSpace(in.ServiceMachineID) != "" {
			fp.ServiceMachineID = strings.TrimSpace(in.ServiceMachineID)
		}
		if strings.TrimSpace(in.CLIMachineID) != "" {
			fp.CLIMachineID = strings.TrimSpace(in.CLIMachineID)
		}
		fp.Notes = strings.TrimSpace(in.Notes)
		fp.UpdatedAt = now
	} else {
		fp = spi.DeviceFingerprintProfile{
			ID:               "fp_" + spi.RandomHex(5),
			Name:             name,
			Source:           "manual",
			PlatformHint:     strings.ToLower(strings.TrimSpace(in.PlatformHint)),
			MachineID:        strings.TrimSpace(in.MachineID),
			MacMachineID:     strings.TrimSpace(in.MacMachineID),
			DevDeviceID:      strings.TrimSpace(in.DevDeviceID),
			SqmID:            strings.TrimSpace(in.SqmID),
			ServiceMachineID: strings.TrimSpace(in.ServiceMachineID),
			CLIMachineID:     strings.TrimSpace(in.CLIMachineID),
			Notes:            strings.TrimSpace(in.Notes),
			CreatedAt:        now,
			UpdatedAt:        now,
		}
	}
	fp = NormalizeProfile(fp)
	return fp, s.repo.SaveFingerprintProfile(ctx, fp)
}

func (s *Service) CaptureHostFingerprint(ctx context.Context, platformID, name string) (spi.DeviceFingerprintProfile, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	fp, ok := s.ReadHostPlatformFingerprint(plat)
	if !ok {
		return spi.DeviceFingerprintProfile{}, fmt.Errorf("%s", i18n.T("ai.fingerprint.hostCaptureNotFound", i18n.Vars{"platform": plat}))
	}
	now := time.Now().UnixMilli()
	fp.ID = "fp_" + spi.RandomHex(5)
	if strings.TrimSpace(name) != "" {
		fp.Name = strings.TrimSpace(name)
	} else {
		fp.Name = i18n.T("ai.fingerprint.defaultHostName", i18n.Vars{"platform": strings.ToUpper(plat), "short": ShortLabel(&fp)})
	}
	fp.Source = "captured_host"
	fp.PlatformHint = plat
	fp.CreatedAt = now
	fp.UpdatedAt = now
	fp = NormalizeProfile(fp)
	return fp, s.repo.SaveFingerprintProfile(ctx, fp)
}

func (s *Service) DeleteProfile(ctx context.Context, fpID string) error {
	if err := s.repo.DeleteFingerprintProfile(ctx, fpID); err != nil {
		return err
	}
	// 同步解绑引用该指纹档案的多开实例
	insts, _ := s.repo.ListInstances(ctx, "")
	for _, inst := range insts {
		if inst.FingerprintID == strings.TrimSpace(fpID) {
			inst.FingerprintID = ""
			inst.FingerprintMode = spi.FingerprintModeAutoIsolated
			_ = s.repo.SaveInstance(ctx, inst)
		}
	}
	return nil
}

func (s *Service) SetAccountBinding(ctx context.Context, platformID, accountID, fpID string) error {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	accID := strings.TrimSpace(accountID)
	if plat == "" || accID == "" {
		return errors.New(i18n.T("ai.fingerprint.missingPlatformOrAccount"))
	}
	fid := strings.TrimSpace(fpID)
	if fid != "" {
		profiles, _ := s.repo.ListFingerprintProfiles(ctx)
		found := false
		for _, p := range profiles {
			if p.ID == fid {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s", i18n.T("ai.fingerprint.profileNotFound", i18n.Vars{"id": fid}))
		}
	}
	return s.repo.SetAccountFingerprintBinding(ctx, plat+":"+accID, fid)
}

func (s *Service) ResolveEffective(ctx context.Context, inst spi.ManagedInstance) (*spi.DeviceFingerprintProfile, string) {
	profiles, _ := s.repo.ListFingerprintProfiles(ctx)
	find := func(id string) (spi.DeviceFingerprintProfile, bool) {
		for _, fp := range profiles {
			if fp.ID == id {
				return fp, true
			}
		}
		return spi.DeviceFingerprintProfile{}, false
	}
	mode := NormalizeMode(inst.FingerprintMode)
	if mode == spi.FingerprintModeSystemDefault {
		return nil, i18n.T("ai.fingerprint.followHostDefault")
	}
	if mode == spi.FingerprintModeBoundProfile && strings.TrimSpace(inst.FingerprintID) != "" {
		if fp, ok := find(strings.TrimSpace(inst.FingerprintID)); ok {
			cp := NormalizeProfile(fp)
			return &cp, cp.Name
		}
	}
	if strings.TrimSpace(inst.BindAccountID) != "" {
		key := strings.ToLower(strings.TrimSpace(inst.Platform)) + ":" + strings.TrimSpace(inst.BindAccountID)
		if boundID := strings.TrimSpace(s.repo.GetAccountFingerprintBinding(ctx, key)); boundID != "" {
			if fp, ok := find(boundID); ok {
				cp := NormalizeProfile(fp)
				return &cp, i18n.T("ai.fingerprint.accountBoundSuffix", i18n.Vars{"name": cp.Name})
			}
		}
	}
	if inst.InlineFingerprint != nil {
		cp := NormalizeProfile(*inst.InlineFingerprint)
		return &cp, i18n.T("ai.fingerprint.autoIsolatedLabel")
	}
	return nil, i18n.T("ai.fingerprint.pendingGenerateLabel")
}

func (s *Service) ReadHostPlatformFingerprint(platformID string) (spi.DeviceFingerprintProfile, bool) {
	if s.HostDataRoots == nil {
		return spi.DeviceFingerprintProfile{}, false
	}
	for _, root := range s.HostDataRoots(platformID) {
		if fp, ok := ReadFingerprintFromUserDataDir(root); ok {
			return fp, true
		}
	}
	return spi.DeviceFingerprintProfile{}, false
}

func (s *Service) SyncSafeUserEditorAssets(isolatedHost bool, platformID, profileDir string) {
	if isolatedHost || s.HostDataRoots == nil {
		return
	}
	var hostRoot string
	for _, cand := range s.HostDataRoots(platformID) {
		if st, err := os.Stat(filepath.Join(cand, "User")); err == nil && st.IsDir() {
			hostRoot = cand
			break
		}
	}
	if hostRoot == "" {
		return
	}
	srcUser := filepath.Join(hostRoot, "User")
	dstUser := filepath.Join(profileDir, "User")
	_ = os.MkdirAll(dstUser, 0o700)

	kbSrc := filepath.Join(srcUser, "keybindings.json")
	kbDst := filepath.Join(dstUser, "keybindings.json")
	if hostenv.FileExistsRegular(kbSrc) && !hostenv.FileExistsRegular(kbDst) {
		_ = hostenv.CopyFileSimple(kbSrc, kbDst)
	}
	snipSrc := filepath.Join(srcUser, "snippets")
	if st, err := os.Stat(snipSrc); err == nil && st.IsDir() {
		_ = hostenv.CopyDirIfMissing(snipSrc, filepath.Join(dstUser, "snippets"))
	}
	setSrc := filepath.Join(srcUser, "settings.json")
	setDst := filepath.Join(dstUser, "settings.json")
	if hostenv.FileExistsRegular(setSrc) && !hostenv.FileExistsRegular(setDst) {
		copySanitizedEditorSettings(setSrc, setDst)
	}
}

func copySanitizedEditorSettings(src, dst string) {
	raw, err := os.ReadFile(src)
	if err != nil {
		return
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return
	}
	for k := range doc {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "http.proxy") || strings.HasPrefix(lk, "telemetry.") ||
			strings.Contains(lk, "token") || strings.Contains(lk, "apikey") ||
			strings.Contains(lk, "api_key") || strings.Contains(lk, "secret") ||
			strings.Contains(lk, "password") {
			delete(doc, k)
		}
	}
	if out, mErr := json.MarshalIndent(doc, "", "  "); mErr == nil {
		_ = persistence.AtomicWriteFile(dst, append(out, '\n'), 0o600)
	}
}

func ResolveFirstExistingDir(candidates []string) string {
	for _, c := range candidates {
		if strings.TrimSpace(c) == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return ""
}
