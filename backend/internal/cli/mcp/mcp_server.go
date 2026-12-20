package mcp

import (
	"motehalo/backend/internal/cli/usercmd"
	"motehalo/backend/internal/cli/cliutil"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	_ "motehalo/backend/internal/cli/cliutil/locales"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
)

const defaultMCPProtocolVersion = "2024-11-05"

type mcpFraming int

const (
	framingNDJSON mcpFraming = iota
	framingContentLength
)

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type mcpEmptyArgs struct{}

type mcpListAccountsArgs struct {
	Platform string `json:"platform" desc:"Platform ID (list_platforms)"`
}

type mcpGetQuotaArgs struct {
	Platform  string `json:"platform" desc:"Platform ID"`
	AccountID string `json:"account_id" desc:"Account ID or unique email/identifier"`
	Refresh   bool   `json:"refresh,omitempty" desc:"Force remote quota refresh before returning (default false)"`
}

type mcpSwitchAccountArgs struct {
	Platform  string `json:"platform" desc:"Platform ID"`
	AccountID string `json:"account_id" desc:"Target account ID or unique email/identifier"`
	Target    string `json:"target,omitempty" desc:"Optional target variant"`
}

func localizeMCPSchema(schema map[string]any, descKeys map[string]string) map[string]any {
	if props, ok := schema["properties"].(map[string]any); ok {
		for field, key := range descKeys {
			if p, ok := props[field].(map[string]any); ok {
				p["description"] = i18n.T(key)
			}
		}
	}
	return schema
}

func mcpToolDefinitions() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "check_connection",
			Description: i18n.T("cli.mcp.toolCheckConnection"),
			InputSchema: contract.SchemaOf(mcpEmptyArgs{}),
		},
		{
			Name:        "list_platforms",
			Description: i18n.T("cli.mcp.toolListPlatforms"),
			InputSchema: contract.SchemaOf(mcpEmptyArgs{}),
		},
		{
			Name:        "list_accounts",
			Description: i18n.T("cli.mcp.toolListAccounts"),
			InputSchema: localizeMCPSchema(contract.SchemaOf(mcpListAccountsArgs{}), map[string]string{
				"platform": "cli.mcp.propPlatformList",
			}),
		},
		{
			Name:        "get_quota",
			Description: i18n.T("cli.mcp.toolGetQuota"),
			InputSchema: localizeMCPSchema(contract.SchemaOf(mcpGetQuotaArgs{}), map[string]string{
				"platform":   "cli.mcp.propPlatform",
				"account_id": "cli.mcp.propAccountID",
				"refresh":    "cli.mcp.propRefresh",
			}),
		},
		{
			Name:        "switch_account",
			Description: i18n.T("cli.mcp.toolSwitchAccount"),
			InputSchema: localizeMCPSchema(contract.SchemaOf(mcpSwitchAccountArgs{}), map[string]string{
				"platform":   "cli.mcp.propPlatform",
				"account_id": "cli.mcp.propSwitchAccountID",
				"target":     "cli.mcp.propTarget",
			}),
		},
	}
}

func readMCPMessage(br *bufio.Reader) ([]byte, mcpFraming, error) {
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) && strings.TrimSpace(line) == "" {
				return nil, framingNDJSON, io.EOF
			}
			if !errors.Is(err, io.EOF) {
				return nil, framingNDJSON, err
			}
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if errors.Is(err, io.EOF) {
				return nil, framingNDJSON, io.EOF
			}
			continue
		}
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			return []byte(trimmed), framingNDJSON, nil
		}
		// 兼容 LSP / Content-Length 帧头格式
		contentLength := -1
		if strings.HasPrefix(strings.ToLower(trimmed), "content-length:") {
			val := strings.TrimSpace(trimmed[len("content-length:"):])
			if n, convErr := strconv.Atoi(val); convErr == nil && n >= 0 {
				contentLength = n
			}
		}
		for {
			hdr, hdrErr := br.ReadString('\n')
			if hdrErr != nil && !errors.Is(hdrErr, io.EOF) {
				return nil, framingContentLength, hdrErr
			}
			hdrTrim := strings.TrimSpace(hdr)
			if hdrTrim == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(hdrTrim), "content-length:") {
				val := strings.TrimSpace(hdrTrim[len("content-length:"):])
				if n, convErr := strconv.Atoi(val); convErr == nil && n >= 0 {
					contentLength = n
				}
			}
			if errors.Is(hdrErr, io.EOF) {
				break
			}
		}
		if contentLength <= 0 {
			return nil, framingContentLength, errors.New(i18n.T("cli.mcp.invalidContentLength"))
		}
		if contentLength > 4*1024*1024 {
			return nil, framingContentLength, errors.New(i18n.T("cli.mcp.frameTooLarge"))
		}
		buf := make([]byte, contentLength)
		if _, readErr := io.ReadFull(br, buf); readErr != nil {
			return nil, framingContentLength, readErr
		}
		return buf, framingContentLength, nil
	}
}

func writeMCPMessage(w io.Writer, framing mcpFraming, resp mcpResponse) error {
	payload, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	if framing == framingContentLength {
		if _, err = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(payload)); err != nil {
			return err
		}
		_, err = w.Write(payload)
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", payload)
	return err
}

