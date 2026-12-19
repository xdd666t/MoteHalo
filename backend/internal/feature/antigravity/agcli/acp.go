package agcli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/antigravity/proto"
)

const agCLIAcpTimeout = 20 * time.Second

type ACPModel struct {
	ID   string
	Name string
}

type ACPMetadata struct {
	SubscriptionTier string
	TierID           string
	Models           []ACPModel
}

func (m *Manager) fetchACPMetadataViaCLI(
	ctx context.Context,
	binary string,
	tmpHome string,
	credBytes []byte,
	proxyEnv, removeEnv []string,
	expectedEmail string,
) *ACPMetadata {
	acpHome := filepath.Join(tmpHome, "acp")
	acpProfileDir := filepath.Join(acpHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(acpProfileDir, 0o700); err != nil {
		return nil
	}
	if err := persistence.AtomicWriteFile(filepath.Join(acpProfileDir, proto.CLISessionFileName), credBytes, 0o600); err != nil {
		return nil
	}

	extraEnv := []string{
		"HOME=" + acpHome, "USERPROFILE=" + acpHome, "TMPDIR=" + acpHome, "TMP=" + acpHome, "TEMP=" + acpHome,
		"GEMINI_HOME=" + filepath.Join(acpHome, ".gemini"),
		proto.DesktopForceEnv + "=1", proto.CLIForceProfileEnv + "=1",
		"AGY_CLI_NONINTERACTIVE_HEADLESS=1", "AGY_CLI_DISABLE_AUTO_UPDATE=true",
	}
	extraEnv = append(extraEnv, proxyEnv...)

	acpLogFile := filepath.Join(acpProfileDir, "cli.log")
	resetRunCLILog(acpProfileDir)
	acpArgs := []string{"acp", "--stdio", "--log-file", acpLogFile}

	acpCtx, acpCancel := context.WithTimeout(ctx, agCLIAcpTimeout)
	defer acpCancel()

	var res process.CaptureResult
	var err error
	if m.AgyRunner != nil {
		res, err = m.AgyRunner(acpCtx, binary, acpArgs, acpHome, extraEnv, removeEnv)
	} else {
		res, err = process.RunCaptured(acpCtx, process.CaptureOptions{
			Name:           "agy-acp",
			Executable:     binary,
			Args:           acpArgs,
			WorkDir:        acpHome,
			ExtraEnv:       extraEnv,
			RemoveEnvKeys:  removeEnv,
			Stdin:          BuildACPProbeStdin(acpHome),
			KeepStdinOpen:  true,
			StopWhenStdout: hasACPSessionNewResponse,
			MaxOutputBytes: 512 * 1024,
		})
	}
	if err != nil || (res.ExitCode != 0 && len(res.Stdout) == 0) {
		return nil
	}
	if m.AgyRunner == nil && !VerifyProfileIdentity(acpProfileDir, expectedEmail) {
		return nil
	}
	return ParseACPSessionNewOutput(res.Stdout)
}

func BuildACPProbeStdin(workDir string) []byte {
	initMsg := map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{
			"protocolVersion": 1,
			"clientCapabilities": map[string]any{
				"_meta": map[string]any{"antigravity": map[string]any{"tier": true}},
			},
		},
	}
	sessMsg := map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "session/new",
		"params": map[string]any{"cwd": workDir, "mcpServers": []any{}},
	}
	b1, _ := json.Marshal(initMsg)
	b2, _ := json.Marshal(sessMsg)
	var buf bytes.Buffer
	buf.Write(b1)
	buf.WriteByte('\n')
	buf.Write(b2)
	buf.WriteByte('\n')
	return buf.Bytes()
}

func hasACPSessionNewResponse(stdout []byte) bool {
	lastNL := bytes.LastIndexByte(stdout, '\n')
	if lastNL < 0 {
		return false
	}
	for _, rawLine := range bytes.Split(stdout[:lastNL], []byte{'\n'}) {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			continue
		}
		var hdr struct {
			ID *int `json:"id"`
		}
		if json.Unmarshal(trimmed, &hdr) == nil && hdr.ID != nil && *hdr.ID == 2 {
			return true
		}
	}
	return false
}

