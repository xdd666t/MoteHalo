package qoder

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
)

func (p *Plugin) usageSources() []qoderLocalSource {
	rootFor := func(appName string) string {
		switch runtime.GOOS {
		case "darwin":
			return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", appName)
		case "linux":
			return filepath.Join(p.svc.Host.HomeDir(), ".config", appName)
		default:
			return filepath.Join(p.svc.Host.AppDataDir(), appName)
		}
	}
	return []qoderLocalSource{
		{
			Channel: ChannelGlobal,
			DBPath:  filepath.Join(rootFor("Qoder"), "SharedClientCache", "cache", "db", "local.db"),
			CLIDir:  filepath.Join(p.svc.Host.HomeDir(), ".qoder", "projects"),
		},
		{
			Channel: ChannelCN,
			DBPath:  filepath.Join(rootFor("QoderCN"), "SharedClientCache", "cache", "db", "local.db"),
			CLIDir:  filepath.Join(p.svc.Host.HomeDir(), ".qoder-cn", "projects"),
		},
	}
}

// --- UsageCapable ---

func (p *Plugin) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform: PlatformID, Mode: "token_session", SourceKind: "local_db", SourceLabel: i18n.T("qoder.usageSourceLabel"),
		HasCacheMetrics: true, HasBucketPrediction: true, HasPricingTable: true, CanManualSync: true,
		DataSourceHint: i18n.T("qoder.usageSourceHint"),
	}
}

func (p *Plugin) PricingRates() []spi.PricingRate { return usage.DefaultStandardLLMRates() }

func (p *Plugin) UsageAccountKey(acc spi.StoredAccount) string {
	pl := decodePayload(acc)
	return strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(pl.UserID, acc.ID)))))
}

func (p *Plugin) ScanOrFetchEvents(ctx context.Context, req spi.UsageScanReq) (spi.UsageScanResult, error) {
	if p.scanner == nil {
		return spi.UsageScanResult{SyncStatus: "ok"}, nil
	}
	rawEvents := p.scanner.Scan(p.usageSources(), req.ForceReparseAll || req.BypassThrottle)
	accs, _ := p.svc.Store.ListAccounts(ctx)
	channelCount := map[string]int{}
	channelSingle := map[string]string{}
	for _, a := range accs {
		ch := decodePayload(a).Channel
		channelCount[ch]++
		channelSingle[ch] = p.UsageAccountKey(a)
	}
	var manualMap map[string]string
	timelineLookups := make(map[string]func(int64) string)
	if p.svc.Events != nil {
		manualMap = p.svc.Events.ListManualAttributions(PlatformID)
	}
	for i := range rawEvents {
		ch := spi.NonEmptyOr(rawEvents[i].Kind, ChannelGlobal)
		if p.svc.Events != nil {
			if len(manualMap) > 0 {
				if manual := manualMap[rawEvents[i].ConversationID]; manual != "" {
					rawEvents[i].AccountEmail = manual
					continue
				}
			}
			fn, ok := timelineLookups[ch]
			if !ok {
				fn = p.svc.Events.LookupUsageTimelineBatch(ch)
				timelineLookups[ch] = fn
			}
			if attr := fn(rawEvents[i].TimestampMs); attr != "" {
				rawEvents[i].AccountEmail = attr
				continue
			}
		}
		if channelCount[ch] == 1 {
			rawEvents[i].AccountEmail = channelSingle[ch]
		}
	}
	return spi.UsageScanResult{Events: rawEvents, SyncStatus: "ok"}, nil
}
