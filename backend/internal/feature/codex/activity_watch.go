package codex

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

const (
	codexYellowBandMarginPct     = 10
	codexDirectMaxAnchorAgeMs    = 30 * 60 * 1000
	codexDirectMaxDriftPct       = 2.0
	codexPrewarmTokenLeadSec     = 15 * 60
	codexShortBurnWindowMs       = 3 * 60 * 1000
	codexUrgentRawRemainingPct   = 5.0
	codexUrgentEtaToZeroSeconds  = 90
	codexFastBurnThresholdPctMin = 1.5
	codexMaxDynamicCushionPct    = 10
)

// WatchTargets 声明 Codex 本地 rollout 会话目录，供 OS 内核文件监听器零轮询监听。
func (p *Plugin) WatchTargets(ctx context.Context) []spi.WatchDirSpec {
	var out []spi.WatchDirSpec
	seen := make(map[string]struct{})
	addDir := func(dir string) {
		cl := filepath.Clean(strings.TrimSpace(dir))
		if cl == "" {
			return
		}
		k := strings.ToLower(cl)
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		out = append(out, spi.WatchDirSpec{
			Dir:       cl,
			Recursive: true,
			Suffixes:  []string{".jsonl"},
		})
	}
	if home := p.codexHomeDir(); home != "" {
		addDir(filepath.Join(home, "sessions"))
	}
	if cfg := p.loadSettings(ctx); cfg.SyncWSL && strings.TrimSpace(cfg.WSLConfigDir) != "" {
		addDir(filepath.Join(cfg.WSLConfigDir, "sessions"))
	}
	for _, b := range p.boundInstanceRoots(ctx) {
		addDir(filepath.Join(b.Dir, "sessions"))
	}
	return out
}

// OnLocalActivity 响应 OS 内核事件：仅从变更的 rollout .jsonl 字节偏移处增量续读，嗅探 429 与回合边界。
func (p *Plugin) OnLocalActivity(_ context.Context, changedPaths []string, nowMs int64) spi.LocalActivitySignal {
	sig := spi.LocalActivitySignal{ObservedAtMs: nowMs}
	if p.scanner == nil || len(changedPaths) == 0 {
		return sig
	}
	newEvs, turnInProgress, turnCompleted, errMsgs := p.scanner.IngestChangedPaths(changedPaths, nowMs)
	sig.UsageChanged = len(newEvs) > 0
	sig.TurnInProgress = turnInProgress
	sig.TurnCompleted = turnCompleted
	if sig.UsageChanged {
		p.liveCache.mu.Lock()
		p.liveCache.lastBuiltAt = time.Time{}
		p.liveCache.mu.Unlock()
		p.liveCache.epoch.Add(1)
	}
	for _, m := range errMsgs {
		if !sig.RateLimitHit && spi.ContainsRateLimitSignal(m) {
			sig.RateLimitHit = true
			sig.RateLimitMsg = m
		}
		if !sig.AuthErrorHit && spi.ContainsAuthFailureSignal(m) {
			sig.AuthErrorHit = true
			sig.AuthErrorMsg = m
		}
	}
	return sig
}

