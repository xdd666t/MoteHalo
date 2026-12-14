package workbuddy

import (
	"context"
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
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/core/platform"
	"mote/backend/internal/core/process"
)

const (
	wbKeyTimeout         = 5 * time.Second
	wbKeyTTL             = 60 * time.Second
	wbKeyRetryCooldown   = 5 * time.Second
	wbBindingMissingExit = 3
	wbLegacySecretKey    = `secret://{"extensionId":"tencent-cloud.coding-copilot","key":"planning-genie.new.accessTokencn"}`
	wbKeyMismatchMsg     = "WorkBuddy 官方加密密钥已变化，正在重新准备，请稍后重试"
	wbCryptoInvalidMsg   = "WorkBuddy 官方加密字段校验失败，已停止覆盖，请更新或重新登录官方客户端后重试"
	wbCryptoUnsupMsg     = "WorkBuddy 官方加密格式不受支持，已停止覆盖"
)

const wbOfficialKeyScript = `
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

type wbOfficialKey struct {
	bytes [32]byte
	id    string
}

type wbKeyState struct {
	key        *wbOfficialKey
	loadedAt   time.Time
	failedAt   time.Time
	lastErrMsg string
}

type wbEnvelope struct {
	Suite      uint32 `json:"suite"`
	KeyID      string `json:"keyId"`
	Nonce      string `json:"nonce"`
	AuthTag    string `json:"authTag"`
	Ciphertext string `json:"ciphertext"`
}

func newWBOfficialKey(raw [32]byte) *wbOfficialKey {
	sum := sha256.Sum256(raw[:])
	return &wbOfficialKey{bytes: raw, id: hex.EncodeToString(sum[:])[:16]}
}

func (k *wbOfficialKey) aad() []byte {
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

func decodeStrictBase64(encoded string) ([]byte, error) {
	if len(encoded) > 16*1024*1024 {
		return nil, errors.New(wbCryptoInvalidMsg)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != encoded {
		return nil, errors.New(wbCryptoInvalidMsg)
	}
	return raw, nil
}

func (k *wbOfficialKey) open(wrapper any) (string, error) {
	obj, ok := wrapper.(map[string]any)
	if !ok {
		return "", errors.New(wbCryptoInvalidMsg)
	}
	ver, hasVer := obj["$wbEncrypted"]
	if len(obj) != 2 || !hasVer || !isJSONIntOne(ver) {
		return "", errors.New(wbCryptoUnsupMsg)
	}
	envStr, _ := obj["envelope"].(string)
	if envStr == "" {
		return "", errors.New(wbCryptoInvalidMsg)
	}
	envBytes, err := decodeStrictBase64(envStr)
	if err != nil {
		return "", err
	}
	var env wbEnvelope
	dec := json.NewDecoder(strings.NewReader(string(envBytes)))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&env); err != nil {
		return "", errors.New(wbCryptoInvalidMsg)
	}
	if env.Suite != 1 {
		return "", errors.New(wbCryptoUnsupMsg)
	}
	if env.KeyID != k.id {
		return "", errors.New(wbKeyMismatchMsg)
	}
	nonce, err := decodeStrictBase64(env.Nonce)
	if err != nil || len(nonce) != 12 {
		return "", errors.New(wbCryptoInvalidMsg)
	}
	tag, err := decodeStrictBase64(env.AuthTag)
	if err != nil || len(tag) != 16 {
		return "", errors.New(wbCryptoInvalidMsg)
	}
	ct, err := decodeStrictBase64(env.Ciphertext)
	if err != nil {
		return "", errors.New(wbCryptoInvalidMsg)
	}
	block, err := aes.NewCipher(k.bytes[:])
	if err != nil {
		return "", errors.New(wbCryptoInvalidMsg)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", errors.New(wbCryptoInvalidMsg)
	}
	plain, err := gcm.Open(nil, nonce, append(ct, tag...), k.aad())
	if err != nil {
		return "", errors.New(wbCryptoInvalidMsg)
	}
	return string(plain), nil
}

func (k *wbOfficialKey) seal(plaintext string) (map[string]any, error) {
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, errors.New(wbCryptoInvalidMsg)
	}
	block, err := aes.NewCipher(k.bytes[:])
	if err != nil {
		return nil, errors.New(wbCryptoInvalidMsg)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New(wbCryptoInvalidMsg)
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
		return nil, errors.New(wbCryptoInvalidMsg)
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

func containsWBEncryptedWrapper(v any) bool {
	switch val := v.(type) {
	case map[string]any:
		if _, ok := val["$wbEncrypted"]; ok {
			return true
		}
		for _, child := range val {
			if containsWBEncryptedWrapper(child) {
				return true
			}
		}
	case []any:
		for _, item := range val {
			if containsWBEncryptedWrapper(item) {
				return true
			}
		}
	}
	return false
}

func decodeWBField(obj map[string]any, field string, key *wbOfficialKey) error {
	raw, exists := obj[field]
	if !exists {
		return nil
	}
	if m, ok := raw.(map[string]any); ok {
		if _, enc := m["$wbEncrypted"]; enc {
			plain, err := key.open(m)
			if err != nil {
				return err
			}
			obj[field] = plain
		}
	}
	return nil
}

func decodeWBSessionWithKey(root map[string]any, key *wbOfficialKey) error {
	if auth, ok := root["auth"].(map[string]any); ok {
		for _, f := range []string{"accessToken", "refreshToken"} {
			if err := decodeWBField(auth, f, key); err != nil {
				return err
			}
		}
	}
	if acc, ok := root["account"].(map[string]any); ok {
		for _, f := range []string{"phoneNumber", "departmentFullName", "nickname"} {
			if err := decodeWBField(acc, f, key); err != nil {
				return err
			}
		}
	}
	for _, arrKey := range []string{"accounts", "allAccounts"} {
		if items, ok := root[arrKey].([]any); ok {
			for _, it := range items {
				if acc, ok := it.(map[string]any); ok {
					for _, f := range []string{"phoneNumber", "departmentFullName", "nickname"} {
						if err := decodeWBField(acc, f, key); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	if containsWBEncryptedWrapper(root) {
		return errors.New(wbCryptoUnsupMsg)
	}
	return nil
}

func encodeWBField(obj map[string]any, field string, key *wbOfficialKey) error {
	raw, exists := obj[field]
	if !exists || raw == nil {
		return nil
	}
	plain, ok := raw.(string)
	if !ok {
		return errors.New(wbCryptoInvalidMsg)
	}
	wrapped, err := key.seal(plain)
	if err != nil {
		return err
	}
	obj[field] = wrapped
	return nil
}

func encodeWBSessionWithKey(root map[string]any, key *wbOfficialKey) (map[string]any, error) {
	if containsWBEncryptedWrapper(root) {
		return nil, errors.New(wbCryptoInvalidMsg)
	}
	cloned := hostenv.DeepCloneJSONMap(root)
	if auth, ok := cloned["auth"].(map[string]any); ok {
		for _, f := range []string{"accessToken", "refreshToken"} {
			if err := encodeWBField(auth, f, key); err != nil {
				return nil, err
			}
		}
	}
	if acc, ok := cloned["account"].(map[string]any); ok {
		for _, f := range []string{"phoneNumber", "departmentFullName", "nickname"} {
			if err := encodeWBField(acc, f, key); err != nil {
				return nil, err
			}
		}
	}
	for _, arrKey := range []string{"accounts", "allAccounts"} {
		if items, ok := cloned[arrKey].([]any); ok {
			for _, it := range items {
				if acc, ok := it.(map[string]any); ok {
					for _, f := range []string{"phoneNumber", "departmentFullName", "nickname"} {
						if err := encodeWBField(acc, f, key); err != nil {
							return nil, err
						}
					}
				}
			}
		}
	}
	return cloned, nil
}

func officialWorkBuddyNodeExecutableFor(path, partition string) string {
	launcher := strings.TrimSpace(path)
	if launcher == "" {
		return ""
	}
	spec := specForPartition(partition)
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
		rawParts := strings.Split(e.Name(), ".")
		nums := make([]int, 0, len(rawParts))
		valid := len(rawParts) > 0
		for _, seg := range rawParts {
			n, convErr := strconv.Atoi(seg)
			if convErr != nil {
				valid = false
				break
			}
			nums = append(nums, n)
		}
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

func (p *Plugin) keyCachePtr(partition string) *wbKeyState {
	if NormalizePartition(partition) == PartitionGlobal {
		return &p.wbGlobalKeyCache
	}
	return &p.wbKeyCache
}

func (p *Plugin) cachedOfficialKey(partition string) *wbOfficialKey {
	p.wbKeyMu.Lock()
	defer p.wbKeyMu.Unlock()
	if p.WBKeyOverride != nil {
		return p.WBKeyOverride
	}
	return p.keyCachePtr(partition).key
}

func (p *Plugin) getOfficialKeyFor(ctx context.Context, partition string) (*wbOfficialKey, error) {
	p.wbKeyMu.Lock()
	defer p.wbKeyMu.Unlock()
	if p.WBKeyOverride != nil {
		return p.WBKeyOverride, nil
	}
	cache := p.keyCachePtr(partition)
	if cache.key != nil && time.Since(cache.loadedAt) < wbKeyTTL {
		return cache.key, nil
	}
	if cache.lastErrMsg != "" && time.Since(cache.failedAt) < wbKeyRetryCooldown {
		return nil, errors.New(cache.lastErrMsg)
	}
	var customPaths map[string]string
	if p.svc.Store != nil {
		customPaths = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	spec := specForPartition(partition)
	exe := p.resolveExecutableForPartition(customPaths, partition).ExePath
	if exe == "" {
		msg := fmt.Sprintf("未找到本机 %s 可执行程序，请在设置中指定 %s 路径以解密 5.6+ 登录态", spec.DisplayName, spec.ExeNames[0])
		cache.failedAt, cache.lastErrMsg = time.Now(), msg
		return nil, errors.New(msg)
	}
	nodeExe := officialWorkBuddyNodeExecutableFor(exe, partition)
	runCtx, cancel := context.WithTimeout(ctx, wbKeyTimeout)
	defer cancel()
	stdout, exitCode, err := process.RunCaptureWithEnv(runCtx, nodeExe, []string{"-e", wbOfficialKeyScript}, []string{"ELECTRON_RUN_AS_NODE=1"}, []string{"NODE_OPTIONS"}, 128)
	defer func() {
		for i := range stdout {
			stdout[i] = 0
		}
	}()
	if exitCode == wbBindingMissingExit {
		msg := "当前 WorkBuddy 客户端版本不支持后台读取加密密钥，请升级至 5.12.0 或以上版本"
		cache.failedAt, cache.lastErrMsg = time.Now(), msg
		return nil, errors.New(msg)
	}
	if err != nil {
		msg := fmt.Sprintf("读取 %s 官方加密密钥失败 (%s): %v", spec.DisplayName, nodeExe, err)
		cache.failedAt, cache.lastErrMsg = time.Now(), msg
		return nil, errors.New(msg)
	}
	encoded := strings.TrimSpace(string(stdout))
	decoded, decErr := decodeStrictBase64(encoded)
	if len(encoded) != 44 || decErr != nil || len(decoded) != 32 {
		cache.failedAt, cache.lastErrMsg = time.Now(), wbCryptoInvalidMsg
		return nil, errors.New(wbCryptoInvalidMsg)
	}
	var raw [32]byte
	copy(raw[:], decoded)
	for i := range decoded {
		decoded[i] = 0
	}
	key := newWBOfficialKey(raw)
	*cache = wbKeyState{key: key, loadedAt: time.Now()}
	return key, nil
}

func (p *Plugin) invalidateOfficialKey(partition string) {
	p.wbKeyMu.Lock()
	cache := p.keyCachePtr(partition)
	if cache.key != nil {
		for i := range cache.key.bytes {
			cache.key.bytes[i] = 0
		}
	}
	cache.key, cache.loadedAt = nil, time.Time{}
	p.wbKeyMu.Unlock()
}

func readLegacyStateDB(appDataDir string) (string, error) {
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
	if err = db.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, wbLegacySecretKey).Scan(&rawVal); err != nil {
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
