package background

import (
	"strings"

	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/app/desktopipc"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/antigravity"
	"motehalo/backend/internal/feature/codebuddy"
	"motehalo/backend/internal/feature/codex"
	"motehalo/backend/internal/feature/copilot"
	"motehalo/backend/internal/feature/cursor"
	"motehalo/backend/internal/feature/freebies"
	"motehalo/backend/internal/feature/grok"
	"motehalo/backend/internal/feature/kiro"
	"motehalo/backend/internal/feature/minimaxcode"
	"motehalo/backend/internal/feature/qoder"
	"motehalo/backend/internal/feature/systools"
	"motehalo/backend/internal/feature/t3code"
	"motehalo/backend/internal/feature/trae"
	"motehalo/backend/internal/feature/windsurf"
	"motehalo/backend/internal/feature/workbuddy"
	"motehalo/backend/internal/feature/zcode"
	"motehalo/backend/internal/feature/zed"
)

// defaultAIPlugins 是全仓唯一的 AI 平台插件注册表：新增平台仅在此追加 1 行，核心与外围模块零改动。
func defaultAIPlugins() []spi.PlatformPlugin {
	return []spi.PlatformPlugin{
		codex.New(),
		antigravity.New(),
		workbuddy.New(),
		trae.New(),
		qoder.New(),
		kiro.New(),
		cursor.New(),
		copilot.New(),
		windsurf.New(),
		zed.New(),
		grok.New(),
		codebuddy.New(),
		zcode.New(),
		minimaxcode.New(),
		t3code.New(),
	}
}

// WorkshopFeatureContracts 返回全部自治业务模块与 AI 平台的静态契约清单。
func WorkshopFeatureContracts() []contract.FeatureContract {
	out := make([]contract.FeatureContract, 0, 12)
	out = append(out, airuntime.AllContracts(defaultAIPlugins())...)
	out = append(out, systools.Contract(), freebies.Contract())
	return out
}

// AllRPCSchemas 汇聚平台核心与全部业务模块的 JSON-RPC 契约（保序）。
func AllRPCSchemas() []contract.RPCSchemaEntry {
	out := make([]contract.RPCSchemaEntry, 0, len(desktopipc.RPCSchemaCatalog)+160)
	out = append(out, desktopipc.RPCSchemaCatalog...)
	for _, fc := range WorkshopFeatureContracts() {
		out = append(out, fc.RPCSchemas...)
	}
	return out
}

// AllEventTopics 汇聚平台核心与全部业务模块的广播事件主题（保序）。
func AllEventTopics() []contract.EventTopicEntry {
	out := make([]contract.EventTopicEntry, 0, len(desktopipc.EventTopicCatalog)+16)
	out = append(out, desktopipc.EventTopicCatalog...)
	for _, fc := range WorkshopFeatureContracts() {
		out = append(out, fc.EventTopics...)
	}
	return out
}

// AllTraceDefaults 汇聚平台核心与全部业务模块的 OperationTrace 默认值表。
func AllTraceDefaults() map[string]string {
	out := make(map[string]string, len(persistence.DefaultOperationTraceValues)+100)
	for k, v := range persistence.DefaultOperationTraceValues {
		out[k] = v
	}
	for _, fc := range WorkshopFeatureContracts() {
		if fc.Trace == nil {
			continue
		}
		for k, v := range fc.Trace.Defaults {
			out[k] = v
		}
	}
	return out
}

// ValidateFeatureContracts 校验各业务模块契约的命名空间前缀归属与全仓唯一性。
func ValidateFeatureContracts() []string {
	var errs []string
	seenMethods := make(map[string]string, len(desktopipc.RPCSchemaCatalog)+160)
	seenTopics := make(map[string]string, len(desktopipc.EventTopicCatalog)+16)
	seenTraces := make(map[string]string, len(persistence.DefaultOperationTraceValues)+100)

	for _, entry := range desktopipc.RPCSchemaCatalog {
		if prev, dup := seenMethods[entry.Method]; dup {
			errs = append(errs, i18n.T("background.contract.duplicateMethodCore", entry.Method, prev))
		}
		seenMethods[entry.Method] = "core"
	}
	for _, ev := range desktopipc.EventTopicCatalog {
		if prev, dup := seenTopics[ev.Topic]; dup {
			errs = append(errs, i18n.T("background.contract.duplicateTopicCore", ev.Topic, prev))
		}
		seenTopics[ev.Topic] = "core"
	}
	for k := range persistence.DefaultOperationTraceValues {
		seenTraces[k] = "core"
	}

	for _, fc := range WorkshopFeatureContracts() {
		for _, entry := range fc.RPCSchemas {
			if !hasAnyPrefix(entry.Method, fc.RPCPrefixes) {
				errs = append(errs, i18n.T("background.contract.invalidMethodPrefix", fc.ID, entry.Method, fc.RPCPrefixes))
			}
			if prev, dup := seenMethods[entry.Method]; dup {
				errs = append(errs, i18n.T("background.contract.duplicateMethod", entry.Method, prev, fc.ID))
			}
			seenMethods[entry.Method] = fc.ID
		}
		for _, ev := range fc.EventTopics {
			if !hasAnyPrefix(ev.Topic, fc.RPCPrefixes) {
				errs = append(errs, i18n.T("background.contract.invalidTopicPrefix", fc.ID, ev.Topic, fc.RPCPrefixes))
			}
			if prev, dup := seenTopics[ev.Topic]; dup {
				errs = append(errs, i18n.T("background.contract.duplicateTopic", ev.Topic, prev, fc.ID))
			}
			seenTopics[ev.Topic] = fc.ID
		}
		if fc.Trace != nil {
			wantPrefix := fc.Trace.Prefix + "."
			for k := range fc.Trace.Defaults {
				if !strings.HasPrefix(k, wantPrefix) {
					errs = append(errs, i18n.T("background.contract.invalidTracePrefix", fc.ID, k, wantPrefix))
				}
				if prev, dup := seenTraces[k]; dup {
					errs = append(errs, i18n.T("background.contract.duplicateTraceKey", k, prev, fc.ID))
				}
				seenTraces[k] = fc.ID
			}
		}
	}
	return errs
}

func hasAnyPrefix(value string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(value, p) {
			return true
		}
	}
	return false
}
