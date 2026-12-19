package proto

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
)

const (
	AuthContextSentinelKey = "authStateWithContextSentinelKey"
	UserStatusSentinelKey  = "userStatusSentinelKey"
	OAuthTokenSentinelKey  = "oauthTokenInfoSentinelKey"
)

func EncodeVarint(v uint64) []byte {
	var out []byte
	for v >= 0x80 {
		out = append(out, byte((v&0x7F)|0x80))
		v >>= 7
	}
	out = append(out, byte(v))
	return out
}

func EncodeLenDelim(fieldNum uint32, data []byte) []byte {
	out := EncodeVarint((uint64(fieldNum) << 3) | 2)
	out = append(out, EncodeVarint(uint64(len(data)))...)
	return append(out, data...)
}

func EncodeString(fieldNum uint32, value string) []byte {
	return EncodeLenDelim(fieldNum, []byte(value))
}

func EncodeVarintField(fieldNum uint32, value uint64) []byte {
	out := EncodeVarint(uint64(fieldNum) << 3)
	return append(out, EncodeVarint(value)...)
}

func ReadVarint(data []byte, offset int) (uint64, int, error) {
	var res uint64
	var shift uint
	pos := offset
	for {
		if pos >= len(data) {
			return 0, pos, errors.New("protobuf varint incomplete")
		}
		b := data[pos]
		res |= uint64(b&0x7F) << shift
		pos++
		if b&0x80 == 0 {
			return res, pos, nil
		}
		shift += 7
		if shift > 63 {
			return 0, pos, errors.New("protobuf varint overflow")
		}
	}
}

func SkipField(data []byte, offset int, wireType uint8) (int, error) {
	switch wireType {
	case 0:
		_, next, err := ReadVarint(data, offset)
		return next, err
	case 1:
		if offset+8 > len(data) {
			return 0, errors.New("64-bit out of bounds")
		}
		return offset + 8, nil
	case 2:
		l, start, err := ReadVarint(data, offset)
		if err != nil || start+int(l) > len(data) || start+int(l) < start {
			return 0, errors.New("len-delim out of bounds")
		}
		return start + int(l), nil
	case 5:
		if offset+4 > len(data) {
			return 0, errors.New("32-bit out of bounds")
		}
		return offset + 4, nil
	default:
		return 0, fmt.Errorf("unknown wire_type: %d", wireType)
	}
}

func ExtractStringField(data []byte, targetField uint32) (string, bool) {
	offset := 0
	for offset < len(data) {
		tag, nextOff, err := ReadVarint(data, offset)
		if err != nil {
			return "", false
		}
		wt, fn := uint8(tag&7), uint32(tag>>3)
		if fn == targetField && wt == 2 {
			l, start, err := ReadVarint(data, nextOff)
			if err != nil || start+int(l) > len(data) {
				return "", false
			}
			return string(data[start : start+int(l)]), true
		}
		offset, err = SkipField(data, nextOff, wt)
		if err != nil {
			return "", false
		}
	}
	return "", false
}

func CreateOAuthInfo(accessToken, refreshToken string, expirySec int64, isGCPTos bool, idToken, email string) []byte {
	lower := strings.ToLower(strings.TrimSpace(email))
	if strings.HasSuffix(lower, "@gmail.com") || strings.HasSuffix(lower, "@googlemail.com") {
		isGCPTos = false
	}
	tsMsg := append(EncodeVarintField(1, uint64(expirySec)), EncodeVarintField(2, 0)...)
	var out []byte
	out = append(out, EncodeString(1, accessToken)...)
	out = append(out, EncodeString(2, "Bearer")...)
	out = append(out, EncodeString(3, refreshToken)...)
	out = append(out, EncodeLenDelim(4, tsMsg)...)
	if trimmed := strings.TrimSpace(idToken); trimmed != "" {
		out = append(out, EncodeString(5, trimmed)...)
	}
	if isGCPTos {
		out = append(out, EncodeVarintField(6, 1)...)
	}
	return out
}

func CreateUnifiedTopicEntry(sentinelKey string, payload []byte) []byte {
	row := EncodeString(1, base64.StdEncoding.EncodeToString(payload))
	entry := append(EncodeString(1, sentinelKey), EncodeLenDelim(2, row)...)
	return EncodeLenDelim(1, entry)
}

