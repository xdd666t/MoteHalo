package antigravity

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
)

const (
	agAuthContextSentinelKey = "authStateWithContextSentinelKey"
	agUserStatusSentinelKey  = "userStatusSentinelKey"
	agOAuthTokenSentinelKey  = "oauthTokenInfoSentinelKey"
)

func pbEncodeVarint(v uint64) []byte {
	var out []byte
	for v >= 0x80 {
		out = append(out, byte((v&0x7F)|0x80))
		v >>= 7
	}
	out = append(out, byte(v))
	return out
}

func pbEncodeLenDelim(fieldNum uint32, data []byte) []byte {
	out := pbEncodeVarint((uint64(fieldNum) << 3) | 2)
	out = append(out, pbEncodeVarint(uint64(len(data)))...)
	return append(out, data...)
}

func pbEncodeString(fieldNum uint32, value string) []byte {
	return pbEncodeLenDelim(fieldNum, []byte(value))
}

func pbEncodeVarintField(fieldNum uint32, value uint64) []byte {
	out := pbEncodeVarint(uint64(fieldNum) << 3)
	return append(out, pbEncodeVarint(value)...)
}

func pbReadVarint(data []byte, offset int) (uint64, int, error) {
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

func pbSkipField(data []byte, offset int, wireType uint8) (int, error) {
	switch wireType {
	case 0:
		_, next, err := pbReadVarint(data, offset)
		return next, err
	case 1:
		if offset+8 > len(data) {
			return 0, errors.New("64-bit out of bounds")
		}
		return offset + 8, nil
	case 2:
		l, start, err := pbReadVarint(data, offset)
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

func pbExtractStringField(data []byte, targetField uint32) (string, bool) {
	offset := 0
	for offset < len(data) {
		tag, nextOff, err := pbReadVarint(data, offset)
		if err != nil {
			return "", false
		}
		wt, fn := uint8(tag&7), uint32(tag>>3)
		if fn == targetField && wt == 2 {
			l, start, err := pbReadVarint(data, nextOff)
			if err != nil || start+int(l) > len(data) {
				return "", false
			}
			return string(data[start : start+int(l)]), true
		}
		offset, err = pbSkipField(data, nextOff, wt)
		if err != nil {
			return "", false
		}
	}
	return "", false
}

func agCreateOAuthInfo(accessToken, refreshToken string, expirySec int64, isGCPTos bool, idToken, email string) []byte {
	lower := strings.ToLower(strings.TrimSpace(email))
	if strings.HasSuffix(lower, "@gmail.com") || strings.HasSuffix(lower, "@googlemail.com") {
		isGCPTos = false
	}
	tsMsg := append(pbEncodeVarintField(1, uint64(expirySec)), pbEncodeVarintField(2, 0)...)
	var out []byte
	out = append(out, pbEncodeString(1, accessToken)...)
	out = append(out, pbEncodeString(2, "Bearer")...)
	out = append(out, pbEncodeString(3, refreshToken)...)
	out = append(out, pbEncodeLenDelim(4, tsMsg)...)
	if trimmed := strings.TrimSpace(idToken); trimmed != "" {
		out = append(out, pbEncodeString(5, trimmed)...)
	}
	if isGCPTos {
		out = append(out, pbEncodeVarintField(6, 1)...)
	}
	return out
}

func agCreateUnifiedTopicEntry(sentinelKey string, payload []byte) []byte {
	row := pbEncodeString(1, base64.StdEncoding.EncodeToString(payload))
	entry := append(pbEncodeString(1, sentinelKey), pbEncodeLenDelim(2, row)...)
	return pbEncodeLenDelim(1, entry)
}

func agCreateMinimalUserStatusPayload(email string) []byte {
	return append(pbEncodeString(3, email), pbEncodeString(7, email)...)
}

func agCreateStringValuePayload(value string) []byte { return pbEncodeString(3, value) }

func agRemoveUnifiedTopicEntry(data []byte, targetKey string) ([]byte, error) {
	var res []byte
	offset := 0
	for offset < len(data) {
		start := offset
		tag, nextOff, err := pbReadVarint(data, offset)
		if err != nil {
			return nil, err
		}
		wt, fn := uint8(tag&7), uint32(tag>>3)
		endOff, err := pbSkipField(data, nextOff, wt)
		if err != nil {
			return nil, err
		}
		drop := false
		if fn == 1 && wt == 2 {
			if l, cStart, err := pbReadVarint(data, nextOff); err == nil && cStart+int(l) <= len(data) {
				if k, ok := pbExtractStringField(data[cStart:cStart+int(l)], 1); ok && k == targetKey {
					drop = true
				}
			}
		}
		if !drop {
			res = append(res, data[start:endOff]...)
		}
		offset = endOff
	}
	return res, nil
}

func agExtractRefreshTokenFromUnifiedOAuth(data []byte) string {
	offset := 0
	for offset < len(data) {
		tag, nextOff, err := pbReadVarint(data, offset)
		if err != nil {
			return ""
		}
		wt, fn := uint8(tag&7), uint32(tag>>3)
		if fn == 1 && wt == 2 {
			if l, cStart, err := pbReadVarint(data, nextOff); err == nil && cStart+int(l) <= len(data) {
				entry := data[cStart : cStart+int(l)]
				if key, ok := pbExtractStringField(entry, 1); ok && key == agOAuthTokenSentinelKey {
					if rowStr, ok := pbExtractStringField(entry, 2); ok {
						if b64, ok := pbExtractStringField([]byte(rowStr), 1); ok {
							if raw, dErr := base64.StdEncoding.DecodeString(strings.TrimSpace(b64)); dErr == nil {
								if rt, _ := pbExtractStringField(raw, 3); strings.TrimSpace(rt) != "" {
									return strings.TrimSpace(rt)
								}
							}
						}
					}
				}
			}
		}
		offset, err = pbSkipField(data, nextOff, wt)
		if err != nil {
			return ""
		}
	}
	return ""
}

func agExtractUserStatusEmail(topicBytes []byte) string {
	offset := 0
	for offset < len(topicBytes) {
		tag, nextOff, err := pbReadVarint(topicBytes, offset)
		if err != nil {
			return ""
		}
		wt, fn := uint8(tag&7), uint32(tag>>3)
		if fn == 1 && wt == 2 {
			if l, cStart, err := pbReadVarint(topicBytes, nextOff); err == nil && cStart+int(l) <= len(topicBytes) {
				entry := topicBytes[cStart : cStart+int(l)]
				if key, ok := pbExtractStringField(entry, 1); ok && key == agUserStatusSentinelKey {
					if rowStr, ok := pbExtractStringField(entry, 2); ok {
						if b64, ok := pbExtractStringField([]byte(rowStr), 1); ok {
							if raw, dErr := base64.StdEncoding.DecodeString(strings.TrimSpace(b64)); dErr == nil {
								for _, fn2 := range []uint32{7, 3} {
									if cand, found := pbExtractStringField(raw, fn2); found && strings.Contains(cand, "@") {
										return strings.ToLower(strings.TrimSpace(cand))
									}
								}
							}
						}
					}
				}
			}
		}
		offset, err = pbSkipField(topicBytes, nextOff, wt)
		if err != nil {
			return ""
		}
	}
	return ""
}

// --- 会话 DB Protobuf 解码 ---

var knownModelEnums = map[int64]string{
	342: "GPT-OSS 120B (Medium)", 1016: "Gemini 3.1 Pro (High)",
	1026: "Claude Opus 4.6 (Thinking)", 1035: "Claude Sonnet 4.6 (Thinking)",
	1071: "Gemini 3.6 Flash (High)", 1132: "Gemini 3.5 Flash (High)",
	1298: "Gemini 3.7 Flash", 1318: "Gemini 3.8 Flash", 1319: "Gemini 3.8 Flash (Medium)", 1320: "Gemini 3.8 Flash",
	1401: "Claude Opus 5.5 (Medium)", 1402: "Claude Opus 5.5 (High)",
	1427: "Gemini 4 Carbon (High)", 1437: "Gemini 4 Carbon (Medium)",
	1525: "Gemini 4 Hydrogen (High)", 1526: "Gemini 4 Hydrogen (Medium)", 1528: "Gemini 4 Hydrogen (XHigh)",
	1532: "Gemini 4 Neon (High)", 1533: "Gemini 4 Neon (Medium)", 1535: "Gemini 4 Neon (XHigh)",
}

type pbFieldVal struct {
	wire   uint8
	varint int64
	bytes  []byte
}
type pbMessage map[uint32][]pbFieldVal

func decodePBMessage(data []byte) pbMessage {
	out := make(pbMessage)
	offset := 0
	for offset < len(data) {
		tag, nextOff, err := pbReadVarint(data, offset)
		if err != nil {
			break
		}
		fn, wt := uint32(tag>>3), uint8(tag&7)
		if fn == 0 {
			break
		}
		switch wt {
		case 0:
			v, after, err := pbReadVarint(data, nextOff)
			if err != nil {
				return out
			}
			out[fn] = append(out[fn], pbFieldVal{wire: 0, varint: int64(v)})
			offset = after
		case 1:
			if nextOff+8 > len(data) {
				return out
			}
			out[fn] = append(out[fn], pbFieldVal{wire: 1, bytes: data[nextOff : nextOff+8]})
			offset = nextOff + 8
		case 2:
			l, start, err := pbReadVarint(data, nextOff)
			if err != nil || start+int(l) < start || start+int(l) > len(data) {
				return out
			}
			out[fn] = append(out[fn], pbFieldVal{wire: 2, bytes: data[start : start+int(l)]})
			offset = start + int(l)
		case 5:
			if nextOff+4 > len(data) {
				return out
			}
			out[fn] = append(out[fn], pbFieldVal{wire: 5, bytes: data[nextOff : nextOff+4]})
			offset = nextOff + 4
		default:
			return out
		}
	}
	return out
}

func (m pbMessage) firstInt(f uint32, def int64) int64 {
	if v := m[f]; len(v) > 0 && v[0].wire == 0 {
		return v[0].varint
	}
	return def
}
func (m pbMessage) firstBytes(f uint32) []byte {
	if v := m[f]; len(v) > 0 && v[0].wire == 2 {
		return v[0].bytes
	}
	return nil
}
func (m pbMessage) firstString(f uint32) string { return string(m.firstBytes(f)) }
func (m pbMessage) nested(f uint32) pbMessage {
	if b := m.firstBytes(f); len(b) > 0 {
		return decodePBMessage(b)
	}
	return nil
}

func pbTimestampMs(data []byte) *float64 {
	if len(data) == 0 {
		return nil
	}
	msg := decodePBMessage(data)
	if len(msg[1]) == 0 && len(msg[2]) == 0 {
		return nil
	}
	ms := float64(msg.firstInt(1, 0))*1000.0 + float64(msg.firstInt(2, 0))/1e6
	if math.IsNaN(ms) || math.IsInf(ms, 0) {
		return nil
	}
	return &ms
}

func parseWorkspaceURI(rawURI string) (name, path string) {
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
