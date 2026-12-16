//go:build windows

package appdiscover

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

const (
	lnkHeaderSize       = 0x4C
	lnkFlagIDList       = 0x00000001
	lnkFlagLinkInfo     = 0x00000002
	lnkFlagName         = 0x00000004
	lnkFlagRelativePath = 0x00000008
	lnkFlagWorkingDir   = 0x00000010
	lnkFlagArguments    = 0x00000020
	lnkFlagIconLocation = 0x00000040
	lnkFlagIsUnicode    = 0x00000080
	lnkInfoVolAndLocal  = 0x00000001
	lnkExtraEnvBlockSig = 0xA0000001
)

var lnkCLSID = [16]byte{
	0x01, 0x14, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00,
	0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46,
}

// ParseShortcutTarget 纯 Go 只读解析 Windows `.lnk` (MS-SHLLINK) 指向的目标可执行文件路径。
func ParseShortcutTarget(lnkPath string) string {
	raw, err := os.ReadFile(lnkPath)
	if err != nil {
		return ""
	}
	return parseShortcutBytes(raw, filepath.Dir(lnkPath))
}

func parseShortcutBytes(raw []byte, baseDir string) string {
	if len(raw) < lnkHeaderSize {
		return ""
	}
	if binary.LittleEndian.Uint32(raw[0:4]) != lnkHeaderSize || !bytes.Equal(raw[4:20], lnkCLSID[:]) {
		return ""
	}
	flags := binary.LittleEndian.Uint32(raw[20:24])
	pos := lnkHeaderSize
	if flags&lnkFlagIDList != 0 {
		if pos+2 > len(raw) {
			return ""
		}
		pos += 2 + int(binary.LittleEndian.Uint16(raw[pos:pos+2]))
	}
	var localTarget string
	if flags&lnkFlagLinkInfo != 0 {
		var ok bool
		localTarget, pos, ok = parseLnkLinkInfo(raw, pos)
		if !ok {
			return ""
		}
	}
	relTarget, pos := parseLnkStringData(raw, pos, flags)
	envTarget := parseLnkExtraEnvBlock(raw, pos)
	if envTarget != "" {
		if expanded := expandWinEnvVars(envTarget); !strings.Contains(expanded, "%") {
			return expanded
		}
	}
	if localTarget != "" {
		return localTarget
	}
	if relTarget != "" && baseDir != "" {
		return filepath.Clean(filepath.Join(baseDir, relTarget))
	}
	return envTarget
}

func parseLnkLinkInfo(raw []byte, pos int) (string, int, bool) {
	if pos+12 > len(raw) {
		return "", pos, false
	}
	infoSize := int(binary.LittleEndian.Uint32(raw[pos : pos+4]))
	infoHdrSize := int(binary.LittleEndian.Uint32(raw[pos+4 : pos+8]))
	infoFlags := binary.LittleEndian.Uint32(raw[pos+8 : pos+12])
	if infoSize < 12 || pos+infoSize > len(raw) {
		return "", pos, false
	}
	info := raw[pos : pos+infoSize]
	if infoFlags&lnkInfoVolAndLocal == 0 {
		return "", pos + infoSize, true
	}
	if local := decodeLnkUnicodeLocal(info, infoHdrSize); local != "" {
		return local, pos + infoSize, true
	}
	return decodeLnkASCIILocal(info), pos + infoSize, true
}

func decodeLnkUnicodeLocal(info []byte, infoHdrSize int) string {
	if infoHdrSize < 0x24 || len(info) < 36 {
		return ""
	}
	localOff := int(binary.LittleEndian.Uint32(info[28:32]))
	suffixOff := int(binary.LittleEndian.Uint32(info[32:36]))
	if localOff <= 0 || localOff >= len(info) {
		return ""
	}
	base := readUTF16Z(info[localOff:])
	suffix := ""
	if suffixOff > 0 && suffixOff < len(info) {
		suffix = readUTF16Z(info[suffixOff:])
	}
	return joinLnkPath(base, suffix)
}

