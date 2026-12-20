package session

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	TerminalPointerFileName = "codebuddy_terminal_current.json"
	ProfileBlockStart       = "# >>> motehalo-codebuddy-follow >>>"
	ProfileBlockEnd         = "# <<< motehalo-codebuddy-follow <<<"
	legacyProfileBlockStart = "# >>> mote-codebuddy-follow >>>"
	legacyProfileBlockEnd   = "# <<< mote-codebuddy-follow <<<"
)

type TerminalFollowPointer struct {
	Version    int    `json:"version"`
	Partition  string `json:"partition"`
	AccountID  string `json:"accountId"`
	DataDir    string `json:"dataDir"`
	Executable string `json:"executable"`
}

// TerminalFollowStatus 描述 CodeBuddy 终端跟随（无明文凭据指针 + Shell Profile 钩子）安装状态。
type TerminalFollowStatus struct {
	Installed         bool     `json:"installed"`
	PointerPath       string   `json:"pointerPath"`
	PointerExists     bool     `json:"pointerExists"`
	ActivePartition   string   `json:"activePartition,omitempty"`
	ActiveAccountID   string   `json:"activeAccountId,omitempty"`
	ProfilePaths      []string `json:"profilePaths"`
	InstalledProfiles []string `json:"installedProfiles"`
}

type ProfileEncoding int

const (
	EncUTF8 ProfileEncoding = iota
	EncUTF16LE
	EncUTF16BE
)

const (
	PartitionCN     = "codebuddy_cn"
	PartitionGlobal = "codebuddy"

	DefaultCNBaseURL     = "https://www.codebuddy.cn"
	DefaultGlobalBaseURL = "https://www.codebuddy.ai"
	CNSecretKey          = "planning-genie.new.accessTokencn"
	GLSecretKey          = "planning-genie.new.accessToken"
)

type PartitionSpec struct {
	Key              string
	DisplayName      string
	DefaultBaseURL   string
	DataDirName      string
	SecretKey        string
	ClientID         string
	WindowsExes      []string
	MacAppFilters    []string
	SafeStorageHints []string
	IsCN             bool
}

func SpecForPartition(part string) PartitionSpec {
	if NormalizePartition(part) == PartitionCN {
		return PartitionSpec{
			Key:              PartitionCN,
			DisplayName:      "CodeBuddy CN",
			DefaultBaseURL:   DefaultCNBaseURL,
			DataDirName:      "CodeBuddy CN",
			SecretKey:        CNSecretKey,
			ClientID:         "Tencent-Cloud.genie-ide-cn",
			WindowsExes:      []string{"CodeBuddy CN.exe", "CodeBuddyCN.exe"},
			MacAppFilters:    []string{"CodeBuddy CN.app/", "CodeBuddyCN.app/"},
			SafeStorageHints: []string{"CodeBuddy CN", "CodeBuddyCN"},
			IsCN:             true,
		}
	}
	return PartitionSpec{
		Key:              PartitionGlobal,
		DisplayName:      "CodeBuddy Global",
		DefaultBaseURL:   DefaultGlobalBaseURL,
		DataDirName:      "CodeBuddy",
		SecretKey:        GLSecretKey,
		ClientID:         "Tencent-Cloud.genie-ide",
		WindowsExes:      []string{"CodeBuddy.exe"},
		MacAppFilters:    []string{"CodeBuddy.app/", "CodeBuddy IDE.app/"},
		SafeStorageHints: []string{"CodeBuddy", "CodeBuddy IDE"},
		IsCN:             false,
	}
}

func NormalizePartition(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "codebuddy", "global", "intl", "international", "en", "ai", "codebuddy_ai":
		return "codebuddy"
	default:
		return "codebuddy_cn"
	}
}

