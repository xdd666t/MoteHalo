package pkgbuild

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"

	_ "motehalo/backend/internal/cli/release/locales"
	"motehalo/backend/internal/core/i18n"
)

// EncodeICNSFromPNG 将 PNG 字节编码为标准 macOS .icns 容器（ic08 256px + ic09 512px PNG chunk，零外部依赖）。
func EncodeICNSFromPNG(pngData []byte) ([]byte, error) {
	src, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("cliRelease.pkgbuild.decodePngFailed"), err)
	}
	type icnsSlot struct {
		tag  [4]byte
		size int
	}
	slots := []icnsSlot{
		{tag: [4]byte{'i', 'c', '0', '8'}, size: 256},
		{tag: [4]byte{'i', 'c', '0', '9'}, size: 512},
	}

	var body bytes.Buffer
	for _, slot := range slots {
		dst := image.NewNRGBA(image.Rect(0, 0, slot.size, slot.size))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
		var chunkBuf bytes.Buffer
		if err := png.Encode(&chunkBuf, dst); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("cliRelease.pkgbuild.encodePngChunkFailed", slot.size, slot.size), err)
		}
		chunkBytes := chunkBuf.Bytes()
		body.Write(slot.tag[:])
		_ = binary.Write(&body, binary.BigEndian, uint32(8+len(chunkBytes)))
		body.Write(chunkBytes)
	}

	var out bytes.Buffer
	out.Write([]byte{'i', 'c', 'n', 's'})
	_ = binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// WriteICNSFromPNGFile 读取 PNG 文件并在目标路径写入合法 macOS .icns 图标文件。
func WriteICNSFromPNGFile(pngPath, icnsPath string) error {
	raw, err := os.ReadFile(pngPath)
	if err != nil {
		return err
	}
	icnsBytes, err := EncodeICNSFromPNG(raw)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(icnsPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(icnsPath, icnsBytes, 0o644)
}
