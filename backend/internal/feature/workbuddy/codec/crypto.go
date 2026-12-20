package codec

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
	_ "motehalo/backend/internal/feature/workbuddy/locales"
)

const (
	KeyTimeout         = 5 * time.Second
	KeyTTL             = 60 * time.Second
	KeyRetryCooldown   = 5 * time.Second
	BindingMissingExit = 3
	LegacySecretKey    = `secret://{"extensionId":"tencent-cloud.coding-copilot","key":"planning-genie.new.accessTokencn"}`
)

func KeyMismatchMsg() string   { return i18n.T("workbuddy.keyMismatchMsg") }
func CryptoInvalidMsg() string { return i18n.T("workbuddy.cryptoInvalidMsg") }
func CryptoUnsupMsg() string   { return i18n.T("workbuddy.cryptoUnsupMsg") }

const OfficialKeyScript = `
let storage;
try {
  if (typeof process._linkedBinding !== 'function') process.exit(3);
  storage = process._linkedBinding('electron_browser_workbuddy_storage');
} catch (_) { process.exit(3); }
try {
  const c = require('crypto');
  const p = JSON.parse(storage.loggerGet());
  if (p.version !== 1 || typeof p.atRestSecretKey !== 'string') process.exit(2);
  const b = Buffer.from(p.atRestSecretKey, 'base64');
  if (b.length !== 32 || b.toString('base64') !== p.atRestSecretKey || b.every(x => x === 0)) process.exit(2);
  const key = c.createHash('sha256').update(p.atRestSecretKey, 'utf8').digest();
  process.stdout.write(key.toString('base64'));
  key.fill(0); b.fill(0);
} catch (_) { process.exit(2); }
`

type OfficialKey struct {
	bytes [32]byte
	id    string
}

type KeyState struct {
	Key        *OfficialKey
	LoadedAt   time.Time
	FailedAt   time.Time
	LastErrMsg string
}

type wbEnvelope struct {
	Suite      uint32 `json:"suite"`
	KeyID      string `json:"keyId"`
	Nonce      string `json:"nonce"`
	AuthTag    string `json:"authTag"`
	Ciphertext string `json:"ciphertext"`
}

func NewOfficialKey(raw [32]byte) *OfficialKey {
	sum := sha256.Sum256(raw[:])
	return &OfficialKey{bytes: raw, id: hex.EncodeToString(sum[:])[:16]}
}

func (k *OfficialKey) Zeroize() {
	if k == nil {
		return
	}
	for i := range k.bytes {
		k.bytes[i] = 0
	}
}

func (k *OfficialKey) aad() []byte {
	out := make([]byte, 0, 64)
	out = append(out, []byte("WB-AAD\x00\x01")...)
	appendLenStr := func(s string) {
		var lb [4]byte
		binary.BigEndian.PutUint32(lb[:], uint32(len(s)))
		out = append(out, lb[:]...)
		out = append(out, s...)
	}
	appendLenStr("WBEV1")
	appendLenStr("sym-v1")
	var one [4]byte
	binary.BigEndian.PutUint32(one[:], 1)
	out = append(out, one[:]...)
	appendLenStr(k.id)
	out = append(out, 2, 0, 0)
	return out
}

func DecodeStrictBase64(encoded string) ([]byte, error) {
	if len(encoded) > 16*1024*1024 {
		return nil, errors.New(CryptoInvalidMsg())
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != encoded {
		return nil, errors.New(CryptoInvalidMsg())
	}
	return raw, nil
}

func (k *OfficialKey) Open(wrapper any) (string, error) {
	obj, ok := wrapper.(map[string]any)
	if !ok {
		return "", errors.New(CryptoInvalidMsg())
	}
	ver, hasVer := obj["$wbEncrypted"]
	if len(obj) != 2 || !hasVer || !isJSONIntOne(ver) {
		return "", errors.New(CryptoUnsupMsg())
	}
	envStr, _ := obj["envelope"].(string)
	if envStr == "" {
		return "", errors.New(CryptoInvalidMsg())
	}
	envBytes, err := DecodeStrictBase64(envStr)
	if err != nil {
		return "", err
	}
	var env wbEnvelope
	dec := json.NewDecoder(strings.NewReader(string(envBytes)))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&env); err != nil {
		return "", errors.New(CryptoInvalidMsg())
	}
	if env.Suite != 1 {
		return "", errors.New(CryptoUnsupMsg())
	}
	if env.KeyID != k.id {
		return "", errors.New(KeyMismatchMsg())
	}
	nonce, err := DecodeStrictBase64(env.Nonce)
	if err != nil || len(nonce) != 12 {
		return "", errors.New(CryptoInvalidMsg())
	}
	tag, err := DecodeStrictBase64(env.AuthTag)
	if err != nil || len(tag) != 16 {
		return "", errors.New(CryptoInvalidMsg())
	}
	ct, err := DecodeStrictBase64(env.Ciphertext)
	if err != nil {
		return "", errors.New(CryptoInvalidMsg())
	}
	block, err := aes.NewCipher(k.bytes[:])
	if err != nil {
		return "", errors.New(CryptoInvalidMsg())
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", errors.New(CryptoInvalidMsg())
	}
	plain, err := gcm.Open(nil, nonce, append(ct, tag...), k.aad())
	if err != nil {
		return "", errors.New(CryptoInvalidMsg())
	}
	return string(plain), nil
}