func CreateMinimalUserStatusPayload(email string) []byte {
	return append(EncodeString(3, email), EncodeString(7, email)...)
}

func CreateStringValuePayload(value string) []byte { return EncodeString(3, value) }

func RemoveUnifiedTopicEntry(data []byte, targetKey string) ([]byte, error) {
	var res []byte
	offset := 0
	for offset < len(data) {
		start := offset
		tag, nextOff, err := ReadVarint(data, offset)
		if err != nil {
			return nil, err
		}
		wt, fn := uint8(tag&7), uint32(tag>>3)
		endOff, err := SkipField(data, nextOff, wt)
		if err != nil {
			return nil, err
		}
		if !(fn == 1 && wt == 2 && matchTopicEntryKey(data, nextOff, targetKey)) {
			res = append(res, data[start:endOff]...)
		}
		offset = endOff
	}
	return res, nil
}

func matchTopicEntryKey(data []byte, nextOff int, targetKey string) bool {
	l, cStart, err := ReadVarint(data, nextOff)
	if err != nil || cStart+int(l) > len(data) {
		return false
	}
	k, ok := ExtractStringField(data[cStart:cStart+int(l)], 1)
	return ok && k == targetKey
}

func extractUnifiedTopicPayload(data []byte, targetKey string) ([]byte, bool) {
	offset := 0
	for offset < len(data) {
		tag, nextOff, err := ReadVarint(data, offset)
		if err != nil {
			return nil, false
		}
		wt, fn := uint8(tag&7), uint32(tag>>3)
		if fn == 1 && wt == 2 {
			if raw, ok := decodeTopicEntryPayload(data, nextOff, targetKey); ok {
				return raw, true
			}
		}
		offset, err = SkipField(data, nextOff, wt)
		if err != nil {
			return nil, false
		}
	}
	return nil, false
}

