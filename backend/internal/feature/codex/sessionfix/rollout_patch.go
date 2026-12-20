package sessionfix

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

type rolloutPatchKind int

const (
	rolloutPatchInPlace rolloutPatchKind = iota + 1
	rolloutPatchAppend
)

type bytePatch struct {
	offset    int64
	origBytes []byte
	newBytes  []byte
}

type rolloutPatchPlan struct {
	path             string
	kind             rolloutPatchKind
	origSize         int64
	origModTime      time.Time
	inPlace          []bytePatch
	appendBytes      []byte
	needsLeadingNL   bool
	sourceProvider   string
	hasEncryptedData bool
}

func resolveRolloutFilePath(codexHome, rawPath string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return ""
	}
	low := strings.ToLower(trimmed)
	if strings.HasPrefix(low, `\\?\unc\`) {
		trimmed = `\\` + trimmed[8:]
	} else if strings.HasPrefix(low, `\\?\`) {
		trimmed = trimmed[4:]
	}
	if filepath.IsAbs(trimmed) {
		return filepath.Clean(trimmed)
	}
	return filepath.Clean(filepath.Join(codexHome, trimmed))
}

func planRolloutPatches(
	codexHome string,
	refs []rolloutRef,
	target string,
) ([]rolloutPatchPlan, int, map[string]int, error) {
	seen := make(map[string]struct{}, len(refs))
	var plans []rolloutPatchPlan
	skippedCompressed := 0
	encryptedByProvider := make(map[string]int)

	for _, ref := range refs {
		full := resolveRolloutFilePath(codexHome, ref.path)
		if full == "" {
			continue
		}
		key := strings.ToLower(full)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		st, err := os.Stat(full)
		if err != nil {
			if os.IsNotExist(err) && strings.HasSuffix(strings.ToLower(full), ".jsonl") {
				if _, zErr := os.Stat(full + ".zst"); zErr == nil && ref.provider != "" && ref.provider != proto.DefaultModelProviderID && ref.provider != target {
					skippedCompressed++
				}
			}
			continue
		}
		if st.IsDir() || !strings.HasSuffix(strings.ToLower(full), ".jsonl") {
			continue
		}
		plan, hasEnc, srcProv, err := inspectSingleRolloutFile(full, st, target)
		if err != nil {
			return nil, skippedCompressed, encryptedByProvider, err
		}
		if hasEnc && srcProv != "" && srcProv != target {
			encryptedByProvider[srcProv]++
		}
		if plan != nil {
			plans = append(plans, *plan)
		}
	}
	return plans, skippedCompressed, encryptedByProvider, nil
}

type rolloutLineMeta struct {
	Type    string         `json:"type"`
	Ordinal *int64         `json:"ordinal,omitempty"`
	Payload map[string]any `json:"payload"`
}

func inspectSingleRolloutFile(path string, st os.FileInfo, target string) (*rolloutPatchPlan, bool, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, "", err
	}
	defer func() { _ = f.Close() }()

	reader := bufio.NewReaderSize(f, 64*1024)
	var (
		offset        int64
		lastLine      []byte
		lastOrd       *int64
		firstMeta     []byte
		effectiveProv string
		inPlace       []bytePatch
		needsAppend   bool
		hasEncrypted  bool
		endsWithNL    = true
	)

	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			endsWithNL = line[len(line)-1] == '\n'
			trimmed := bytes.TrimRight(line, "\r\n")
			if len(trimmed) > 0 {
				lastLine = trimmed
				if bytes.Contains(trimmed, []byte("encrypted_content")) {
					hasEncrypted = true
				}
				if bytes.Contains(trimmed, []byte(`"session_meta"`)) {
					effectiveProv, firstMeta, needsAppend = handleSessionMetaLine(
						trimmed, offset, target, firstMeta, &inPlace, needsAppend,
					)
				}
			}
			offset += int64(len(line))
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, hasEncrypted, effectiveProv, readErr
		}
	}

	// 内置 "openai" 永远存在，无需触碰原生 openai rollout（实测 codex app-server 会直接按 SQLite 的 model_provider 恢复）。
	if effectiveProv == "" || effectiveProv == target || effectiveProv == proto.DefaultModelProviderID {
		return nil, hasEncrypted, effectiveProv, nil
	}

	if !needsAppend && len(inPlace) > 0 {
		return &rolloutPatchPlan{
			path:             path,
			kind:             rolloutPatchInPlace,
			origSize:         st.Size(),
			origModTime:      st.ModTime(),
			inPlace:          inPlace,
			sourceProvider:   effectiveProv,
			hasEncryptedData: hasEncrypted,
		}, hasEncrypted, effectiveProv, nil
	}

	if len(lastLine) > 0 {
		var tail struct {
			Ordinal *int64 `json:"ordinal"`
		}
		if json.Unmarshal(lastLine, &tail) == nil && tail.Ordinal != nil {
			lastOrd = tail.Ordinal
		}
	}
	appendBytes, err := buildAppendSessionMetaLine(firstMeta, target, lastOrd)
	if err != nil {
		return nil, hasEncrypted, effectiveProv, err
	}
	return &rolloutPatchPlan{
		path:             path,
		kind:             rolloutPatchAppend,
		origSize:         st.Size(),
		origModTime:      st.ModTime(),
		appendBytes:      appendBytes,
		needsLeadingNL:   !endsWithNL && st.Size() > 0,
		sourceProvider:   effectiveProv,
		hasEncryptedData: hasEncrypted,
	}, hasEncrypted, effectiveProv, nil
}

func handleSessionMetaLine(
	trimmed []byte,
	lineOffset int64,
	target string,
	firstMeta []byte,
	inPlace *[]bytePatch,
	needsAppend bool,
) (string, []byte, bool) {
	var rec rolloutLineMeta
	if json.Unmarshal(trimmed, &rec) != nil || rec.Type != "session_meta" || rec.Payload == nil {
		return "", firstMeta, needsAppend
	}
	prov, _ := rec.Payload["model_provider"].(string)
	prov = strings.TrimSpace(prov)
	if len(firstMeta) == 0 {
		firstMeta = append([]byte(nil), trimmed...)
	}
	if prov == "" || prov == target || prov == proto.DefaultModelProviderID {
		return prov, firstMeta, needsAppend
	}
	if patch, ok := buildSameLengthProviderPatch(trimmed, lineOffset, prov, target); ok {
		*inPlace = append(*inPlace, patch)
	} else {
		needsAppend = true
	}
	return prov, firstMeta, needsAppend
}

// buildSameLengthProviderPatch 在 JSON 行内精确寻找 "model_provider"<ws>:<ws>"<old>" 区间，
// 以合法 JSON 空白补齐为完全相同的字节长度，保证文件总字节数、全部后续行偏移与 ordinal 100% 不变。
func buildSameLengthProviderPatch(line []byte, lineOffset int64, oldProvider, target string) (bytePatch, bool) {
	oldQuoted, err1 := json.Marshal(oldProvider)
	newQuoted, err2 := json.Marshal(target)
	if err1 != nil || err2 != nil {
		return bytePatch{}, false
	}
	spanStart, spanEnd, ok := findModelProviderTokenSpan(line, oldQuoted)
	if !ok {
		return bytePatch{}, false
	}
	spanLen := spanEnd - spanStart
	const keyPrefix = `"model_provider":`
	needed := len(keyPrefix) + len(newQuoted)
	if needed > spanLen {
		return bytePatch{}, false
	}
	pad := bytes.Repeat([]byte{' '}, spanLen-needed)
	replacement := make([]byte, 0, spanLen)
	replacement = append(replacement, keyPrefix...)
	replacement = append(replacement, pad...)
	replacement = append(replacement, newQuoted...)

	candidate := make([]byte, len(line))
	copy(candidate, line)
	copy(candidate[spanStart:spanEnd], replacement)

	var verify rolloutLineMeta
	if json.Unmarshal(candidate, &verify) != nil || verify.Type != "session_meta" {
		return bytePatch{}, false
	}
	got, _ := verify.Payload["model_provider"].(string)
	if got != target || len(candidate) != len(line) {
		return bytePatch{}, false
	}
	orig := append([]byte(nil), line[spanStart:spanEnd]...)
	return bytePatch{
		offset:    lineOffset + int64(spanStart),
		origBytes: orig,
		newBytes:  replacement,
	}, true
}

func findModelProviderTokenSpan(line, oldQuoted []byte) (int, int, bool) {
	const key = `"model_provider"`
	n := len(line)
	for i := 0; i < n; {
		if line[i] != '"' {
			i++
			continue
		}
		strEnd := scanJSONStringEnd(line, i)
		if strEnd < 0 {
			return 0, 0, false
		}
		if valEnd, ok := matchJSONStringValueAfterKey(line, i, strEnd, key, oldQuoted); ok {
			return i, valEnd, true
		}
		i = strEnd
	}
	return 0, 0, false
}

func matchJSONStringValueAfterKey(line []byte, keyStart, keyEnd int, key string, oldQuoted []byte) (int, bool) {
	if !bytes.Equal(line[keyStart:keyEnd], []byte(key)) {
		return 0, false
	}
	pos := skipJSONSpaces(line, keyEnd)
	if pos >= len(line) || line[pos] != ':' {
		return 0, false
	}
	valStart := skipJSONSpaces(line, pos+1)
	if valStart >= len(line) || line[valStart] != '"' {
		return 0, false
	}
	valEnd := scanJSONStringEnd(line, valStart)
	if valEnd <= valStart || !bytes.Equal(line[valStart:valEnd], oldQuoted) {
		return 0, false
	}
	return valEnd, true
}

func scanJSONStringEnd(b []byte, start int) int {
	for i := start + 1; i < len(b); i++ {
		if b[i] == '\\' {
			i++
			continue
		}
		if b[i] == '"' {
			return i + 1
		}
	}
	return -1
}

func skipJSONSpaces(b []byte, pos int) int {
	for pos < len(b) && (b[pos] == ' ' || b[pos] == '\t' || b[pos] == '\r' || b[pos] == '\n') {
		pos++
	}
	return pos
}

func buildAppendSessionMetaLine(firstMeta []byte, target string, lastOrdinal *int64) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(firstMeta, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("codex.sfixParseSessionMetaFailed"), err)
	}
	payload, _ := raw["payload"].(map[string]any)
	if payload == nil {
		return nil, errors.New(i18n.T("codex.sfixMissingPayload"))
	}
	payload["model_provider"] = target
	if lastOrdinal != nil {
		raw["ordinal"] = *lastOrdinal + 1
	}
	enc, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	return append(enc, '\n'), nil
}

func applyRolloutPatch(plan rolloutPatchPlan) error {
	st, err := os.Stat(plan.path)
	if err != nil {
		return err
	}
	if st.Size() != plan.origSize {
		return errors.New(i18n.T("codex.sfixFileChangedAbort", filepath.Base(plan.path)))
	}
	f, err := os.OpenFile(plan.path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	var writeErr error
	if plan.kind == rolloutPatchInPlace {
		for _, p := range plan.inPlace {
			if _, writeErr = f.WriteAt(p.newBytes, p.offset); writeErr != nil {
				break
			}
		}
	} else {
		if _, writeErr = f.Seek(0, io.SeekEnd); writeErr == nil {
			if plan.needsLeadingNL {
				_, writeErr = f.Write([]byte{'\n'})
			}
			if writeErr == nil {
				_, writeErr = f.Write(plan.appendBytes)
			}
		}
	}
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	_ = os.Chtimes(plan.path, plan.origModTime, plan.origModTime)
	return nil
}

func rollbackRolloutPatch(plan rolloutPatchPlan) error {
	f, err := os.OpenFile(plan.path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	var restoreErr error
	if plan.kind == rolloutPatchInPlace {
		for _, p := range plan.inPlace {
			if _, restoreErr = f.WriteAt(p.origBytes, p.offset); restoreErr != nil {
				break
			}
		}
	} else {
		restoreErr = f.Truncate(plan.origSize)
	}
	if restoreErr == nil {
		restoreErr = f.Sync()
	}
	closeErr := f.Close()
	if restoreErr != nil {
		return restoreErr
	}
	if closeErr != nil {
		return closeErr
	}
	_ = os.Chtimes(plan.path, plan.origModTime, plan.origModTime)
	return nil
}
