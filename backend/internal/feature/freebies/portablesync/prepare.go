package portablesync

import "strings"

func DiffAll(samePolicy, isReplace bool, idx LocalIndex, feeds []FeedRow, offers []OfferRow, states []StateRow, keys []VaultKeyRow, proxies []ProxyRow) (added, updated, kept, removed int) {
	if samePolicy {
		kept++
	} else {
		updated++
	}
	add := func(a, u, k, r int) { added, updated, kept, removed = added+a, updated+u, kept+k, removed+r }
	mf, mo, ms, mk, mp := map[string]int64{}, map[string]int64{}, map[string]int64{}, map[string]int64{}, map[string]int64{}
	for _, x := range feeds {
		mf[x.ID] = x.UpdatedAt
	}
	for _, x := range offers {
		mo[x.ID] = x.LastSeenAt
	}
	for _, x := range states {
		ms[x.OfferID] = x.UpdatedAt
	}
	for _, x := range keys {
		mk[x.ID] = x.UpdatedAt
	}
	for _, x := range proxies {
		mp[x.ID] = x.UpdatedAt
	}
	add(DiffTSMap(idx.Feeds, mf, isReplace))
	add(DiffTSMap(idx.Offers, mo, isReplace))
	add(DiffTSMap(idx.States, ms, isReplace))
	add(DiffTSMap(idx.Keys, mk, isReplace))
	add(DiffTSMap(idx.Proxies, mp, isReplace))
	return added, updated, kept, removed
}

func ValidateProxyRow(
	p ProxyRow,
	badSchemeFn func(string) error,
	emptyNameFn func() error,
	badHostPortFn func() error,
) error {
	scheme := strings.ToLower(strings.TrimSpace(p.Scheme))
	if scheme != "http" && scheme != "https" && scheme != "socks5" && scheme != "socks5h" {
		return badSchemeFn(p.Scheme)
	}
	if strings.TrimSpace(p.Name) == "" {
		return emptyNameFn()
	}
	if strings.TrimSpace(p.Host) == "" || p.Port < 1 || p.Port > 65535 {
		return badHostPortFn()
	}
	return nil
}

func ValidateProxies(
	proxies []ProxyRow,
	badSchemeFn func(string) error,
	emptyNameFn func() error,
	badHostPortFn func() error,
) error {
	for _, p := range proxies {
		if err := ValidateProxyRow(p, badSchemeFn, emptyNameFn, badHostPortFn); err != nil {
			return err
		}
	}
	return nil
}

func PrepareCredentials(
	proxies []ProxyRow,
	keys []VaultKeyRow,
	sealFn func(string) (string, error),
	maskFn func(string) string,
	badSchemeFn func(string) error,
	emptyNameFn func() error,
	badHostPortFn func() error,
) ([]ProxyRow, []VaultKeyRow, error) {
	outP := make([]ProxyRow, 0, len(proxies))
	for _, p := range proxies {
		if err := ValidateProxyRow(p, badSchemeFn, emptyNameFn, badHostPortFn); err != nil {
			return nil, nil, err
		}
		p.Scheme = strings.ToLower(strings.TrimSpace(p.Scheme))
		if p.AuthSealed != "" {
			plain := p.AuthSealed
			sealed, err := sealFn(plain)
			if err != nil {
				return nil, nil, err
			}
			p.AuthSealed, p.HasPassword = sealed, true
		}
		outP = append(outP, p)
	}
	outK := make([]VaultKeyRow, 0, len(keys))
	for _, k := range keys {
		k.Status = "unknown"
		if strings.TrimSpace(k.APIStyle) == "" {
			k.APIStyle = "openai"
		}
		if k.FreeModels == nil {
			k.FreeModels = []string{}
		}
		if k.KeySealed != "" {
			plain := k.KeySealed
			sealed, err := sealFn(plain)
			if err != nil {
				return nil, nil, err
			}
			k.KeySealed, k.KeyMask = sealed, maskFn(plain)
		}
		outK = append(outK, k)
	}
	return outP, outK, nil
}
