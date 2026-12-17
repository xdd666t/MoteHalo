package probe

import (
	"fmt"
	"time"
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
			Title:      "CLIProxyAPI 引擎",
			Status:     "error",
			Summary:    "尚未安装反代引擎二进制文件",
			Suggestion: "前往「接入」页一键下载官方托管版 CLIProxyAPI v8 引擎",
		}
	}
	if !in.AdvancedEngine {
		return DoctorItem{
			Key:        "engine",
			Title:      "CLIProxyAPI 引擎",
			Status:     "warn",
			Summary:    fmt.Sprintf("已安装 %s，但未启用 v8 高级调度特性", in.EngineVersion),
			Suggestion: "升级至托管版 v8.1.29 及以上以启用会话亲和与配额感知加权轮询",
		}
	}
	if in.UpdateAvailable {
		return DoctorItem{
			Key:        "engine",
			Title:      "CLIProxyAPI 引擎",
			Status:     "warn",
			Summary:    fmt.Sprintf("当前版本 %s 正常，上游已有新版本可用", in.EngineVersion),
			Suggestion: "可在「接入」页一键蓝绿平滑升级引擎（升级过程外端口不断流）",
		}
	}
	return DoctorItem{
		Key:     "engine",
		Title:   "CLIProxyAPI 引擎",
		Status:  "ok",
		Summary: fmt.Sprintf("托管引擎 %s 已就绪，完整支持 v8 高级调度", in.EngineVersion),
	}
}

func checkRuntime(in DoctorInput) DoctorItem {
	if in.WatchdogCircuit {
		return DoctorItem{
			Key:        "runtime",
			Title:      "网关进程与蓝绿守护",
			Status:     "error",
			Summary:    fmt.Sprintf("引擎短时间连续崩溃 %d 次，守护熔断已触发", in.WatchdogCrashes),
			Suggestion: "请检查端口占用、网络代理或引擎尾日志后手动重启服务",
		}
	}
	if in.ActiveMode && !in.Running {
		return DoctorItem{
			Key:        "runtime",
			Title:      "网关进程与蓝绿守护",
			Status:     "error",
			Summary:    "本机 Codex 已指向反代，但网关进程未运行",
			Suggestion: "点击顶栏「修复服务」立即拉起网关，或恢复官方直连",
		}
	}
	if in.Running {
		summary := "网关运行稳定，蓝绿无缝热切与崩溃自愈已就绪"
		if in.WatchdogCrashes > 0 || in.WatchdogReloads > 0 {
			summary = fmt.Sprintf("运行正常（累计自愈 %d 次 · 蓝绿热切 %d 次）", in.WatchdogCrashes, in.WatchdogReloads)
		}
		return DoctorItem{Key: "runtime", Title: "网关进程与蓝绿守护", Status: "ok", Summary: summary}
	}
	return DoctorItem{
		Key:        "runtime",
		Title:      "网关进程与蓝绿守护",
		Status:     "warn",
		Summary:    "网关当前处于待机状态",
		Suggestion: "可点击「接入 Codex」或「仅启动服务」激活本地网关",
	}
}

func checkBoundOAuth(in DoctorInput) DoctorItem {
	switch in.BoundOAuthStatus {
	case "healthy":
		return DoctorItem{Key: "oauth", Title: "双轨 OAuth 身份绑定", Status: "ok", Summary: "绑定 OAuth 登录身份健康，Codex 客户端无 401 风险"}
	case "expiring":
		return DoctorItem{
			Key:        "oauth",
			Title:      "双轨 OAuth 身份绑定",
			Status:     "warn",
			Summary:    in.BoundOAuthDetail,
			Suggestion: "建议提前刷新该账号或一键切绑其他健康 OAuth 账号",
		}
	case "warning", "missing":
		return DoctorItem{
			Key:        "oauth",
			Title:      "双轨 OAuth 身份绑定",
			Status:     "error",
			Summary:    in.BoundOAuthDetail,
			Suggestion: "请立即重新绑定一个健康的 Codex OAuth 账号",
		}
	default:
		return DoctorItem{
			Key:        "oauth",
			Title:      "双轨 OAuth 身份绑定",
			Status:     "warn",
			Summary:    "尚未绑定 Codex OAuth 官方身份（仅外部客户端接入可忽略）",
			Suggestion: "若需接管本机 Codex 客户端，请先绑定 1 个健康 OAuth 账号",
		}
	}
}

func checkPool(in DoctorInput) DoctorItem {
	if in.PoolTotal == 0 {
		return DoctorItem{
			Key:        "pool",
			Title:      "白名单号池容量",
			Status:     "error",
			Summary:    "号池为空，尚无可用账号",
			Suggestion: "前往「号池」勾选健康账号，或切换为智能自动号池",
		}
	}
	if in.PoolHealthy == 0 {
		return DoctorItem{
			Key:        "pool",
			Title:      "白名单号池容量",
			Status:     "error",
			Summary:    fmt.Sprintf("已入池 %d 个账号，但当前 0 个健康可用（冷却 %d · 异常 %d · 保护 %d）", in.PoolTotal, in.PoolCooldown, in.PoolAbnormal, in.PoolProtected),
			Suggestion: "建议补充新账号或等待冷却窗口重置",
		}
	}
	if in.PoolAbnormal > 0 || in.PoolHealthy == 1 {
		return DoctorItem{
			Key:        "pool",
			Title:      "白名单号池容量",
			Status:     "warn",
			Summary:    fmt.Sprintf("当前 %d/%d 可用（冷却 %d · 异常 %d · 低额保护 %d）", in.PoolHealthy, in.PoolTotal, in.PoolCooldown, in.PoolAbnormal, in.PoolProtected),
			Suggestion: "建议保持 ≥2 个健康账号在池中以获得平滑容错与无缝切换",
		}
	}
	return DoctorItem{
		Key:     "pool",
		Title:   "白名单号池容量",
		Status:  "ok",
		Summary: fmt.Sprintf("号池充裕：%d/%d 健康可用（冷却 %d · 低额保护 %d）", in.PoolHealthy, in.PoolTotal, in.PoolCooldown, in.PoolProtected),
	}
}

func checkRouting(in DoctorInput) DoctorItem {
	if in.QuotaAware && in.Affinity {
		return DoctorItem{
			Key:     "routing",
			Title:   "智能调度与会话粘性",
			Status:  "ok",
			Summary: fmt.Sprintf("配额感知调度 + 会话亲和已开启（当前策略：%s）", in.RoutingStrategy),
		}
	}
	return DoctorItem{
		Key:        "routing",
		Title:      "智能调度与会话粘性",
		Status:     "warn",
		Summary:    fmt.Sprintf("当前策略 %s，配额感知=%t / 会话亲和=%t", in.RoutingStrategy, in.QuotaAware, in.Affinity),
		Suggestion: "推荐在「调度」页同时开启配额感知调权与会话亲和，最大化提示词缓存命中并减少 429",
	}
}

func checkMeter(in DoctorInput) DoctorItem {
	if in.MeterError != "" {
		return DoctorItem{
			Key:        "meter",
			Title:      "本机计量与对账",
			Status:     "warn",
			Summary:    "计量拉取曾出现异常：" + in.MeterError,
			Suggestion: "若持续报错可检查引擎管理接口或尝试蓝绿重载",
		}
	}
	return DoctorItem{Key: "meter", Title: "本机计量与对账", Status: "ok", Summary: "SQLite WAL 计量库与实时观测正常"}
}
