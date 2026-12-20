package codec

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/trae/locales"
)

const (
	AuthCodeExchangePath       = "/trae/api/v3/oauth/ExchangeToken"
	traeByteCryptoBlockSize    = 16
	traeByteCryptoHeaderLen    = 6
	traeByteCryptoSHA512Len    = 64
	traeByteCryptoRandomKeyLen = 32
)

type DeviceKeyPair struct {
	PrivateKeyPEM string `json:"privateKeyPEM"`
	PublicKeyPEM  string `json:"publicKeyPEM"`
}

var (
	traeByteCryptoPrefixAES        = [traeByteCryptoHeaderLen]byte{116, 99, 5, 16, 0, 0}
	traeByteCryptoPrefixAESPrivate = [traeByteCryptoHeaderLen]byte{18, 57, 32, 32, 2, 3}

	traeByteCryptoAESPrivateA = [traeByteCryptoSHA512Len]byte{
		191, 192, 216, 250, 122, 246, 220, 97, 31, 254, 98, 27, 8, 72, 71, 176,
		135, 99, 96, 18, 127, 101, 203, 104, 211, 102, 191, 125, 37, 72, 150, 156,
		51, 229, 121, 35, 17, 153, 141, 177, 110, 131, 150, 128, 172, 255, 254, 6,
		18, 140, 55, 62, 236, 249, 135, 64, 135, 12, 117, 4, 89, 149, 168, 209,
	}
	traeByteCryptoAESPrivateB = [traeByteCryptoSHA512Len]byte{
		246, 204, 26, 232, 232, 70, 129, 109, 223, 146, 169, 242, 23, 241, 105, 145,
		50, 196, 165, 42, 254, 120, 3, 54, 244, 207, 209, 85, 53, 6, 138, 106,
		175, 148, 31, 204, 186, 186, 165, 182, 87, 142, 49, 10, 39, 110, 26, 154,
		86, 56, 173, 125, 18, 64, 198, 225, 99, 99, 83, 82, 191, 134, 76, 170,
	}
	traeByteCryptoAESA = [traeByteCryptoSHA512Len]byte{
		82, 9, 106, 213, 48, 54, 165, 56, 191, 64, 163, 158, 129, 243, 215, 251,
		124, 227, 57, 130, 155, 47, 255, 135, 52, 142, 67, 68, 196, 222, 233, 203,
		84, 123, 148, 50, 166, 194, 35, 61, 238, 76, 149, 11, 66, 250, 195, 78,
		8, 46, 161, 102, 40, 217, 36, 178, 118, 91, 162, 73, 109, 139, 209, 37,
	}
	traeByteCryptoAESB = [traeByteCryptoSHA512Len]byte{
		31, 221, 168, 51, 136, 7, 199, 49, 177, 18, 16, 89, 39, 128, 236, 95,
		96, 81, 127, 169, 25, 181, 74, 13, 45, 229, 122, 159, 147, 201, 156, 239,
		160, 224, 59, 77, 174, 42, 245, 176, 200, 235, 187, 60, 131, 83, 153, 97,
		23, 43, 4, 126, 186, 119, 214, 38, 225, 105, 20, 99, 85, 33, 12, 125,
	}
)

type traeByteCryptoVersion int

const (
	traeByteCryptoUnknown traeByteCryptoVersion = iota
	traeByteCryptoAES
	traeByteCryptoAESPrivate
)

func traeByteCryptoDeriveKeyIV(keyMaterial []byte, ver traeByteCryptoVersion) ([16]byte, [16]byte, bool) {
	var key, iv [16]byte
	if len(keyMaterial) != traeByteCryptoRandomKeyLen {
		return key, iv, false
	}
	keyHash := sha512.Sum512(keyMaterial)
	var salt [traeByteCryptoSHA512Len]byte
	if ver == traeByteCryptoAESPrivate {
		for i := range salt {
			salt[i] = traeByteCryptoAESPrivateA[i] ^ traeByteCryptoAESPrivateB[i]
		}
	} else {
		for i := range salt {
			salt[i] = traeByteCryptoAESA[i] ^ traeByteCryptoAESB[i]
		}
	}
	var merged [traeByteCryptoSHA512Len * 2]byte
	copy(merged[:traeByteCryptoSHA512Len], keyHash[:])
	copy(merged[traeByteCryptoSHA512Len:], salt[:])
	digest := sha512.Sum512(merged[:])
	copy(key[:], digest[:16])
	copy(iv[:], digest[16:32])
	return key, iv, true
}

