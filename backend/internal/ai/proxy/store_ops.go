package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type ParsedAddress struct {
	Scheme   string
	Host     string
	Port     int
	Username string
	Password string
}

func NormalizeScheme(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "http":
		return "http", nil
	case "https":
		return "https", nil
	case "socks5":
		return "socks5", nil
	case "socks5h":
		return "socks5h", nil
	default:
		return "", fmt.Errorf("%s", i18n.T("ai.proxy.unsupportedScheme", i18n.Vars{"scheme": fmt.Sprintf("%q", raw)}))
	}
}

func ParseAddress(raw string) (ParsedAddress, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedAddress{}, errors.New(i18n.T("ai.proxy.addrEmpty"))
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return ParsedAddress{}, errors.New(i18n.T("ai.proxy.addrWhitespace"))
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "http://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ParsedAddress{}, fmt.Errorf("%s", i18n.T("ai.proxy.addrInvalid", i18n.Vars{"err": err}))
	}
	scheme, err := NormalizeScheme(u.Scheme)
	if err != nil {
		return ParsedAddress{}, err
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return ParsedAddress{}, errors.New(i18n.T("ai.proxy.hostEmpty"))
	}
	portStr := strings.TrimSpace(u.Port())
	if portStr == "" {
		return ParsedAddress{}, errors.New(i18n.T("ai.proxy.portEmpty"))
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return ParsedAddress{}, fmt.Errorf("%s", i18n.T("ai.proxy.portRange", i18n.Vars{"port": portStr}))
	}
	var user, pass string
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	return ParsedAddress{Scheme: scheme, Host: host, Port: port, Username: user, Password: pass}, nil
}

func NormalizeCountryCode(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if len(s) > 8 {
		s = s[:8]
	}
	return s
}

func NormalizeMode(raw string, allowAccount bool) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case spi.ProxyModeAccount:
		if allowAccount {
			return spi.ProxyModeAccount
		}
		return spi.ProxyModeInherit
	case spi.ProxyModeDirect:
		return spi.ProxyModeDirect
	case spi.ProxyModeProfile:
		return spi.ProxyModeProfile
	case spi.ProxyModeCustom:
		return spi.ProxyModeCustom
	default:
		if allowAccount {
			return spi.ProxyModeAccount
		}
		return spi.ProxyModeInherit
	}
}

func (s *Service) SanitizeAndSealBinding(in spi.ProxyBindingConfig, prev *spi.ProxyBindingConfig, allowAccount bool) (spi.ProxyBindingConfig, error) {
	mode := NormalizeMode(in.Mode, allowAccount)
	out := spi.ProxyBindingConfig{
		Mode:            mode,
		ProfileID:       strings.TrimSpace(in.ProfileID),
		ExpectedCountry: NormalizeCountryCode(in.ExpectedCountry),
		BypassList:      strings.TrimSpace(in.BypassList),
		FailClosed:      in.FailClosed,
		StrictDNSGuard:  in.StrictDNSGuard,
		WebRTCLeakGuard: in.WebRTCLeakGuard,
	}
	if mode != spi.ProxyModeProfile {
		out.ProfileID = ""
	}
	if mode != spi.ProxyModeCustom {
		return out, nil
	}
	raw := strings.TrimSpace(in.CustomURL)
	if raw == "" && prev != nil && prev.Mode == spi.ProxyModeCustom && prev.CustomURLRedacted != "" {
		out.CustomURL = prev.CustomURL
		out.CustomAuthSealed = prev.CustomAuthSealed
		out.CustomURLRedacted = prev.CustomURLRedacted
		return out, nil
	}
	if raw == "" {
		return spi.ProxyBindingConfig{}, errors.New(i18n.T("ai.proxy.customAddrEmpty"))
	}
	if prev != nil && prev.CustomURLRedacted != "" && raw == prev.CustomURLRedacted {
		out.CustomURL = prev.CustomURL
		out.CustomAuthSealed = prev.CustomAuthSealed
		out.CustomURLRedacted = prev.CustomURLRedacted
		return out, nil
	}
	parsed, err := ParseAddress(raw)
	if err != nil {
		return spi.ProxyBindingConfig{}, err
	}
	out.CustomURL = fmt.Sprintf("%s://%s:%d", parsed.Scheme, spi.FormatHostForURL(parsed.Host), parsed.Port)
	out.CustomURLRedacted = spi.FormatRedactedProxyEndpoint(parsed.Scheme, parsed.Host, parsed.Port, parsed.Username, parsed.Password != "")
	if parsed.Username != "" || parsed.Password != "" {
		authRaw, _ := json.Marshal(map[string]string{"u": parsed.Username, "p": parsed.Password})
		sealed, sErr := s.env.SealSecret(string(authRaw))
		if sErr != nil {
			return spi.ProxyBindingConfig{}, fmt.Errorf("%s", i18n.T("ai.proxy.encryptCustomAuthErr", i18n.Vars{"err": sErr}))
		}
		out.CustomAuthSealed = sealed
	}
	return out, nil
}