func makeMCPToolResult(data any, toolErr error) map[string]any {
	if toolErr != nil {
		return map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": toolErr.Error()},
			},
			"isError": true,
		}
	}
	raw, _ := json.Marshal(data)
	return map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": string(raw)},
		},
		"structuredContent": data,
		"isError":           false,
	}
}

func dispatchMCPToolCall(ctx context.Context, dataDir string, name string, rawArgs json.RawMessage) map[string]any {
	callCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	switch strings.TrimSpace(name) {
	case "check_connection":
		report := usercmd.FetchDoctorReport(callCtx, dataDir)
		if !report.Connected {
			return makeMCPToolResult(report, errors.New(report.Error))
		}
		return makeMCPToolResult(report, nil)

	case "list_platforms":
		items, err := usercmd.FetchPlatforms(callCtx, dataDir)
		return makeMCPToolResult(map[string]any{"platforms": items}, err)

	case "list_accounts":
		var args struct {
			Platform string `json:"platform"`
		}
		if len(rawArgs) > 0 {
			_ = json.Unmarshal(rawArgs, &args)
		}
		out, err := usercmd.FetchAccountList(callCtx, dataDir, args.Platform)
		return makeMCPToolResult(out, err)

	case "get_quota":
		var args struct {
			Platform  string `json:"platform"`
			AccountID string `json:"account_id"`
			Refresh   bool   `json:"refresh"`
		}
		if len(rawArgs) > 0 {
			_ = json.Unmarshal(rawArgs, &args)
		}
		out, err := usercmd.FetchAccountQuota(callCtx, dataDir, args.Platform, args.AccountID, args.Refresh)
		return makeMCPToolResult(out, err)

	case "switch_account":
		var args struct {
			Platform  string `json:"platform"`
			AccountID string `json:"account_id"`
			Target    string `json:"target"`
		}
		if len(rawArgs) > 0 {
			_ = json.Unmarshal(rawArgs, &args)
		}
		res, err := usercmd.PerformAccountSwitch(callCtx, dataDir, args.Platform, args.AccountID, args.Target)
		return makeMCPToolResult(res, err)

	default:
		return makeMCPToolResult(nil, fmt.Errorf("%s", i18n.T("cli.mcp.unknownTool", name)))
	}
}

func handleMCPRequest(ctx context.Context, dataDir string, req mcpRequest) (mcpResponse, bool) {
	isNotification := len(bytes.TrimSpace(req.ID)) == 0 || string(bytes.TrimSpace(req.ID)) == "null"
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		ver := strings.TrimSpace(p.ProtocolVersion)
		if ver == "" {
			ver = defaultMCPProtocolVersion
		}
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": ver,
				"capabilities": map[string]any{
					"tools": map[string]any{"listChanged": false},
				},
				"serverInfo": map[string]any{
					"name":    "motehalo-mcp",
					"version": foundation.AppVersion(),
				},
			},
		}, true

	case "notifications/initialized", "notifications/cancelled":
		return mcpResponse{}, false

	case "ping":
		if isNotification {
			return mcpResponse{}, false
		}
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		}, true

	case "tools/list":
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": mcpToolDefinitions(),
			},
		}, true

	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
			return mcpResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &mcpError{Code: -32602, Message: i18n.T("cli.mcp.missingToolName")},
			}, true
		}
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  dispatchMCPToolCall(ctx, dataDir, p.Name, p.Arguments),
		}, true

	default:
		if isNotification {
			return mcpResponse{}, false
		}
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &mcpError{Code: -32601, Message: i18n.T("cli.mcp.unsupportedMethod", req.Method)},
		}, true
	}
}

// ServeMCP 在指定读写流上运行零外部依赖的本机 stdio MCP JSON-RPC 2.0 服务端。
func ServeMCP(ctx context.Context, in io.Reader, out io.Writer, dataDir string) error {
	br := bufio.NewReaderSize(in, 256*1024)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		payload, framing, err := readMCPMessage(br)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var req mcpRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			_ = writeMCPMessage(out, framing, mcpResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &mcpError{Code: -32700, Message: i18n.T("cli.mcp.jsonParseFailed")},
			})
			continue
		}
		if resp, shouldReply := handleMCPRequest(ctx, dataDir, req); shouldReply {
			if err := writeMCPMessage(out, framing, resp); err != nil {
				return err
			}
		}
	}
}

// RunMCPCommand 执行 `motehalo-cli mcp serve [--data-dir <dir>]`。
func RunMCPCommand(args []string, in io.Reader, out, errOut io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(errOut, i18n.T("cli.mcp.usage"))
		return 0
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	if sub != "serve" {
		fmt.Fprint(errOut, i18n.T("cli.mcp.unknownSubcmd", sub))
		return 2
	}
	flags := cliutil.ParseArgsFlexible(args[1:], map[string]bool{"data-dir": true})
	if err := ServeMCP(context.Background(), in, out, flags.Strings["data-dir"]); err != nil {
		fmt.Fprintf(errOut, "[motehalo-cli mcp serve] %v\n", err)
		return 1
	}
	return 0
}