func (k *OfficialKey) Seal(plaintext string) (map[string]any, error) {
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, errors.New(CryptoInvalidMsg())
	}
	block, err := aes.NewCipher(k.bytes[:])
	if err != nil {
		return nil, errors.New(CryptoInvalidMsg())
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New(CryptoInvalidMsg())
	}
	sealed := gcm.Seal(nil, nonce, []byte(plaintext), k.aad())
	split := len(sealed) - 16
	env := wbEnvelope{
		Suite: 1, KeyID: k.id,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		AuthTag:    base64.StdEncoding.EncodeToString(sealed[split:]),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed[:split]),
	}
	envBytes, err := json.Marshal(env)
	if err != nil {
		return nil, errors.New(CryptoInvalidMsg())
	}
	return map[string]any{"$wbEncrypted": 1, "envelope": base64.StdEncoding.EncodeToString(envBytes)}, nil
}

func isJSONIntOne(v any) bool {
	switch n := v.(type) {
	case float64:
		return n == 1
	case int:
		return n == 1
	case int64:
		return n == 1
	}
	return false
}

func ContainsEncryptedWrapper(v any) bool {
	switch val := v.(type) {
	case map[string]any:
		if _, ok := val["$wbEncrypted"]; ok {
			return true
		}
		for _, child := range val {
			if ContainsEncryptedWrapper(child) {
				return true
			}
		}
	case []any:
		for _, item := range val {
			if ContainsEncryptedWrapper(item) {
				return true
			}
		}
	}
	return false
}

var (
	wbAuthEncryptedFields    = []string{"accessToken", "refreshToken"}
	wbAccountEncryptedFields = []string{"phoneNumber", "departmentFullName", "nickname"}
)