func (s *Service) ListProfiles(ctx context.Context) []spi.ProxyProfileView {
	list, _ := s.repo.ListProxyProfiles(ctx)
	out := make([]spi.ProxyProfileView, 0, len(list))
	for _, p := range list {
		out = append(out, p.ToView())
	}
	return out
}

func (s *Service) UpsertProfile(ctx context.Context, in spi.ProxyProfileInput) (spi.ProxyProfileView, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return spi.ProxyProfileView{}, errors.New(i18n.T("ai.proxy.nameEmpty"))
	}
	var scheme, host, username, password string
	var port int
	passwordProvided := false
	if strings.TrimSpace(in.RawURL) != "" {
		parsed, err := ParseAddress(in.RawURL)
		if err != nil {
			return spi.ProxyProfileView{}, err
		}
		scheme, host, port = parsed.Scheme, parsed.Host, parsed.Port
		username, password = parsed.Username, parsed.Password
		passwordProvided = password != ""
	} else {
		sc, err := NormalizeScheme(in.Scheme)
		if err != nil {
			return spi.ProxyProfileView{}, err
		}
		scheme, host, port = sc, strings.TrimSpace(in.Host), in.Port
		if host == "" {
			return spi.ProxyProfileView{}, errors.New(i18n.T("ai.proxy.hostAddrEmpty"))
		}
		if port < 1 || port > 65535 {
			return spi.ProxyProfileView{}, errors.New(i18n.T("ai.proxy.portOutOfRange"))
		}
		username = strings.TrimSpace(in.Username)
		if in.Password != "" {
			password = in.Password
			passwordProvided = true
		}
	}
	if strings.TrimSpace(in.Username) != "" {
		username = strings.TrimSpace(in.Username)
	}
	if in.Password != "" {
		password = in.Password
		passwordProvided = true
	}

	now := time.Now().UnixMilli()
	var existing *spi.StoredProxyProfile
	if strings.TrimSpace(in.ID) != "" {
		if p, ok, _ := s.repo.GetProxyProfile(ctx, in.ID); ok {
			existing = &p
		}
	}
	var pwdSealed string
	if in.ClearPassword {
		pwdSealed = ""
	} else if passwordProvided {
		sealed, err := s.env.SealSecret(password)
		if err != nil {
			return spi.ProxyProfileView{}, fmt.Errorf("%s", i18n.T("ai.proxy.encryptPasswordErr", i18n.Vars{"err": err}))
		}
		pwdSealed = sealed
	} else if existing != nil {
		pwdSealed = existing.PasswordSealed
	}
	saved := spi.StoredProxyProfile{
		ID:              "proxy_" + spi.RandomHex(5),
		Name:            name,
		Scheme:          scheme,
		Host:            host,
		Port:            port,
		Username:        username,
		PasswordSealed:  pwdSealed,
		ExpectedCountry: NormalizeCountryCode(in.ExpectedCountry),
		BypassList:      strings.TrimSpace(in.BypassList),
		Notes:           strings.TrimSpace(in.Notes),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if existing != nil {
		saved.ID = existing.ID
		saved.CreatedAt = existing.CreatedAt
		saved.LastProbe = existing.LastProbe
	}
	if err := s.repo.SaveProxyProfile(ctx, saved); err != nil {
		return spi.ProxyProfileView{}, err
	}
	s.InvalidatePool()
	return saved.ToView(), nil
}

func (s *Service) DeleteProfile(ctx context.Context, profileID string) error {
	if err := s.repo.DeleteProxyProfile(ctx, profileID); err != nil {
		return err
	}
	// 同步解绑引用该代理档案的多开实例（Fail-Closed 实例保留 profile 模式防静默降级直连）
	insts, _ := s.repo.ListInstances(ctx, "")
	for _, inst := range insts {
		if inst.Proxy.Mode == spi.ProxyModeProfile && inst.Proxy.ProfileID == strings.TrimSpace(profileID) {
			inst.Proxy.ProfileID = ""
			if !inst.Proxy.FailClosed {
				inst.Proxy.Mode = spi.ProxyModeAccount
			}
			if err := s.repo.SaveInstance(ctx, inst); err != nil {
				return err
			}
		}
	}
	s.InvalidatePool()
	return nil
}