// IngestChangedPaths 仅按字节偏移增量解析 OS 内核上报的 1-2 个变更 .jsonl 文件（零 WalkDir）。
func (s *rolloutScanner) IngestChangedPaths(changedPaths []string, nowMs int64) (newEvents []spi.UsageEvent, turnInProgress bool, turnCompleted bool, errMsgs []string) {
	if s == nil || len(changedPaths) == 0 {
		return nil, false, false, nil
	}
	seen := make(map[string]struct{}, len(changedPaths))
	anyChanged := false

	for _, raw := range changedPaths {
		path := filepath.Clean(strings.TrimSpace(raw))
		if path == "" || !strings.HasSuffix(strings.ToLower(path), ".jsonl") {
			continue
		}
		lk := strings.ToLower(path)
		if _, dup := seen[lk]; dup {
			continue
		}
		seen[lk] = struct{}{}

		st, err := os.Stat(path)
		if err != nil || st.IsDir() {
			continue
		}
		stamp := fmt.Sprintf("%d:%d", st.ModTime().UnixMilli(), st.Size())
		key := strings.ToLower(filepath.ToSlash(path))

		s.mu.Lock()
		var prev *cachedRolloutFile
		prevEvCount := 0
		if existing, ok := s.files[key]; ok {
			if existing.Stamp == stamp {
				s.mu.Unlock()
				continue
			}
			if st.Size() >= existing.LastOffset {
				cp := existing
				prev = &cp
				prevEvCount = len(existing.Events)
			}
		}
		s.mu.Unlock()

		next := parseRolloutIncremental(path, stamp, st.Size(), prev)
		if len(next.Events) > prevEvCount {
			delta := next.Events[prevEvCount:]
			newEvents = append(newEvents, delta...)
			for _, ev := range delta {
				if strings.TrimSpace(ev.Error) != "" {
					errMsgs = append(errMsgs, ev.Error)
				}
			}
		}

		// 检查文件末尾 8KB 判断回合边界状态（task_complete / turn_aborted 为已结束）。
		inProg, done := detectRolloutTurnState(path)
		if inProg {
			turnInProgress = true
		}
		if done {
			turnCompleted = true
		}

		s.mu.Lock()
		if s.files == nil {
			s.files = make(map[string]cachedRolloutFile)
		}
		s.files[key] = next
		anyChanged = true
		s.mu.Unlock()
	}

	if anyChanged && len(newEvents) > 0 {
		s.mu.Lock()
		// O(1) 倒序前缀插入新增事件，消除每步重建全量 Map 与 sort.Slice。
		out := s.cachedEvents
		for _, ev := range newEvents {
			dupIdx := -1
			insertAt := len(out)
			for i := range out {
				if out[i].ID == ev.ID {
					dupIdx = i
					break
				}
				if insertAt == len(out) {
					if ev.TimestampMs > out[i].TimestampMs || (ev.TimestampMs == out[i].TimestampMs && ev.ID < out[i].ID) {
						insertAt = i
					}
				}
				if i >= 64 && insertAt < len(out) && out[i].TimestampMs < ev.TimestampMs {
					break
				}
			}
			if dupIdx >= 0 {
				out[dupIdx] = ev
				continue
			}
			out = append(out, spi.UsageEvent{})
			copy(out[insertAt+1:], out[insertAt:])
			out[insertAt] = ev
		}
		s.cachedEvents = out
		s.lastScanAt = nowMs
		s.mu.Unlock()
	}
	return newEvents, turnInProgress, turnCompleted, errMsgs
}

func detectRolloutTurnState(path string) (inProgress bool, completed bool) {
	f, err := os.Open(path)
	if err != nil {
		return false, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return false, false
	}
	const tailWindow = 8 * 1024
	start := st.Size() - tailWindow
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return false, false
	}
	buf, err := io.ReadAll(io.LimitReader(f, tailWindow))
	if err != nil || len(buf) == 0 {
		return false, false
	}
	lines := bytes.Split(buf, []byte{'\n'})
	for i := len(lines) - 1; i >= 0; i-- {
		ln := bytes.TrimSpace(lines[i])
		if len(ln) == 0 || ln[0] != '{' {
			continue
		}
		if bytes.Contains(ln, []byte(`"task_complete"`)) || bytes.Contains(ln, []byte(`"turn_aborted"`)) || bytes.Contains(ln, []byte(`"turn_complete"`)) {
			return false, true
		}
		if bytes.Contains(ln, []byte(`"user_message"`)) ||
			bytes.Contains(ln, []byte(`"token_count"`)) ||
			bytes.Contains(ln, []byte(`"function_call"`)) ||
			bytes.Contains(ln, []byte(`"agent_reasoning"`)) ||
			bytes.Contains(ln, []byte(`"reasoning"`)) {
			return true, false
		}
	}
	return false, false
}

