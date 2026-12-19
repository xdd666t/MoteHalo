package arch

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/app/background"
	"motehalo/backend/internal/app/desktopipc"
	"motehalo/backend/internal/core/contract"
)

func openAPISchemaPath(repoRoot, featureID string) string {
	return filepath.Join(repoRoot, "contracts", "schemas", featureID+".openapi.json")
}

// RenderOpenAPIDocument 将一组 RPC 契约导出为标准 OpenAPI 3.1.0 文档（JSON Schema 2020-12）。
func RenderOpenAPIDocument(featureID string, schemas []contract.RPCSchemaEntry, events []contract.EventTopicEntry) (string, error) {
	paths := make(map[string]any, len(schemas))
	for _, entry := range schemas {
		reqSchema := map[string]any{"type": "object"}
		if entry.ReqType != nil {
			reqSchema = contract.SchemaOf(entry.ReqType)
		}
		respSchema := map[string]any{"type": "object"}
		if entry.RespType != nil {
			respSchema = contract.SchemaOf(entry.RespType)
		}
		paths["/rpc/"+entry.Method] = map[string]any{
			"post": map[string]any{
				"operationId": entry.Method,
				"x-req-ts":    entry.ReqTS,
				"x-resp-ts":   entry.RespTS,
				"requestBody": map[string]any{
					"required": true,
					"content": map[string]any{
						"application/json": map[string]any{
							"schema": reqSchema,
						},
					},
				},
				"responses": map[string]any{
					"200": map[string]any{
						"description": "JSON-RPC success response",
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": respSchema,
							},
						},
					},
				},
			},
		}
	}

	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "MoteHalo RPC Contract (" + featureID + ")",
			"version": "1.0.0",
		},
		"paths": paths,
	}
	if len(events) > 0 {
		evMap := make(map[string]any, len(events))
		for _, ev := range events {
			payload := map[string]any{"type": "object"}
			if ev.PayloadType != nil {
				payload = contract.SchemaOf(ev.PayloadType)
			}
			evMap[ev.Topic] = map[string]any{
				"x-payload-ts": ev.PayloadTS,
				"schema":       payload,
			}
		}
		doc["x-events"] = evMap
	}

	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw) + "\n", nil
}

// GenerateOpenAPISchemas 导出核心与各模块 OpenAPI 3.1.0 契约至 contracts/schemas/<id>.openapi.json。
// 传入 featureID 时仅更新目标模块自身文件，严格保持多 AI 并行隔离。
func GenerateOpenAPISchemas(repoRoot, featureID string) ([]string, error) {
	featureID = strings.TrimSpace(featureID)
	var written []string

	if featureID == "" || featureID == "core" {
		doc, err := RenderOpenAPIDocument("core", desktopipc.RPCSchemaCatalog, desktopipc.EventTopicCatalog)
		if err != nil {
			return nil, err
		}
		target := openAPISchemaPath(repoRoot, "core")
		if err := writeGeneratedFile(target, doc); err != nil {
			return nil, err
		}
		written = append(written, target)
		if featureID == "core" {
			return written, nil
		}
	}

	matched := false
	for _, fc := range background.WorkshopFeatureContracts() {
		if featureID != "" && fc.ID != featureID {
			continue
		}
		matched = true
		if len(fc.RPCSchemas) == 0 && len(fc.EventTopics) == 0 {
			continue
		}
		doc, err := RenderOpenAPIDocument(fc.ID, fc.RPCSchemas, fc.EventTopics)
		if err != nil {
			return nil, err
		}
		target := openAPISchemaPath(repoRoot, fc.ID)
		if err := writeGeneratedFile(target, doc); err != nil {
			return nil, err
		}
		written = append(written, target)
	}
	if featureID != "" && !matched {
		return nil, fmt.Errorf("未找到名为 %q 的业务模块契约", featureID)
	}
	return written, nil
}

func checkOpenAPISchemaDrift(repoRoot string) []string {
	var errs []string
	if doc, err := RenderOpenAPIDocument("core", desktopipc.RPCSchemaCatalog, desktopipc.EventTopicCatalog); err == nil {
		errs = append(errs, checkGeneratedFileDrift(
			openAPISchemaPath(repoRoot, "core"),
			doc,
			"OpenAPI 3.1 核心契约已漂移，请运行 `go -C backend run ./cmd/motehalo-cli arch gen-contracts`",
		)...)
	}
	for _, fc := range background.WorkshopFeatureContracts() {
		if len(fc.RPCSchemas) == 0 && len(fc.EventTopics) == 0 {
			continue
		}
		if doc, err := RenderOpenAPIDocument(fc.ID, fc.RPCSchemas, fc.EventTopics); err == nil {
			errs = append(errs, checkGeneratedFileDrift(
				openAPISchemaPath(repoRoot, fc.ID),
				doc,
				fmt.Sprintf("模块 %s 的 OpenAPI 3.1 契约已漂移，请运行 `go -C backend run ./cmd/motehalo-cli arch gen-contracts --feature %s`", fc.ID, fc.ID),
			)...)
		}
	}
	return errs
}