func (s *Service) SetAccountBinding(ctx context.Context, platformID, accountID string, in spi.ProxyBindingConfig) error {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	accID := strings.TrimSpace(accountID)
	if plat == "" || accID == "" {
		return errors.New(i18n.T("ai.proxy.missingPlatformOrAccount"))
	}
	key := "account:" + plat + ":" + accID
	var prev *spi.ProxyBindingConfig
	if existing, ok := s.repo.GetProxyBinding(ctx, key); ok {
		prev = &existing
	}
	clean, err := s.SanitizeAndSealBinding(in, prev, false)
	if err != nil {
		return err
	}
	if clean.Mode == spi.ProxyModeInherit && !clean.FailClosed && !clean.StrictDNSGuard && clean.ExpectedCountry == "" && clean.BypassList == "" {
		err = s.repo.SetProxyBinding(ctx, key, nil)
	} else {
		err = s.repo.SetProxyBinding(ctx, key, &clean)
	}
	if err == nil {
		s.InvalidatePool()
	}
	return err
}

func (s *Service) SetPlatformDefault(ctx context.Context, platformID string, in spi.ProxyBindingConfig) error {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	if plat == "" {
		return errors.New(i18n.T("ai.proxy.missingPlatform"))
	}
	key := "platform:" + plat
	var prev *spi.ProxyBindingConfig
	if existing, ok := s.repo.GetProxyBinding(ctx, key); ok {
		prev = &existing
	}
	clean, err := s.SanitizeAndSealBinding(in, prev, false)
	if err != nil {
		return err
	}
	if clean.Mode == spi.ProxyModeInherit && !clean.FailClosed && !clean.StrictDNSGuard && clean.ExpectedCountry == "" && clean.BypassList == "" {
		err = s.repo.SetProxyBinding(ctx, key, nil)
	} else {
		err = s.repo.SetProxyBinding(ctx, key, &clean)
	}
	if err == nil {
		s.InvalidatePool()
	}
	return err
}

func (s *Service) MaterializeBinding(ctx context.Context, cfg spi.ProxyBindingConfig) spi.ResolvedProxySpec {
	base := spi.ResolvedProxySpec{
		Mode:            spi.ProxyModeInherit,
		Label:           i18n.T("ai.proxy.inheritSystem"),
		ExpectedCountry: NormalizeCountryCode(cfg.ExpectedCountry),
		BypassList:      strings.TrimSpace(cfg.BypassList),
		FailClosed:      cfg.FailClosed,
		StrictDNSGuard:  cfg.StrictDNSGuard,
		WebRTCLeakGuard: cfg.WebRTCGuardEnabled(),
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Mode)) {
	case spi.ProxyModeDirect:
		base.Mode = spi.ProxyModeDirect
		base.Label = i18n.T("ai.proxy.forceDirect")
		return base
	case spi.ProxyModeProfile:
		trimmedID := strings.TrimSpace(cfg.ProfileID)
		if trimmedID != "" {
			if p, ok, _ := s.repo.GetProxyProfile(ctx, trimmedID); ok {
				base.Mode = spi.ProxyModeCustom
				base.ProfileID = p.ID
				base.Label = p.Name
				base.Scheme, base.Host, base.Port = p.Scheme, p.Host, p.Port
				base.Username = p.Username
				base.Password = s.env.OpenSecret(p.PasswordSealed)
				if base.ExpectedCountry == "" {
					base.ExpectedCountry = NormalizeCountryCode(p.ExpectedCountry)
				}
				if base.BypassList == "" {
					base.BypassList = strings.TrimSpace(p.BypassList)
				}
				return base
			}
		}
		base.Mode = spi.ProxyModeProfile
		base.ProfileID = trimmedID
		base.Label = i18n.T("ai.proxy.missingProfileLabel")
		return base
	case spi.ProxyModeCustom:
		s.applyCustomProxySpec(&base, cfg)
		return base
	default:
		return base
	}
}

func (s *Service) applyCustomProxySpec(base *spi.ResolvedProxySpec, cfg spi.ProxyBindingConfig) {
	parsed, err := ParseAddress(strings.TrimSpace(cfg.CustomURL))
	if err != nil {
		return
	}
	base.Mode = spi.ProxyModeCustom
	base.Label = spi.FormatRedactedProxyEndpoint(parsed.Scheme, parsed.Host, parsed.Port, "", false)
	base.Scheme, base.Host, base.Port = parsed.Scheme, parsed.Host, parsed.Port
	base.Username, base.Password = parsed.Username, parsed.Password
	if cfg.CustomAuthSealed == "" {
		return
	}
	var authDoc struct {
		U string `json:"u"`
		P string `json:"p"`
	}
	if json.Unmarshal([]byte(s.env.OpenSecret(cfg.CustomAuthSealed)), &authDoc) != nil {
		return
	}
	if authDoc.U != "" {
		base.Username = authDoc.U
	}
	if authDoc.P != "" {
		base.Password = authDoc.P
	}
}

