package probe

import (
	"time"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/codex/locales"
)

// DoctorItem 描述反代诊断体检报告中的单条结构化检查结果。
type DoctorItem struct {
	Key        string `json:"key"`
	Title      string `json:"title"`
	Status     string `json:"status"` // ok | warn | error
	Summary    string `json:"summary"`
	Suggestion string `json:"suggestion,omitempty"`
}

// DoctorReport 是反代网关全链路诊断体检的汇总结果。
type DoctorReport struct {
	CheckedAtMs int64        `json:"checkedAtMs"`
	Overall     string       `json:"overall"` // ok | warn | error
	Score       int          `json:"score"`
	Items       []DoctorItem `json:"items"`
}

// DoctorInput 汇总生成反代体检报告所需的实时快照事实。
type DoctorInput struct {
	EngineInstalled   bool
	EngineVersion     string
	AdvancedEngine    bool
	UpdateAvailable   bool
	Running           bool
	ActiveMode        bool
	LastError         string
	MeterError        string
	WatchdogCrashes   int
	WatchdogCircuit   bool
	WatchdogReloads   int
	BoundOAuthStatus  string // healthy | expiring | warning | missing | ""
	BoundOAuthDetail  string
	PoolTotal         int
	PoolHealthy       int
	PoolCooldown      int
	PoolAbnormal      int
	PoolProtected     int
	QuotaAware        bool
	Affinity          bool
	RoutingStrategy   string
}

func BuildDoctorReport(in DoctorInput) DoctorReport {
	items := []DoctorItem{
		checkEngine(in),
		checkRuntime(in),
		checkBoundOAuth(in),
		checkPool(in),
		checkRouting(in),
		checkMeter(in),
	}
	overall := "ok"
	score := 100
	for _, it := range items {
		if it.Status == "error" {
			overall = "error"
			score -= 25
		} else if it.Status == "warn" {
			if overall == "ok" {
				overall = "warn"
			}
			score -= 10
		}
	}
	if score < 0 {
		score = 0
	}
	return DoctorReport{
		CheckedAtMs: time.Now().UnixMilli(),
		Overall:     overall,
		Score:       score,
		Items:       items,
	}
}

func checkEngine(in DoctorInput) DoctorItem {
	if !in.EngineInstalled {
		return DoctorItem{
			Key:        "engine",
			Title:      i18n.T("codex.docTitleEngine"),
			Status:     "error",
			Summary:    i18n.T("codex.docEngineMissing"),
			Suggestion: i18n.T("codex.docEngineMissingSug"),
		}
	}
	if !in.AdvancedEngine {
		return DoctorItem{
			Key:        "engine",
			Title:      i18n.T("codex.docTitleEngine"),
			Status:     "warn",
			Summary:    i18n.T("codex.docEngineNoAdv", in.EngineVersion),
			Suggestion: i18n.T("codex.docEngineNoAdvSug"),
		}
	}
	if in.UpdateAvailable {
		return DoctorItem{
			Key:        "engine",
			Title:      i18n.T("codex.docTitleEngine"),
			Status:     "warn",
			Summary:    i18n.T("codex.docEngineUpdateAvail", in.EngineVersion),
			Suggestion: i18n.T("codex.docEngineUpdateAvailSug"),
		}
	}
	return DoctorItem{
		Key:     "engine",
		Title:   i18n.T("codex.docTitleEngine"),
		Status:  "ok",
		Summary: i18n.T("codex.docEngineReady", in.EngineVersion),
	}
}

func checkRuntime(in DoctorInput) DoctorItem {
	if in.WatchdogCircuit {
		return DoctorItem{
			Key:        "runtime",
			Title:      i18n.T("codex.docTitleRuntime"),
			Status:     "error",
			Summary:    i18n.T("codex.docRuntimeCircuit", in.WatchdogCrashes),
			Suggestion: i18n.T("codex.docRuntimeCircuitSug"),
		}
	}
	if in.ActiveMode && !in.Running {
		return DoctorItem{
			Key:        "runtime",
			Title:      i18n.T("codex.docTitleRuntime"),
			Status:     "error",
			Summary:    i18n.T("codex.docRuntimeDownWhileActive"),
			Suggestion: i18n.T("codex.docRuntimeDownWhileActiveSug"),
		}
	}
	if in.Running {
		summary := i18n.T("codex.docRuntimeStable")
		if in.WatchdogCrashes > 0 || in.WatchdogReloads > 0 {
			summary = i18n.T("codex.docRuntimeRecovered", in.WatchdogCrashes, in.WatchdogReloads)
		}
		return DoctorItem{Key: "runtime", Title: i18n.T("codex.docTitleRuntime"), Status: "ok", Summary: summary}
	}
	return DoctorItem{
		Key:        "runtime",
		Title:      i18n.T("codex.docTitleRuntime"),
		Status:     "warn",
		Summary:    i18n.T("codex.docRuntimeStandby"),
		Suggestion: i18n.T("codex.docRuntimeStandbySug"),
	}
}

