package contract

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/core/locales"
)

// HandlerFunc 是统一的 JSON-RPC 处理签名。
type HandlerFunc func(ctx context.Context, rawParams json.RawMessage) (any, error)

// RPCSchemaEntry 描述单条 JSON-RPC 方法的权威契约（供 motehalo-cli 同步生成 OpenAPI 3.1 与前端强类型映射）。
type RPCSchemaEntry struct {
	Method   string
	ReqTS    string
	RespTS   string
	ReqType  any
	RespType any
}

// EventTopicEntry 描述后端 SSE / MyGo 广播事件的权威契约。
type EventTopicEntry struct {
	Topic       string
	PayloadTS   string
	PayloadType any
}

// TraceMigrationFunc 用于将历史 OperationTrace 键幂等迁移至当前模块命名空间。
type TraceMigrationFunc func(raw map[string]string, target map[string]string)

// TraceNamespace 描述单个模块拥有的轻量现场记忆键表及其迁移器。
type TraceNamespace struct {
	Prefix              string
	Defaults            map[string]string
	DynamicPrefixes     []string
	NonPortableKeys     []string
	NonPortablePrefixes []string
	Migrate             TraceMigrationFunc
}

// RPCRegistrar 由 app/desktopipc.Server 实现，供各 feature 自治注册自身 RPC、二进制 HTTP 与 CORS 头，
// 使 feature 无需反向依赖 internal/app/*。
type RPCRegistrar interface {
	Register(method string, fn HandlerFunc)
	RegisterHTTPHandler(pattern string, fn http.HandlerFunc)
	CheckAuth(r *http.Request) bool
	BaseURL() string
	AllowCORSHeaders(headers ...string)
}

// FeatureContract 是业务模块的静态自描述清单（RPC 契约、事件主题、Trace 命名空间与前端包映射）。
type FeatureContract struct {
	ID               string
	RPCPrefixes      []string
	RPCSchemas       []RPCSchemaEntry
	EventTopics      []EventTopicEntry
	Trace            *TraceNamespace
	CORSHeaders      []string
	FrontendPkg      string
	TraceConstPrefix string
	TSImports        []string
}

// DecodeParams 是统一的 JSON-RPC 入参解码辅助函数，供核心与各业务模块共享。
func DecodeParams[T any](raw json.RawMessage) (T, error) {
	var out T
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, errors.New(i18n.T("core.contract.invalidParams") + ": " + err.Error())
	}
	return out, nil
}