func ParseACPSessionNewOutput(stdout []byte) *ACPMetadata {
	for _, rawLine := range bytes.Split(stdout, []byte{'\n'}) {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			continue
		}
		if meta := decodeACPSessionNewLine(trimmed); meta != nil {
			return meta
		}
	}
	return nil
}

func decodeACPSessionNewLine(trimmed []byte) *ACPMetadata {
	var msg struct {
		ID     *int `json:"id"`
		Result *struct {
			Models *struct {
				AvailableModels []struct {
					ModelID string `json:"modelId"`
					Name    string `json:"name"`
				} `json:"availableModels"`
			} `json:"models"`
			Meta *struct {
				Antigravity *struct {
					Tier *struct {
						ID   string `json:"id"`
						Name string `json:"name"`
					} `json:"tier"`
				} `json:"antigravity"`
			} `json:"_meta"`
		} `json:"result"`
	}
	if json.Unmarshal(trimmed, &msg) != nil || msg.ID == nil || *msg.ID != 2 || msg.Result == nil {
		return nil
	}
	meta := &ACPMetadata{}
	if msg.Result.Meta != nil && msg.Result.Meta.Antigravity != nil && msg.Result.Meta.Antigravity.Tier != nil {
		t := msg.Result.Meta.Antigravity.Tier
		meta.TierID = strings.TrimSpace(t.ID)
		meta.SubscriptionTier = normalizeACPTier(meta.TierID, t.Name)
	}
	if msg.Result.Models != nil {
		for _, md := range msg.Result.Models.AvailableModels {
			if mid := strings.TrimSpace(md.ModelID); mid != "" {
				meta.Models = append(meta.Models, ACPModel{ID: mid, Name: spi.NonEmptyOr(strings.TrimSpace(md.Name), mid)})
			}
		}
	}
	return meta
}

func normalizeACPTier(tierID, tierName string) string {
	for _, cand := range []string{proto.NormalizeSubscriptionTier(tierID), proto.NormalizeSubscriptionTier(tierName)} {
		switch cand {
		case "FREE", "PRO", "ULTRA", "ULTRA LITE":
			return cand
		}
	}
	return spi.NonEmptyOr(proto.NormalizeSubscriptionTier(tierID), proto.NormalizeSubscriptionTier(tierName))
}

func ApplyACPMetadataToQuota(q *proto.Quota, meta *ACPMetadata) {
	if q == nil || meta == nil {
		return
	}
	if meta.TierID != "" {
		q.TierID = meta.TierID
	}
	if meta.SubscriptionTier != "" {
		q.SubscriptionTier = meta.SubscriptionTier
	}
	if len(meta.Models) == 0 {
		return
	}
	models := make([]proto.ModelQuota, 0, len(meta.Models))
	for _, md := range meta.Models {
		pool := proto.EventPoolKey(md.ID + " " + md.Name)
		matched, hasBucket := pickModelQuotaBucket(q.Buckets, pool)
		mq := proto.ModelQuota{Name: md.ID, DisplayName: md.Name, Percentage: 100}
		if hasBucket {
			mq.Percentage, mq.ResetAt, mq.ResetRaw = matched.Percentage, matched.ResetAt, matched.ResetRaw
		}
		models = append(models, mq)
	}
	q.Models = models
}

func pickModelQuotaBucket(buckets []proto.QuotaBucket, pool string) (proto.QuotaBucket, bool) {
	var fallback *proto.QuotaBucket
	for i := range buckets {
		b := &buckets[i]
		if pool != "" && proto.BucketPoolKey(b.Group, b.Key) != pool {
			continue
		}
		if proto.NormalizeBucketPeriod(*b) == "5h" {
			return *b, true
		}
		if fallback == nil {
			fallback = b
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return proto.QuotaBucket{}, false
}