func checkBoundOAuth(in DoctorInput) DoctorItem {
	switch in.BoundOAuthStatus {
	case "healthy":
		return DoctorItem{Key: "oauth", Title: i18n.T("codex.docTitleOAuth"), Status: "ok", Summary: i18n.T("codex.docOAuthHealthy")}
	case "expiring":
		return DoctorItem{
			Key:        "oauth",
			Title:      i18n.T("codex.docTitleOAuth"),
			Status:     "warn",
			Summary:    in.BoundOAuthDetail,
			Suggestion: i18n.T("codex.docOAuthExpiringSug"),
		}
	case "warning", "missing":
		return DoctorItem{
			Key:        "oauth",
			Title:      i18n.T("codex.docTitleOAuth"),
			Status:     "error",
			Summary:    in.BoundOAuthDetail,
			Suggestion: i18n.T("codex.docOAuthRebindSug"),
		}
	default:
		return DoctorItem{
			Key:        "oauth",
			Title:      i18n.T("codex.docTitleOAuth"),
			Status:     "warn",
			Summary:    i18n.T("codex.docOAuthMissing"),
			Suggestion: i18n.T("codex.docOAuthMissingSug"),
		}
	}
}

func checkPool(in DoctorInput) DoctorItem {
	if in.PoolTotal == 0 {
		return DoctorItem{
			Key:        "pool",
			Title:      i18n.T("codex.docTitlePool"),
			Status:     "error",
			Summary:    i18n.T("codex.docPoolEmpty"),
			Suggestion: i18n.T("codex.docPoolEmptySug"),
		}
	}
	if in.PoolHealthy == 0 {
		return DoctorItem{
			Key:        "pool",
			Title:      i18n.T("codex.docTitlePool"),
			Status:     "error",
			Summary:    i18n.T("codex.docPoolNoneHealthy", in.PoolTotal, in.PoolCooldown, in.PoolAbnormal, in.PoolProtected),
			Suggestion: i18n.T("codex.docPoolNoneHealthySug"),
		}
	}
	if in.PoolAbnormal > 0 || in.PoolHealthy == 1 {
		return DoctorItem{
			Key:        "pool",
			Title:      i18n.T("codex.docTitlePool"),
			Status:     "warn",
			Summary:    i18n.T("codex.docPoolLow", in.PoolHealthy, in.PoolTotal, in.PoolCooldown, in.PoolAbnormal, in.PoolProtected),
			Suggestion: i18n.T("codex.docPoolLowSug"),
		}
	}
	return DoctorItem{
		Key:     "pool",
		Title:   i18n.T("codex.docTitlePool"),
		Status:  "ok",
		Summary: i18n.T("codex.docPoolAbundant", in.PoolHealthy, in.PoolTotal, in.PoolCooldown, in.PoolProtected),
	}
}

func checkRouting(in DoctorInput) DoctorItem {
	if in.QuotaAware && in.Affinity {
		return DoctorItem{
			Key:     "routing",
			Title:   i18n.T("codex.docTitleRouting"),
			Status:  "ok",
			Summary: i18n.T("codex.docRoutingOk", in.RoutingStrategy),
		}
	}
	return DoctorItem{
		Key:        "routing",
		Title:      i18n.T("codex.docTitleRouting"),
		Status:     "warn",
		Summary:    i18n.T("codex.docRoutingWarn", in.RoutingStrategy, in.QuotaAware, in.Affinity),
		Suggestion: i18n.T("codex.docRoutingWarnSug"),
	}
}

func checkMeter(in DoctorInput) DoctorItem {
	if in.MeterError != "" {
		return DoctorItem{
			Key:        "meter",
			Title:      i18n.T("codex.docTitleMeter"),
			Status:     "warn",
			Summary:    i18n.T("codex.docMeterErr", in.MeterError),
			Suggestion: i18n.T("codex.docMeterErrSug"),
		}
	}
	return DoctorItem{Key: "meter", Title: i18n.T("codex.docTitleMeter"), Status: "ok", Summary: i18n.T("codex.docMeterOk")}
}