func decodeWBField(obj map[string]any, field string, key *OfficialKey) error {
	raw, exists := obj[field]
	if !exists {
		return nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	if _, enc := m["$wbEncrypted"]; !enc {
		return nil
	}
	plain, err := key.Open(m)
	if err != nil {
		return err
	}
	obj[field] = plain
	return nil
}

func decodeFields(obj map[string]any, fields []string, key *OfficialKey) error {
	for _, f := range fields {
		if err := decodeWBField(obj, f, key); err != nil {
			return err
		}
	}
	return nil
}

func decodeAccountList(items []any, key *OfficialKey) error {
	for _, it := range items {
		acc, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if err := decodeFields(acc, wbAccountEncryptedFields, key); err != nil {
			return err
		}
	}
	return nil
}

func DecodeSessionWithKey(root map[string]any, key *OfficialKey) error {
	if auth, ok := root["auth"].(map[string]any); ok {
		if err := decodeFields(auth, wbAuthEncryptedFields, key); err != nil {
			return err
		}
	}
	if acc, ok := root["account"].(map[string]any); ok {
		if err := decodeFields(acc, wbAccountEncryptedFields, key); err != nil {
			return err
		}
	}
	for _, arrKey := range []string{"accounts", "allAccounts"} {
		if items, ok := root[arrKey].([]any); ok {
			if err := decodeAccountList(items, key); err != nil {
				return err
			}
		}
	}
	if ContainsEncryptedWrapper(root) {
		return errors.New(CryptoUnsupMsg())
	}
	return nil
}

func encodeWBField(obj map[string]any, field string, key *OfficialKey) error {
	raw, exists := obj[field]
	if !exists || raw == nil {
		return nil
	}
	plain, ok := raw.(string)
	if !ok {
		return errors.New(CryptoInvalidMsg())
	}
	wrapped, err := key.Seal(plain)
	if err != nil {
		return err
	}
	obj[field] = wrapped
	return nil
}

func encodeFields(obj map[string]any, fields []string, key *OfficialKey) error {
	for _, f := range fields {
		if err := encodeWBField(obj, f, key); err != nil {
			return err
		}
	}
	return nil
}

func encodeAccountList(items []any, key *OfficialKey) error {
	for _, it := range items {
		acc, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if err := encodeFields(acc, wbAccountEncryptedFields, key); err != nil {
			return err
		}
	}
	return nil
}

func EncodeSessionWithKey(root map[string]any, key *OfficialKey) (map[string]any, error) {
	if ContainsEncryptedWrapper(root) {
		return nil, errors.New(CryptoInvalidMsg())
	}
	cloned := hostenv.DeepCloneJSONMap(root)
	if auth, ok := cloned["auth"].(map[string]any); ok {
		if err := encodeFields(auth, wbAuthEncryptedFields, key); err != nil {
			return nil, err
		}
	}
	if acc, ok := cloned["account"].(map[string]any); ok {
		if err := encodeFields(acc, wbAccountEncryptedFields, key); err != nil {
			return nil, err
		}
	}
	for _, arrKey := range []string{"accounts", "allAccounts"} {
		if items, ok := cloned[arrKey].([]any); ok {
			if err := encodeAccountList(items, key); err != nil {
				return nil, err
			}
		}
	}
	return cloned, nil
}

func OfficialNodeExecutableFor(path, partition string) string {
	launcher := strings.TrimSpace(path)
	if launcher == "" {
		return ""
	}
	spec := SpecForPartition(partition)
	if st, err := os.Stat(launcher); err == nil && st.IsDir() {
		if strings.HasSuffix(strings.ToLower(launcher), ".app") {
			if bin := hostenv.ResolveDarwinAppBundleBinary(launcher); bin != "" {
				return bin
			}
		}
		launcher = filepath.Join(launcher, spec.ExeNames[0])
	}
	parent := filepath.Dir(launcher)
	entries, err := os.ReadDir(filepath.Join(parent, "versions"))
	if err != nil {
		return launcher
	}
	appExeName := spec.ExeNames[len(spec.ExeNames)-1]
	type verExe struct {
		parts []int
		path  string
	}
	var found []verExe
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		nums, valid := parseDotVersionParts(e.Name())
		if !valid {
			continue
		}
		cand := filepath.Join(parent, "versions", e.Name(), appExeName)
		if hostenv.FileExistsRegular(cand) {
			found = append(found, verExe{parts: nums, path: cand})
		}
	}
	if len(found) == 0 {
		return launcher
	}
	sort.Slice(found, func(i, j int) bool { return compareVersionParts(found[i].parts, found[j].parts) > 0 })
	return found[0].path
}

func parseDotVersionParts(name string) ([]int, bool) {
	rawParts := strings.Split(name, ".")
	if len(rawParts) == 0 {
		return nil, false
	}
	nums := make([]int, 0, len(rawParts))
	for _, seg := range rawParts {
		n, err := strconv.Atoi(seg)
		if err != nil {
			return nil, false
		}
		nums = append(nums, n)
	}
	return nums, true
}

func compareVersionParts(a, b []int) int {
	n := max(len(a), len(b))
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if av != bv {
			if av > bv {
				return 1
			}
			return -1
		}
	}
	return 0
}

func ReadLegacyStateDB(appDataDir string) (string, error) {
	userDataDir := filepath.Join(appDataDir, "WorkBuddy")
	dbPath := filepath.Join(userDataDir, "User", "globalStorage", "state.vscdb")
	if !hostenv.FileExistsRegular(dbPath) {
		return "", os.ErrNotExist
	}
	db, err := sql.Open("sqlite", dbPath+"?mode=ro")
	if err != nil {
		return "", err
	}
	defer db.Close()
	var rawVal string
	if err = db.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, LegacySecretKey).Scan(&rawVal); err != nil {
		return "", err
	}
	var bufObj struct {
		Data []byte `json:"data"`
	}
	if json.Unmarshal([]byte(rawVal), &bufObj) == nil && len(bufObj.Data) > 0 {
		plain, decErr := platform.DecryptElectronSafeStorage(userDataDir, bufObj.Data)
		if decErr != nil {
			return "", decErr
		}
		return strings.TrimSpace(string(plain)), nil
	}
	return strings.TrimSpace(rawVal), nil
}