// PrewarmCandidate 在黄区预警带提前刷新顺位备用号的临期 Codex OAuth JWT，消除切号关键路径网络 RTT。
func (p *Plugin) PrewarmCandidate(ctx context.Context, acc spi.StoredAccount, nowMs int64) (spi.AccountMutation, bool, error) {
	pl := decodePayload(acc)
	if pl.AuthMode == "apikey" {
		return spi.AccountMutation{}, false, nil
	}
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.RefreshToken) == "" {
		return spi.AccountMutation{}, false, nil
	}
	expSec := hostenv.JWTExpUnix(creds.AccessToken)
	nowSec := nowMs / 1000
	if strings.TrimSpace(creds.AccessToken) != "" && expSec > nowSec+codexPrewarmTokenLeadSec {
		return spi.AccountMutation{}, false, nil
	}
	refreshed, errCode, err := p.refreshToken(ctx, creds.RefreshToken, creds.IDToken, creds.AccessToken)
	if err != nil {
		class, reauth, revoked, friendly := classifyAuthError(errCode, err.Error())
		if class != authErrTransient && class != authErrReused {
			p.recordAuthError(ctx, acc, pl, friendly, reauth, revoked)
		}
		return spi.AccountMutation{}, false, fmt.Errorf("预热刷新 Codex Token 失败: %s", friendly)
	}
	creds.AccessToken = refreshed.AccessToken
	if refreshed.RefreshToken != "" {
		creds.RefreshToken = refreshed.RefreshToken
	}
	if refreshed.IDToken != "" {
		creds.IDToken = refreshed.IDToken
	}
	pl.TokenGeneration++
	pl.TokenUpdatedAt = nowSec
	sealed := p.sealCredentials(creds)
	return spi.AccountMutation{
		CredentialsSealed: &sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
		RequiresReauth:    hostenv.BoolPtr(false),
		ReauthReason:      hostenv.StrPtr(""),
	}, true, nil
}