func mergeInstanceProxyOverrides(base spi.ResolvedProxySpec, instProxy spi.ProxyBindingConfig) spi.ResolvedProxySpec {
	if instProxy.FailClosed {
		base.FailClosed = true
	}
	if instProxy.ExpectedCountry != "" {
		base.ExpectedCountry = NormalizeCountryCode(instProxy.ExpectedCountry)
	}
	if instProxy.BypassList != "" {
		base.BypassList = strings.TrimSpace(instProxy.BypassList)
	}
	if instProxy.StrictDNSGuard {
		base.StrictDNSGuard = true
	}
	base.WebRTCLeakGuard = instProxy.WebRTCGuardEnabled()
	return base
}

func (s *Service) ResolveEffectiveForAccount(platformID, accountID string) spi.ResolvedProxySpec {
	ctx := context.Background()
	plat := strings.ToLower(strings.TrimSpace(platformID))
	accID := strings.TrimSpace(accountID)
	if accID != "" {
		if bind, ok := s.repo.GetProxyBinding(ctx, "account:"+plat+":"+accID); ok && bind.Mode != "" && bind.Mode != spi.ProxyModeInherit {
			return s.MaterializeBinding(ctx, bind)
		}
		insts, _ := s.repo.ListInstances(ctx, plat)
		var fallback *spi.ManagedInstance
		for i := range insts {
			inst := &insts[i]
			if strings.TrimSpace(inst.BindAccountID) != accID {
				continue
			}
			m := strings.ToLower(strings.TrimSpace(inst.Proxy.Mode))
			if m == spi.ProxyModeProfile || m == spi.ProxyModeCustom || m == spi.ProxyModeDirect {
				if inst.Running {
					return s.MaterializeBinding(ctx, inst.Proxy)
				}
				if fallback == nil {
					fallback = inst
				}
			}
		}
		if fallback != nil {
			return s.MaterializeBinding(ctx, fallback.Proxy)
		}
	}
	if platDef, ok := s.repo.GetProxyBinding(ctx, "platform:"+plat); ok && platDef.Mode != "" && platDef.Mode != spi.ProxyModeInherit {
		return s.MaterializeBinding(ctx, platDef)
	}
	return spi.ResolvedProxySpec{Mode: spi.ProxyModeInherit, Label: i18n.T("ai.proxy.inheritSystem"), WebRTCLeakGuard: true}
}

func (s *Service) ResolveEffectiveForInstance(ctx context.Context, inst spi.ManagedInstance) spi.ResolvedProxySpec {
	mode := NormalizeMode(inst.Proxy.Mode, true)
	if mode != spi.ProxyModeAccount {
		if mode == spi.ProxyModeInherit {
			if platDef, ok := s.repo.GetProxyBinding(ctx, "platform:"+inst.Platform); ok && platDef.Mode != "" && platDef.Mode != spi.ProxyModeInherit {
				return mergeInstanceProxyOverrides(s.MaterializeBinding(ctx, platDef), inst.Proxy)
			}
		}
		return s.MaterializeBinding(ctx, inst.Proxy)
	}
	if accID := strings.TrimSpace(inst.BindAccountID); accID != "" {
		if bind, ok := s.repo.GetProxyBinding(ctx, "account:"+inst.Platform+":"+accID); ok && bind.Mode != "" && bind.Mode != spi.ProxyModeInherit {
			return mergeInstanceProxyOverrides(s.MaterializeBinding(ctx, bind), inst.Proxy)
		}
	}
	if platDef, ok := s.repo.GetProxyBinding(ctx, "platform:"+inst.Platform); ok && platDef.Mode != "" && platDef.Mode != spi.ProxyModeInherit {
		return mergeInstanceProxyOverrides(s.MaterializeBinding(ctx, platDef), inst.Proxy)
	}
	return spi.ResolvedProxySpec{
		Mode:            spi.ProxyModeInherit,
		Label:           i18n.T("ai.proxy.inheritSystem"),
		ExpectedCountry: NormalizeCountryCode(inst.Proxy.ExpectedCountry),
		BypassList:      strings.TrimSpace(inst.Proxy.BypassList),
		FailClosed:      inst.Proxy.FailClosed,
		StrictDNSGuard:  inst.Proxy.StrictDNSGuard,
		WebRTCLeakGuard: inst.Proxy.WebRTCGuardEnabled(),
	}
}
