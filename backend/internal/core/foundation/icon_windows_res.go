package foundation

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"motehalo/backend/internal/core/i18n"
)

// DefaultWindowsIconSizes 定义 Windows 桌面端标准多分辨率图标尺寸列表。
var DefaultWindowsIconSizes = []int{16, 24, 32, 48, 64, 128, 256}

// EncodeAppIconFrame 生成单个尺寸的 Windows 图标帧（<256 使用 32-bit BGRA DIB 以兼容全部 Win32/GDI API，>=256 使用 PNG）。
func EncodeAppIconFrame(size int) ([]byte, error) {
	img := RenderAppIconImage(size)
	if size >= 256 {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	return encodeDIBIconFrame(img), nil
}

func encodeDIBIconFrame(img *image.NRGBA) []byte {
	sz := img.Bounds().Dx()
	andStride := ((sz + 31) / 32) * 4
	xorSize := sz * sz * 4
	andSize := andStride * sz

	var out bytes.Buffer
	out.Grow(40 + xorSize + andSize)
	le := binary.LittleEndian

	// BITMAPINFOHEADER (40 bytes)
	_ = binary.Write(&out, le, uint32(40))              // biSize
	_ = binary.Write(&out, le, int32(sz))               // biWidth
	_ = binary.Write(&out, le, int32(sz*2))             // biHeight (XOR + AND)
	_ = binary.Write(&out, le, uint16(1))               // biPlanes
	_ = binary.Write(&out, le, uint16(32))              // biBitCount
	_ = binary.Write(&out, le, uint32(0))               // biCompression (BI_RGB)
	_ = binary.Write(&out, le, uint32(xorSize+andSize)) // biSizeImage
	_ = binary.Write(&out, le, [4]int32{0, 0, 0, 0})    // Meters & Clr

	// Bottom-up 32-bit BGRA XOR bitmap
	for y := sz - 1; y >= 0; y-- {
		for x := 0; x < sz; x++ {
			c := img.NRGBAAt(x, y)
			out.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}

	// Bottom-up 1-bit AND mask (bit=1 表示全透明像素)
	rowMask := make([]byte, andStride)
	for y := sz - 1; y >= 0; y-- {
		clear(rowMask)
		for x := 0; x < sz; x++ {
			if img.NRGBAAt(x, y).A == 0 {
				rowMask[x/8] |= 1 << (7 - uint(x%8))
			}
		}
		out.Write(rowMask)
	}
	return out.Bytes()
}

// EncodeAppIconICO 编码包含多分辨率的 Windows .ico 字节流。
func EncodeAppIconICO(sizes []int) ([]byte, error) {
	if len(sizes) == 0 {
		sizes = DefaultWindowsIconSizes
	}
	payloads := make([][]byte, 0, len(sizes))
	for _, sz := range sizes {
		frame, err := EncodeAppIconFrame(sz)
		if err != nil {
			return nil, err
		}
		payloads = append(payloads, frame)
	}

	var out bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&out, le, [3]uint16{0, 1, uint16(len(sizes))})

	offset := uint32(6 + 16*len(sizes))
	for i, sz := range sizes {
		dim := uint8(sz)
		if sz >= 256 {
			dim = 0
		}
		dataLen := uint32(len(payloads[i]))
		out.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&out, le, [2]uint16{1, 32})
		_ = binary.Write(&out, le, [2]uint32{dataLen, offset})
		offset += dataLen
	}
	for _, p := range payloads {
		out.Write(p)
	}
	return out.Bytes(), nil
}

// BuildWindowsResourceSyso 生成供 Go 链接器自动嵌入可执行文件的 COFF (.syso) 资源对象（含 RT_GROUP_ICON ID=1、RT_ICON、RT_VERSION 与 RT_MANIFEST）。
func BuildWindowsResourceSyso(version string, goarch string) ([]byte, error) {
	arch, ok := map[string]struct{ machine, relocation uint16 }{
		"amd64": {0x8664, 0x0003}, // IMAGE_REL_AMD64_ADDR32NB
		"arm64": {0xAA64, 0x0002}, // IMAGE_REL_ARM64_ADDR32NB
		"386":   {0x014C, 0x0007}, // IMAGE_REL_I386_DIR32NB
	}[goarch]
	if !ok {
		return nil, fmt.Errorf("%s", i18n.T("core.foundation.unsupportedWinResArch", goarch))
	}

	const (
		rtIcon      = uint16(3)
		rtGroupIcon = uint16(14)
		rtVersion   = uint16(16)
		rtManifest  = uint16(24)
		langZhCN    = uint16(0x0804)
	)
	iconMap, groupBytes, err := buildWindowsIconResources(DefaultWindowsIconSizes)
	if err != nil {
		return nil, err
	}
	res := map[uint16]map[uint16][]byte{
		rtIcon:      iconMap,
		rtGroupIcon: {1: groupBytes},
		rtVersion:   {1: buildWindowsVersionInfo(version, langZhCN)},
		rtManifest:  {1: []byte(buildWindowsManifest(version))},
	}
	raw, relocs := encodeRsrcSection(res, langZhCN)
	return assembleCOFFResourceObject(arch.machine, arch.relocation, raw, relocs), nil
}

