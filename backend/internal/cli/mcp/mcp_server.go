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

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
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
	Platform string `json:"platform" desc:"平台 ID（可先通过 list_platforms 获取）"`
}

type mcpGetQuotaArgs struct {
	Platform  string `json:"platform" desc:"平台 ID"`
	AccountID string `json:"account_id" desc:"账号 ID 或唯一邮箱/标识"`
	Refresh   bool   `json:"refresh,omitempty" desc:"是否在返回前强制刷新一次远端配额（默认 false）"`
}

type mcpSwitchAccountArgs struct {
	Platform  string `json:"platform" desc:"平台 ID"`
	AccountID string `json:"account_id" desc:"目标账号 ID 或唯一邮箱/标识"`
	Target    string `json:"target,omitempty" desc:"可选目标变体（如 cli / desktop / wsl / 渠道变体）"`
}

func mcpToolDefinitions() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "check_connection",
			Description: "检查本机 MoteHalo 后台守护进程连通性、版本及托管 AI 平台账号总览。",
			InputSchema: contract.SchemaOf(mcpEmptyArgs{}),
		},
		{
			Name:        "list_platforms",
			Description: "列出本机 MoteHalo 已注册的所有 AI 平台、当前生效账号摘要与客户端探测状态（零凭据）。",
			InputSchema: contract.SchemaOf(mcpEmptyArgs{}),
		},
		{
			Name:        "list_accounts",
			Description: "列出指定 AI 平台下的全部账号脱敏摘要、健康态与剩余配额指标（严禁暴露任何 Token 或密钥）。",
			InputSchema: contract.SchemaOf(mcpListAccountsArgs{}),
		},
		{
			Name:        "get_quota",
			Description: "查询指定平台单个账号的详细配额窗口与重置提示，可选触发一次实时刷新。",
			InputSchema: contract.SchemaOf(mcpGetQuotaArgs{}),
		},
		{
			Name:        "switch_account",
			Description: "通过本机 MoteHalo 守护进程安全切换指定平台的生效账号（自动执行磁盘快照备份与并发锁保护）。",
			InputSchema: contract.SchemaOf(mcpSwitchAccountArgs{}),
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
			return nil, framingContentLength, errors.New("无效的 Content-Length 帧头")
		}
		if contentLength > 4*1024*1024 {
			return nil, framingContentLength, errors.New("MCP 请求帧超过 4MB 上限")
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
		return makeMCPToolResult(nil, fmt.Errorf("未知的 MCP 工具: %s", name))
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
				Error:   &mcpError{Code: -32602, Message: "tools/call 参数无效，缺少 name"},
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
			Error:   &mcpError{Code: -32601, Message: fmt.Sprintf("不支持的 MCP 方法: %s", req.Method)},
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
				Error:   &mcpError{Code: -32700, Message: "JSON 解析失败"},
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
		fmt.Fprintln(errOut, "用法: motehalo-cli mcp serve [--data-dir <dir>]")
		return 0
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	if sub != "serve" {
		fmt.Fprintf(errOut, "[motehalo-cli mcp] 未知子命令: %s（支持: serve）\n", sub)
		return 2
	}
	flags := cliutil.ParseArgsFlexible(args[1:], map[string]bool{"data-dir": true})
	if err := ServeMCP(context.Background(), in, out, flags.Strings["data-dir"]); err != nil {
		fmt.Fprintf(errOut, "[motehalo-cli mcp serve] %v\n", err)
		return 1
	}
	return 0
}
