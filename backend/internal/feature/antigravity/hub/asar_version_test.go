package hub

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func buildTestASAR(t *testing.T, pkgJSON string) string {
	t.Helper()
	pkgBytes := []byte(pkgJSON)
	headerObj := map[string]any{
		"files": map[string]any{
			"package.json": map[string]any{
				"size":   len(pkgBytes),
				"offset": strconv.Itoa(0),
			},
		},
	}
	headerJSON, err := json.Marshal(headerObj)
	if err != nil {
		t.Fatal(err)
	}
	padded := append([]byte(nil), headerJSON...)
	for len(padded)%4 != 0 {
		padded = append(padded, 0)
	}
	headerPayloadSize := uint32(len(padded) + 4)
	headerSize := headerPayloadSize + 4

	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(4))
	_ = binary.Write(&buf, binary.LittleEndian, headerSize)
	_ = binary.Write(&buf, binary.LittleEndian, headerPayloadSize)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(headerJSON)))
	buf.Write(padded)
	buf.Write(pkgBytes)

	outPath := filepath.Join(t.TempDir(), "app.asar")
	if err := os.WriteFile(outPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return outPath
}

func TestReadDesktopVersionFromASAR(t *testing.T) {
	asar := buildTestASAR(t, `{"productName":"Antigravity","version":"1.24.3"}`)
	ver, ok := ReadDesktopVersionFromASAR(asar)
	if !ok || ver != "1.24.3" {
		t.Fatalf("expected version 1.24.3, got (%q, %v)", ver, ok)
	}

	other := buildTestASAR(t, `{"productName":"OtherApp","version":"9.9.9"}`)
	if v, ok := ReadDesktopVersionFromASAR(other); ok {
		t.Fatalf("expected non-Antigravity ASAR to be rejected, got %q", v)
	}
}