func buildWindowsIconResources(sizes []int) (map[uint16][]byte, []byte, error) {
	iconMap := make(map[uint16][]byte, len(sizes))
	var group bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&group, le, [3]uint16{0, 1, uint16(len(sizes))})
	for i, sz := range sizes {
		frame, err := EncodeAppIconFrame(sz)
		if err != nil {
			return nil, nil, err
		}
		id := uint16(i + 1)
		iconMap[id] = frame
		dim := byte(sz)
		if sz >= 256 {
			dim = 0
		}
		group.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&group, le, [2]uint16{1, 32})
		_ = binary.Write(&group, le, uint32(len(frame)))
		_ = binary.Write(&group, le, id)
	}
	return iconMap, group.Bytes(), nil
}

func encodeRsrcSection(res map[uint16]map[uint16][]byte, langID uint16) ([]byte, []uint32) {
	le := binary.LittleEndian
	types := sortedUint16Keys(res)
	dirSize := func(n int) int { return 16 + 8*n }
	size := dirSize(len(types))
	count := 0
	for _, t := range types {
		size += dirSize(len(res[t])) + len(res[t])*dirSize(1)
		count += len(res[t])
	}
	entriesAt := size
	dataAt := entriesAt + 16*count

	raw := make([]byte, dataAt)
	setDirCount := func(at, n int) { le.PutUint16(raw[at+14:], uint16(n)) }
	var relocs []uint32
	var data bytes.Buffer
	setDirCount(0, len(types))
	next := dirSize(len(types))
	entry := entriesAt

	for i, t := range types {
		le.PutUint32(raw[16+8*i:], uint32(t))
		le.PutUint32(raw[16+8*i+4:], uint32(next)|0x80000000)
		ids := sortedUint16Keys(res[t])
		idDir := next
		setDirCount(idDir, len(ids))
		next += dirSize(len(ids))
		for j, id := range ids {
			le.PutUint32(raw[idDir+16+8*j:], uint32(id))
			le.PutUint32(raw[idDir+16+8*j+4:], uint32(next)|0x80000000)
			setDirCount(next, 1)
			le.PutUint32(raw[next+16:], uint32(langID))
			le.PutUint32(raw[next+20:], uint32(entry))
			next += dirSize(1)
			for data.Len()%8 != 0 {
				data.WriteByte(0)
			}
			payload := res[t][id]
			le.PutUint32(raw[entry:], uint32(dataAt+data.Len()))
			le.PutUint32(raw[entry+4:], uint32(len(payload)))
			relocs = append(relocs, uint32(entry))
			entry += 16
			data.Write(payload)
		}
	}
	raw = append(raw, data.Bytes()...)
	for len(raw)%4 != 0 {
		raw = append(raw, 0)
	}
	return raw, relocs
}

func assembleCOFFResourceObject(machine, relocation uint16, raw []byte, relocs []uint32) []byte {
	var out bytes.Buffer
	le := binary.LittleEndian
	const headerSize, sectionHeaderSize = 20, 40
	rawAt := headerSize + sectionHeaderSize
	relocAt := rawAt + len(raw)
	symbolsAt := relocAt + 10*len(relocs)
	_ = binary.Write(&out, le, struct {
		Machine, Sections                   uint16
		Time, Symbols, SymbolCount          uint32
		OptionalHeaderSize, Characteristics uint16
	}{machine, 1, 0, uint32(symbolsAt), 1, 0, 0})
	_ = binary.Write(&out, le, struct {
		Name                                        [8]byte
		VirtualSize, VirtualAddress, RawSize, RawAt uint32
		RelocAt, LineNumbersAt                      uint32
		Relocs, LineNumbers                         uint16
		Characteristics                             uint32
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 0, uint32(len(raw)), uint32(rawAt), uint32(relocAt), 0, uint16(len(relocs)), 0, 0x40000040})
	out.Write(raw)
	for _, r := range relocs {
		_ = binary.Write(&out, le, r)
		_ = binary.Write(&out, le, uint32(0))
		_ = binary.Write(&out, le, relocation)
	}
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&out, le, uint32(0))
	_ = binary.Write(&out, le, uint16(1))
	_ = binary.Write(&out, le, uint16(0))
	out.Write([]byte{3, 0})
	_ = binary.Write(&out, le, uint32(4))
	return out.Bytes()
}