// PublishTerminalPointer 写入或清除无敏感凭据的终端跟随指针文件。
func PublishTerminalPointer(dataDir, partition, accountID, executable string) error {
	if strings.TrimSpace(dataDir) == "" {
		return errors.New(i18n.T("codebuddy.dataDirEmpty"))
	}
	ptrPath := filepath.Join(dataDir, TerminalPointerFileName)
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		err := os.Remove(ptrPath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if strings.ContainsAny(accountID, `/\`) || strings.Contains(accountID, "..") {
		return errors.New(i18n.T("codebuddy.accountIDInvalidChars"))
	}
	ptr := TerminalFollowPointer{
		Version:    1,
		Partition:  NormalizePartition(partition),
		AccountID:  accountID,
		DataDir:    dataDir,
		Executable: executable,
	}
	enc, err := json.MarshalIndent(ptr, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(ptrPath, append(enc, '\n'), 0o600)
}

// ClearTerminalPointerIfMatching 仅当终端跟随指针当前指向目标 (partition, accountID) 时清除指针，避免误删其他活跃账号指针。
func ClearTerminalPointerIfMatching(dataDir, partition, accountID string) error {
	if strings.TrimSpace(dataDir) == "" || strings.TrimSpace(accountID) == "" {
		return nil
	}
	ptrPath := filepath.Join(dataDir, TerminalPointerFileName)
	raw, err := os.ReadFile(ptrPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var ptr TerminalFollowPointer
	if json.Unmarshal(raw, &ptr) != nil {
		return nil
	}
	if NormalizePartition(ptr.Partition) == NormalizePartition(partition) && strings.TrimSpace(ptr.AccountID) == strings.TrimSpace(accountID) {
		return PublishTerminalPointer(dataDir, partition, "", "")
	}
	return nil
}

func BuildTerminalProfileBlock(pointerPath, goos string) string {
	if goos == "windows" {
		esc := strings.ReplaceAll(pointerPath, `'`, `''`)
		return fmt.Sprintf(`%s
# Managed by MoteHalo: bare 'codebuddy' command checks MoteHalo secret-free follow pointer before launching the real binary.
function global:codebuddy {
    $pointer = '%s'
    if ($args.Count -eq 0 -and (Test-Path -LiteralPath $pointer)) {
        try { $null = Get-Content -LiteralPath $pointer -Raw | ConvertFrom-Json } catch {}
    }
    $real = Get-Command codebuddy -CommandType Application -All | Select-Object -First 1
    if ($real) { & $real.Source @args } else { Write-Error 'codebuddy command not found' }
}
%s
`, ProfileBlockStart, esc, ProfileBlockEnd)
	}
	esc := strings.ReplaceAll(pointerPath, `'`, `'\''`)
	return fmt.Sprintf(`%s
# Managed by MoteHalo: bare 'codebuddy' command checks MoteHalo secret-free follow pointer before launching the real binary.
codebuddy() {
  if [ "$#" -eq 0 ] && [ -f '%s' ]; then
    :
  fi
  command codebuddy "$@"
}
%s
`, ProfileBlockStart, esc, ProfileBlockEnd)
}

func RemoveManagedProfileBlock(content string) (string, bool) {
	cleaned, ok := removeProfileBlockPair(content, ProfileBlockStart, ProfileBlockEnd)
	if !ok {
		return "", false
	}
	return removeProfileBlockPair(cleaned, legacyProfileBlockStart, legacyProfileBlockEnd)
}

func removeProfileBlockPair(content, startMark, endMark string) (string, bool) {
	start := strings.Index(content, startMark)
	if start < 0 {
		return content, true
	}
	relEnd := strings.Index(content[start:], endMark)
	if relEnd < 0 {
		return "", false
	}
	end := start + relEnd + len(endMark)
	rest := strings.TrimLeft(content[end:], "\r\n")
	return content[:start] + rest, true
}

func ApplyManagedProfileBlock(content, block string) (string, bool) {
	without, ok := RemoveManagedProfileBlock(content)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimRight(without, "\r\n")
	if trimmed == "" {
		return block, true
	}
	return trimmed + "\n" + block, true
}

func ReadProfilePreserving(path string) (string, ProfileEncoding, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", EncUTF8, nil
		}
		return "", EncUTF8, err
	}
	if bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) {
		s, err := decodeUTF16Bytes(raw[2:], true)
		return s, EncUTF16LE, err
	}
	if bytes.HasPrefix(raw, []byte{0xFE, 0xFF}) {
		s, err := decodeUTF16Bytes(raw[2:], false)
		return s, EncUTF16BE, err
	}
	if !utf8.Valid(raw) {
		return "", EncUTF8, errors.New(i18n.T("codebuddy.unsupportedProfileEncoding"))
	}
	return string(raw), EncUTF8, nil
}

func WriteProfilePreserving(path, content string, enc ProfileEncoding) error {
	var out []byte
	switch enc {
	case EncUTF16LE:
		out = append(out, 0xFF, 0xFE)
		for _, u := range utf16.Encode([]rune(content)) {
			var b [2]byte
			binary.LittleEndian.PutUint16(b[:], u)
			out = append(out, b[:]...)
		}
	case EncUTF16BE:
		out = append(out, 0xFE, 0xFF)
		for _, u := range utf16.Encode([]rune(content)) {
			var b [2]byte
			binary.BigEndian.PutUint16(b[:], u)
			out = append(out, b[:]...)
		}
	default:
		out = []byte(content)
	}
	return persistence.AtomicWriteFile(path, out, 0o600)
}

func decodeUTF16Bytes(data []byte, le bool) (string, error) {
	if len(data)%2 != 0 {
		return "", errors.New(i18n.T("codebuddy.invalidUTF16Length"))
	}
	u16 := make([]uint16, len(data)/2)
	for i := range u16 {
		if le {
			u16[i] = binary.LittleEndian.Uint16(data[2*i : 2*i+2])
		} else {
			u16[i] = binary.BigEndian.Uint16(data[2*i : 2*i+2])
		}
	}
	return string(utf16.Decode(u16)), nil
}