func EncryptV1(plaintext []byte) ([]byte, error) {
	randomKey := make([]byte, traeByteCryptoRandomKeyLen)
	if _, err := rand.Read(randomKey); err != nil {
		return nil, err
	}
	aesKey, iv, ok := traeByteCryptoDeriveKeyIV(randomKey, traeByteCryptoAES)
	if !ok {
		return nil, errors.New(i18n.T("trae.deriveByteCryptoFailed"))
	}
	digest := sha512.Sum512(plaintext)
	payload := make([]byte, traeByteCryptoSHA512Len+len(plaintext))
	copy(payload[:traeByteCryptoSHA512Len], digest[:])
	copy(payload[traeByteCryptoSHA512Len:], plaintext)
	padded := hostenv.PKCS7Pad(payload, traeByteCryptoBlockSize)
	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return nil, err
	}
	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv[:]).CryptBlocks(ciphertext, padded)
	out := make([]byte, 0, traeByteCryptoHeaderLen+traeByteCryptoRandomKeyLen+len(ciphertext))
	out = append(out, traeByteCryptoPrefixAES[:]...)
	out = append(out, randomKey...)
	out = append(out, ciphertext...)
	return out, nil
}

func Decrypt(raw []byte) ([]byte, bool) {
	if len(raw) <= traeByteCryptoHeaderLen+traeByteCryptoRandomKeyLen {
		return nil, false
	}
	var ver traeByteCryptoVersion
	switch {
	case bytes.Equal(raw[:traeByteCryptoHeaderLen], traeByteCryptoPrefixAES[:]):
		ver = traeByteCryptoAES
	case bytes.Equal(raw[:traeByteCryptoHeaderLen], traeByteCryptoPrefixAESPrivate[:]):
		ver = traeByteCryptoAESPrivate
	default:
		return nil, false
	}
	keyMaterial := raw[traeByteCryptoHeaderLen : traeByteCryptoHeaderLen+traeByteCryptoRandomKeyLen]
	ciphertext := raw[traeByteCryptoHeaderLen+traeByteCryptoRandomKeyLen:]
	if len(ciphertext) == 0 || len(ciphertext)%traeByteCryptoBlockSize != 0 {
		return nil, false
	}
	aesKey, iv, ok := traeByteCryptoDeriveKeyIV(keyMaterial, ver)
	if !ok {
		return nil, false
	}
	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return nil, false
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv[:]).CryptBlocks(plain, ciphertext)
	unpadded, ok := hostenv.PKCS7Unpad(plain, traeByteCryptoBlockSize)
	if !ok || len(unpadded) < traeByteCryptoSHA512Len {
		return nil, false
	}
	body := unpadded[traeByteCryptoSHA512Len:]
	digest := sha512.Sum512(body)
	if !bytes.Equal(digest[:], unpadded[:traeByteCryptoSHA512Len]) {
		return nil, false
	}
	out := make([]byte, len(body))
	copy(out, body)
	return out, true
}

func ParseStorageObject(val any) map[string]any {
	if m, ok := val.(map[string]any); ok {
		return m
	}
	s, ok := val.(string)
	if !ok {
		return nil
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(trimmed), &m) == nil && m != nil {
		return m
	}
	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil
	}
	dec, ok := Decrypt(raw)
	if !ok {
		return nil
	}
	if json.Unmarshal(dec, &m) == nil && m != nil {
		return m
	}
	return nil
}

func EncodeCipherJSON(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	enc, err := EncryptV1(raw)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(enc), nil
}

func DecodeUserTagMap(raw string) map[string]string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	parseMap := func(data []byte) map[string]string {
		var obj map[string]any
		if json.Unmarshal(data, &obj) != nil || len(obj) == 0 {
			return nil
		}
		out := make(map[string]string, len(obj))
		for k, v := range obj {
			if uid, tag := strings.TrimSpace(k), strings.TrimSpace(fmt.Sprint(v)); uid != "" && tag != "" {
				if _, ok := v.(string); ok {
					out[uid] = strings.ToLower(tag)
				}
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	if m := parseMap([]byte(trimmed)); m != nil {
		return m
	}
	if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil {
		if dec, ok := Decrypt(decoded); ok {
			return parseMap(dec)
		}
	}
	return nil
}

func GenerateDeviceKeyPair() (DeviceKeyPair, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return DeviceKeyPair{}, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return DeviceKeyPair{}, err
	}
	spki, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return DeviceKeyPair{}, err
	}
	return DeviceKeyPair{
		PrivateKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})),
		PublicKeyPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: spki})),
	}, nil
}

func SignDeviceProof(refreshToken, privateKeyPEM, clientID string) (map[string]any, error) {
	block, _ := pem.Decode([]byte(privateKeyPEM))
	if block == nil {
		return nil, errors.New(i18n.T("trae.parseDevicePrivPEMFailed"))
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		ecKey, ecErr := x509.ParseECPrivateKey(block.Bytes)
		if ecErr != nil {
			return nil, ecErr
		}
		parsed = ecKey
	}
	priv, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New(i18n.T("trae.devicePrivNotECDSA"))
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return nil, err
	}
	nonce := hex.EncodeToString(nonceBytes)
	ts := time.Now().Unix()
	msg := strings.Join([]string{"POST", AuthCodeExchangePath, clientID, refreshToken, strconv.FormatInt(ts, 10), nonce}, "\n")
	digest := sha256.Sum256([]byte(msg))
	sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		return nil, err
	}
	return map[string]any{"Signature": base64.StdEncoding.EncodeToString(sig), "Timestamp": ts, "Nonce": nonce}, nil
}