func decodeLnkASCIILocal(info []byte) string {
	if len(info) < 28 {
		return ""
	}
	localOff := int(binary.LittleEndian.Uint32(info[16:20]))
	suffixOff := int(binary.LittleEndian.Uint32(info[24:28]))
	if localOff <= 0 || localOff >= len(info) {
		return ""
	}
	base := readASCIIZ(info[localOff:])
	suffix := ""
	if suffixOff > 0 && suffixOff < len(info) {
		suffix = readASCIIZ(info[suffixOff:])
	}
	return joinLnkPath(base, suffix)
}

func parseLnkStringData(raw []byte, pos int, flags uint32) (string, int) {
	var relTarget string
	isUni := flags&lnkFlagIsUnicode != 0
	for _, flag := range []uint32{
		lnkFlagName, lnkFlagRelativePath, lnkFlagWorkingDir, lnkFlagArguments, lnkFlagIconLocation,
	} {
		if flags&flag == 0 {
			continue
		}
		if pos+2 > len(raw) {
			break
		}
		byteLen := int(binary.LittleEndian.Uint16(raw[pos : pos+2]))
		pos += 2
		if isUni {
			byteLen *= 2
		}
		if pos+byteLen > len(raw) {
			break
		}
		if flag == lnkFlagRelativePath && relTarget == "" {
			if isUni {
				relTarget = decodeUTF16Raw(raw[pos : pos+byteLen])
			} else {
				relTarget = string(raw[pos : pos+byteLen])
			}
		}
		pos += byteLen
	}
	return relTarget, pos
}

func parseLnkExtraEnvBlock(raw []byte, pos int) string {
	var envTarget string
	for pos+8 <= len(raw) {
		blkSize := int(binary.LittleEndian.Uint32(raw[pos : pos+4]))
		if blkSize < 4 || pos+blkSize > len(raw) {
			break
		}
		blkSig := binary.LittleEndian.Uint32(raw[pos+4 : pos+8])
		if blkSig == lnkExtraEnvBlockSig && blkSize >= 788 {
			envTarget = readUTF16Z(raw[pos+268 : pos+788])
			if envTarget == "" {
				envTarget = readASCIIZ(raw[pos+8 : pos+268])
			}
		}
		pos += blkSize
	}
	return envTarget
}

func expandWinEnvVars(raw string) string {
	if !strings.Contains(raw, "%") {
		return raw
	}
	var out strings.Builder
	for i := 0; i < len(raw); {
		if raw[i] != '%' {
			out.WriteByte(raw[i])
			i++
			continue
		}
		end := strings.IndexByte(raw[i+1:], '%')
		if end <= 0 {
			out.WriteByte(raw[i])
			i++
			continue
		}
		name := raw[i+1 : i+1+end]
		if val := os.Getenv(name); val != "" {
			out.WriteString(val)
		} else {
			out.WriteString(raw[i : i+1+end+1])
		}
		i += end + 2
	}
	return out.String()
}

func joinLnkPath(base, suffix string) string {
	b, s := strings.TrimSpace(base), strings.TrimSpace(suffix)
	if b == "" {
		return s
	}
	if s == "" {
		return b
	}
	return filepath.Join(b, s)
}

func readUTF16Z(b []byte) string {
	n := len(b) - (len(b) % 2)
	u16 := make([]uint16, 0, n/2)
	for i := 0; i+1 < n; i += 2 {
		v := binary.LittleEndian.Uint16(b[i : i+2])
		if v == 0 {
			break
		}
		u16 = append(u16, v)
	}
	return string(utf16.Decode(u16))
}

func decodeUTF16Raw(b []byte) string {
	n := len(b) - (len(b) % 2)
	u16 := make([]uint16, n/2)
	for i := 0; i < len(u16); i++ {
		u16[i] = binary.LittleEndian.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u16))
}

func readASCIIZ(b []byte) string {
	if idx := bytes.IndexByte(b, 0); idx >= 0 {
		return string(b[:idx])
	}
	return string(b)
}