// InspectPreGuardState 输出 Codex 黄区预警带、高置信红区 0-RTT 直切判定、归零紧急核验与速率 ETA。
func (p *Plugin) InspectPreGuardState(ctx context.Context, acc spi.StoredAccount, nowMs int64) spi.PreGuardCheckResult {
	var res spi.PreGuardCheckResult
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	if pl.AuthMode == "apikey" || q == nil {
		return res
	}
	cfg := p.loadSettings(ctx).AutoSwitch
	if !cfg.AutoSwitchEnabled && !cfg.AlertEnabled {
		return res
	}
	acctKey := p.UsageAccountKey(acc)
	_, pricingMode := p.strategyAndPricing(ctx)
	var acctDescEvents []spi.UsageEvent
	var rateMatcher *usage.RateMatcher
	if p.scanner != nil {
		if idx, m, idxErr := p.getLiveQuotaIndex(ctx, pricingMode); idxErr == nil {
			if idx != nil {
				acctDescEvents = idx.ByAccountDESC[strings.ToLower(strings.TrimSpace(acctKey))]
			}
			rateMatcher = m
		}
	}

	evalWindow := func(present bool, label, periodKey string, pct int, remotePtr *int, live *spi.LiveQuotaWindowMeta, th int) {
		if !present || th <= 0 {
			return
		}
		rawPct := float64(pct)
		if live != nil && live.Projected {
			rawPct = math.Max(0, live.AnchorFraction*100.0-live.EstimatedDropPct)
		}
		var winRate float64
		if live != nil && live.Projected && live.BudgetUsd > 0 && len(acctDescEvents) > 0 && rateMatcher != nil {
			winStart := nowMs - codexShortBurnWindowMs
			if live.AnchorAtMs > winStart {
				winStart = live.AnchorAtMs
			}
			if nowMs-winStart >= 15_000 {
				c3m, _, r3m, _ := usage.SumEventsWindowDESC(acctDescEvents, nil, nil, winStart, nowMs, rateMatcher, pricingMode)
				if r3m > 0 && c3m > 0 {
					spanMin := math.Max(0.5, float64(nowMs-winStart)/60_000.0)
					shortRate := ((c3m / live.BudgetUsd) * 100.0) / spanMin
					if shortRate > winRate {
						winRate = shortRate
					}
				}
			}
		}
		if live != nil && live.Projected && live.AnchorAtMs > 0 && nowMs > live.AnchorAtMs {
			elapsedMin := float64(nowMs-live.AnchorAtMs) / 60_000.0
			dropPct := math.Max(0, live.AnchorFraction*100.0-rawPct)
			if elapsedMin >= 0.25 && dropPct > 0.2 {
				avgRate := dropPct / elapsedMin
				if avgRate > winRate {
					winRate = avgRate
				}
			}
		}
		etaToZeroSec := 0
		if winRate > 0 {
			if winRate > res.BurnRatePctPerMin {
				res.BurnRatePctPerMin = math.Round(winRate*100) / 100
			}
			remToTh := rawPct - float64(th)
			if remToTh > 0 {
				eta := int(math.Round((remToTh / winRate) * 60.0))
				if eta > 0 && (res.EtaSeconds == 0 || eta < res.EtaSeconds) {
					res.EtaSeconds = eta
				}
			}
			if rawPct > 0 {
				etaToZeroSec = int(math.Round((rawPct / winRate) * 60.0))
			}
		}
		dynCushion := 0
		if winRate >= codexFastBurnThresholdPctMin {
			dynCushion = int(math.Ceil(winRate))
			if dynCushion > codexMaxDynamicCushionPct {
				dynCushion = codexMaxDynamicCushionPct
			}
		}
		effectiveTh := th + dynCushion
		if effectiveTh > 50 && th <= 50 {
			effectiveTh = 50
		}
		if rawPct <= float64(effectiveTh+codexYellowBandMarginPct) || (res.EtaSeconds > 0 && res.EtaSeconds <= 180) {
			res.InYellowBand = true
		}
		if live == nil || !live.Projected || rawPct > float64(effectiveTh) {
			return
		}
		rPct := codexRemoteAnchorPct(pct, remotePtr, live)
		if rPct > th && rawPct <= float64(effectiveTh) {
			res.Needed = true
			if res.Reason == "" {
				if dynCushion > 0 && rawPct > float64(th) {
					res.Reason = fmt.Sprintf("Codex %s 高速消耗 %.1f%%/min，余量 %.0f%% 触及预测安全垫 %d%%（阈值 %d%%）",
						label, winRate, rawPct, effectiveTh, th)
				} else {
					res.Reason = fmt.Sprintf("Codex %s 实时推算余量 %d%% ≤ 阈值 %d%%", label, pct, th)
				}
			}
			if live.FloorClamped || rawPct <= codexUrgentRawRemainingPct || (etaToZeroSec > 0 && etaToZeroSec <= codexUrgentEtaToZeroSeconds) {
				res.Urgent = true
			}
			if cfg.AutoSwitchEnabled &&
				strings.EqualFold(live.BudgetConfidence, "high") &&
				live.AnchorAtMs > 0 && nowMs-live.AnchorAtMs <= codexDirectMaxAnchorAgeMs {
				driftOK := true
				// 修复 B1：与 live_quota.go 写入键 acc.ID+"::"+bucketKey 严格对齐。
				if rec := p.lastReconcile(acc.ID + "::" + periodKey); rec != nil && math.Abs(rec.CorrectionDeltaPct) > codexDirectMaxDriftPct {
					driftOK = false
				}
				if driftOK {
					res.HighConfidenceDirect = true
				}
			}
		}
	}

	evalWindow(q.HourlyPresent, "5h", "5h", q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive, cfg.PrimaryThreshold)
	evalWindow(q.WeeklyPresent, "7d", "7d", q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive, cfg.SecondaryThreshold)
	return res
}