func sortedUint16Keys[V any](m map[uint16]V) []uint16 {
	keys := make([]uint16, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func parseWindowsVersionQuad(v string) [4]uint16 {
	var out [4]uint16
	cleaned := strings.TrimPrefix(strings.TrimSpace(v), "v")
	cleaned, _, _ = strings.Cut(cleaned, "-")
	for i, part := range strings.SplitN(cleaned, ".", 4) {
		n, _ := strconv.Atoi(part)
		out[i] = uint16(n)
	}
	return out
}

func buildWindowsManifest(version string) string {
	v := parseWindowsVersionQuad(version)
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="io.github.xdd666t.motehalo" version="%d.%d.%d.%d" processorArchitecture="*"/>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
      <activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
    </windowsSettings>
  </application>
</assembly>
`, v[0], v[1], v[2], v[3])
}

type winVerNode struct {
	key      string
	text     bool
	value    []byte
	valueLen int
	children []winVerNode
}

func (n winVerNode) encode() []byte {
	b := make([]byte, 6)
	for _, u := range utf16.Encode([]rune(n.key + "\x00")) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	pad := func() {
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}
	pad()
	b = append(b, n.value...)
	for _, child := range n.children {
		pad()
		b = append(b, child.encode()...)
	}
	binary.LittleEndian.PutUint16(b[0:], uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], uint16(n.valueLen))
	if n.text {
		binary.LittleEndian.PutUint16(b[4:], 1)
	}
	return b
}

func buildWindowsVersionInfo(version string, langID uint16) []byte {
	if strings.TrimSpace(version) == "" {
		version = defaultVersion
	}
	v := parseWindowsVersionQuad(version)
	fixed := make([]byte, 52)
	le := binary.LittleEndian
	le.PutUint32(fixed[0:], 0xFEEF04BD)
	le.PutUint32(fixed[4:], 0x00010000)
	le.PutUint32(fixed[8:], uint32(v[0])<<16|uint32(v[1]))
	le.PutUint32(fixed[12:], uint32(v[2])<<16|uint32(v[3]))
	copy(fixed[16:24], fixed[8:16])
	le.PutUint32(fixed[24:], 0x3F)
	le.PutUint32(fixed[32:], 0x00040004)
	le.PutUint32(fixed[36:], 1)

	var table []winVerNode
	for _, kv := range [][2]string{
		{"CompanyName", "MoteHalo"},
		{"FileDescription", "MoteHalo"},
		{"FileVersion", version},
		{"InternalName", "MoteHalo.exe"},
		{"LegalCopyright", "Copyright (c) 2026 xdd666t. MIT License."},
		{"OriginalFilename", "MoteHalo.exe"},
		{"ProductName", "MoteHalo"},
		{"ProductVersion", version},
		{"MyGoIdentifier", "io.github.xdd666t.motehalo"},
	} {
		text := utf16.Encode([]rune(kv[1] + "\x00"))
		val := make([]byte, 2*len(text))
		for i, u := range text {
			le.PutUint16(val[2*i:], u)
		}
		table = append(table, winVerNode{key: kv[0], text: true, value: val, valueLen: len(text)})
	}
	translation := []byte{byte(langID), byte(langID >> 8), 0xB0, 0x04}
	root := winVerNode{
		key:      "VS_VERSION_INFO",
		value:    fixed,
		valueLen: len(fixed),
		children: []winVerNode{
			{
				key:  "StringFileInfo",
				text: true,
				children: []winVerNode{
					{key: fmt.Sprintf("%04x%04x", langID, 1200), text: true, children: table},
				},
			},
			{
				key:  "VarFileInfo",
				text: true,
				children: []winVerNode{
					{key: "Translation", value: translation, valueLen: len(translation)},
				},
			},
		},
	}
	return root.encode()
}
