package contract

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
)

// Handle 以泛型强类型方式注册 JSON-RPC 处理函数，自动完成入参解码，消除重复闭包样板。
func Handle[Req any, Resp any](reg RPCRegistrar, method string, fn func(context.Context, Req) (Resp, error)) {
	if reg == nil {
		return
	}
	reg.Register(method, func(ctx context.Context, raw json.RawMessage) (any, error) {
		req, err := DecodeParams[Req](raw)
		if err != nil {
			return nil, err
		}
		return fn(ctx, req)
	})
}

// HandleNoParams 注册无入参 JSON-RPC 处理函数。
func HandleNoParams[Resp any](reg RPCRegistrar, method string, fn func(context.Context) (Resp, error)) {
	if reg == nil {
		return
	}
	reg.Register(method, func(ctx context.Context, _ json.RawMessage) (any, error) {
		return fn(ctx)
	})
}

var rawMessageType = reflect.TypeOf(json.RawMessage(nil))

// SchemaOf 将任意 Go 结构体或值反射为标准 JSON Schema 2020-12 / OpenAPI 3.1 Schema 对象。
// 支持 json tag（omitempty / "-"）、desc tag、嵌套/内嵌结构体与递归循环保护，供 OpenAPI 导出与 MCP 工具定义复用。
func SchemaOf(v any) map[string]any {
	if v == nil {
		return map[string]any{"type": "object"}
	}
	t := reflect.TypeOf(v)
	return schemaForType(t, map[reflect.Type]int{})
}

func schemaForType(t reflect.Type, visiting map[reflect.Type]int) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == rawMessageType {
		return map[string]any{}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return map[string]any{"type": "string", "contentEncoding": "base64"}
		}
		return map[string]any{
			"type":  "array",
			"items": schemaForType(t.Elem(), visiting),
		}
	case reflect.Map:
		return map[string]any{
			"type":                 "object",
			"additionalProperties": schemaForType(t.Elem(), visiting),
		}
	case reflect.Interface:
		return map[string]any{}
	case reflect.Struct:
		if visiting[t] > 0 {
			return map[string]any{"type": "object"}
		}
		visiting[t]++
		defer func() { visiting[t]-- }()

		props := make(map[string]any)
		var required []string
		collectStructFields(t, visiting, props, &required)
		out := map[string]any{
			"type":                 "object",
			"properties":           props,
			"additionalProperties": false,
		}
		if len(required) > 0 {
			out["required"] = required
		}
		return out
	default:
		return map[string]any{}
	}
}

func collectStructFields(t reflect.Type, visiting map[reflect.Type]int, props map[string]any, required *[]string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts := parseJSONTag(tag)
		if f.Anonymous && name == "" {
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				collectStructFields(ft, visiting, props, required)
				continue
			}
		}
		if name == "" {
			name = f.Name
		}
		propSchema := schemaForType(f.Type, visiting)
		if desc := strings.TrimSpace(f.Tag.Get("desc")); desc != "" {
			propSchema["description"] = desc
		}
		props[name] = propSchema
		if !opts.omitempty && f.Type.Kind() != reflect.Pointer {
			*required = append(*required, name)
		}
	}
}

type jsonTagOpts struct {
	omitempty bool
}

func parseJSONTag(tag string) (string, jsonTagOpts) {
	if tag == "" {
		return "", jsonTagOpts{}
	}
	parts := strings.Split(tag, ",")
	var opts jsonTagOpts
	for _, p := range parts[1:] {
		if p == "omitempty" {
			opts.omitempty = true
		}
	}
	return parts[0], opts
}