func decodeTopicEntryPayload(data []byte, nextOff int, targetKey string) ([]byte, bool) {
	l, cStart, err := ReadVarint(data, nextOff)
	if err != nil || cStart+int(l) > len(data) {
		return nil, false
	}
	entry := data[cStart : cStart+int(l)]
	key, ok := ExtractStringField(entry, 1)
	if !ok || key != targetKey {
		return nil, false
	}
	rowStr, ok := ExtractStringField(entry, 2)
	if !ok {
		return nil, false
	}
	b64, ok := ExtractStringField([]byte(rowStr), 1)
	if !ok {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	return raw, err == nil
}

func ExtractRefreshTokenFromUnifiedOAuth(data []byte) string {
	raw, ok := extractUnifiedTopicPayload(data, OAuthTokenSentinelKey)
	if !ok {
		return ""
	}
	rt, _ := ExtractStringField(raw, 3)
	return strings.TrimSpace(rt)
}

func ExtractUserStatusEmail(topicBytes []byte) string {
	raw, ok := extractUnifiedTopicPayload(topicBytes, UserStatusSentinelKey)
	if !ok {
		return ""
	}
	for _, fn := range []uint32{7, 3} {
		if cand, found := ExtractStringField(raw, fn); found && strings.Contains(cand, "@") {
			return strings.ToLower(strings.TrimSpace(cand))
		}
	}
	return ""
}

// --- 会话 DB Protobuf 解码 ---

var KnownModelEnums = map[int64]string{
	342: "GPT-OSS 120B (Medium)", 1016: "Gemini 3.1 Pro (High)",
	1026: "Claude Opus 4.6 (Thinking)", 1035: "Claude Sonnet 4.6 (Thinking)",
	1071: "Gemini 3.6 Flash (High)", 1132: "Gemini 3.5 Flash (High)",
	1298: "Gemini 3.7 Flash", 1318: "Gemini 3.8 Flash", 1319: "Gemini 3.8 Flash (Medium)", 1320: "Gemini 3.8 Flash", 1322: "Gemini 3.8 Flash",
	1401: "Claude Opus 5.5 (Medium)", 1402: "Claude Opus 5.5 (High)",
	1404: "Claude Sonnet 5.5 (Medium)", 1405: "Claude Sonnet 5.5 (High)",
	1417: "Gemini 4 Argon (High)", 1418: "Gemini 4 Argon (Medium)",
	1427: "Gemini 4 Carbon (High)", 1437: "Gemini 4 Carbon (Medium)",
	1525: "Gemini 4 Hydrogen (High)", 1526: "Gemini 4 Hydrogen (Medium)", 1527: "Gemini 4 Hydrogen (Low)", 1528: "Gemini 4 Hydrogen (XHigh)", 1530: "Gemini 4 Hydrogen (High)",
	1532: "Gemini 4 Neon (High)", 1533: "Gemini 4 Neon (Medium)", 1535: "Gemini 4 Neon (XHigh)",
	1556: "Gemini Helium (High)", 1557: "Gemini Helium (Medium)", 1559: "Gemini Helium (XHigh)",
	1667: "Orchestrator (Carbon)", 1668: "Orchestrator (Argon)", 1669: "Gemini 4 Hydrogen (Orchestrator)",
}

type FieldVal struct {
	Wire   uint8
	Varint int64
	Bytes  []byte
}

type Message map[uint32][]FieldVal

func DecodeMessage(data []byte) Message {
	out := make(Message)
	offset := 0
	for offset < len(data) {
		tag, nextOff, err := ReadVarint(data, offset)
		if err != nil {
			break
		}
		fn, wt := uint32(tag>>3), uint8(tag&7)
		if fn == 0 {
			break
		}
		switch wt {
		case 0:
			v, after, err := ReadVarint(data, nextOff)
			if err != nil {
				return out
			}
			out[fn] = append(out[fn], FieldVal{Wire: 0, Varint: int64(v)})
			offset = after
		case 1:
			if nextOff+8 > len(data) {
				return out
			}
			out[fn] = append(out[fn], FieldVal{Wire: 1, Bytes: data[nextOff : nextOff+8]})
			offset = nextOff + 8
		case 2:
			l, start, err := ReadVarint(data, nextOff)
			if err != nil || start+int(l) < start || start+int(l) > len(data) {
				return out
			}
			out[fn] = append(out[fn], FieldVal{Wire: 2, Bytes: data[start : start+int(l)]})
			offset = start + int(l)
		case 5:
			if nextOff+4 > len(data) {
				return out
			}
			out[fn] = append(out[fn], FieldVal{Wire: 5, Bytes: data[nextOff : nextOff+4]})
			offset = nextOff + 4
		default:
			return out
		}
	}
	return out
}

func (m Message) FirstInt(f uint32, def int64) int64 {
	if v := m[f]; len(v) > 0 && v[0].Wire == 0 {
		return v[0].Varint
	}
	return def
}

func (m Message) FirstBytes(f uint32) []byte {
	if v := m[f]; len(v) > 0 && v[0].Wire == 2 {
		return v[0].Bytes
	}
	return nil
}

func (m Message) FirstString(f uint32) string { return string(m.FirstBytes(f)) }

func (m Message) Nested(f uint32) Message {
	if b := m.FirstBytes(f); len(b) > 0 {
		return DecodeMessage(b)
	}
	return nil
}

func TimestampMs(data []byte) *float64 {
	if len(data) == 0 {
		return nil
	}
	msg := DecodeMessage(data)
	if len(msg[1]) == 0 && len(msg[2]) == 0 {
		return nil
	}
	ms := float64(msg.FirstInt(1, 0))*1000.0 + float64(msg.FirstInt(2, 0))/1e6
	if math.IsNaN(ms) || math.IsInf(ms, 0) {
		return nil
	}
	return &ms
}

func ParseWorkspaceURI(rawURI string) (name, path string) {
	p := strings.TrimSpace(rawURI)
	if p == "" {
		return "", ""
	}
	low := strings.ToLower(p)
	if strings.HasPrefix(low, "file://") {
		p = strings.TrimPrefix(p[7:], "localhost")
	} else if strings.HasPrefix(low, "vscode-remote://") {
		if idx := strings.IndexByte(p[16:], '/'); idx >= 0 {
			p = p[16+idx:]
		}
	}
	if dec, err := url.PathUnescape(p); err == nil {
		p = dec
	}
	p = strings.ReplaceAll(p, "\\", "/")
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	p = strings.TrimRight(p, "/")
	parts := strings.Split(p, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] != "" {
			return parts[i], p
		}
	}
	return p, p
}
