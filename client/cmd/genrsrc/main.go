package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"unicode/utf16"
)

// 本工具以纯 Go 零外部依赖生成：
// 1. client/assets/app.png (64x64 托盘与窗口高清品牌图标)
// 2. client/assets/app.ico (16/32/48/64/128/256 多图层 PNG-in-ICO)
// 3. client/cmd/pcmanager-agent/rsrc_windows_amd64.syso 与 rsrc_windows_arm64.syso
//    内含 RT_ICON、RT_GROUP_ICON、PerMonitorV2 RT_MANIFEST 与 VS_VERSION_INFO RT_VERSION。

var iconSizes = []int{16, 32, 48, 64, 128, 256}

func main() {
	baseDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	assetsDir := filepath.Join(baseDir, "assets")
	cmdDir := filepath.Join(baseDir, "cmd", "pcmanager-agent")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		panic(err)
	}
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		panic(err)
	}

	pngLayers := make([][]byte, len(iconSizes))
	var appPNG64 []byte
	for i, sz := range iconSizes {
		data := renderBrandIconPNG(sz)
		pngLayers[i] = data
		if sz == 64 {
			appPNG64 = data
		}
	}

	icoBytes := buildICO(iconSizes, pngLayers)
	if err := os.WriteFile(filepath.Join(assetsDir, "app.png"), appPNG64, 0o644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "app.ico"), icoBytes, 0o644); err != nil {
		panic(err)
	}

	groupIcon := buildGroupIconDir(iconSizes, pngLayers)
	manifestXML := buildManifestXML()
	versionInfo := buildVersionInfo()

	entries := make([]rsrcEntry, 0, len(pngLayers)+3)
	for i, data := range pngLayers {
		entries = append(entries, rsrcEntry{
			typeID: 3, // RT_ICON
			nameID: uint32(i + 1),
			langID: 0x0409,
			data:   data,
		})
	}
	entries = append(entries,
		rsrcEntry{typeID: 14, nameID: 1, langID: 0x0409, data: groupIcon},  // RT_GROUP_ICON
		rsrcEntry{typeID: 16, nameID: 1, langID: 0x0409, data: versionInfo}, // RT_VERSION
		rsrcEntry{typeID: 24, nameID: 1, langID: 0x0409, data: manifestXML}, // RT_MANIFEST
	)

	amd64COFF := buildCOFF(0x8664, 0x0003, entries) // IMAGE_FILE_MACHINE_AMD64, IMAGE_REL_AMD64_ADDR32NB
	arm64COFF := buildCOFF(0xAA64, 0x0002, entries) // IMAGE_FILE_MACHINE_ARM64, IMAGE_REL_ARM64_ADDR32NB

	if err := os.WriteFile(filepath.Join(cmdDir, "rsrc_windows_amd64.syso"), amd64COFF, 0o644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "rsrc_windows_arm64.syso"), arm64COFF, 0o644); err != nil {
		panic(err)
	}

	fmt.Printf("Generated app.png (%dB), app.ico (%dB), amd64.syso (%dB), arm64.syso (%dB)\n",
		len(appPNG64), len(icoBytes), len(amd64COFF), len(arm64COFF))
}

// ==================== 4x 超采样抗锯齿 Linear 几何品牌图标渲染器 ====================

func renderBrandIconPNG(size int) []byte {
	const ss = 4
	hi := size * ss
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var rSum, gSum, bSum, aSum float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					u := (float64(px*ss+sx) + 0.5) / float64(hi)
					v := (float64(py*ss+sy) + 0.5) / float64(hi)
					r, g, b, a := sampleBrandPixel(u, v)
					rSum += r * a
					gSum += g * a
					bSum += b * a
					aSum += a
				}
			}
			const inv = 1.0 / float64(ss*ss)
			aAvg := aSum * inv
			if aAvg <= 0.001 {
				img.SetNRGBA(px, py, color.NRGBA{0, 0, 0, 0})
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{
				R: clampU8(rSum / aSum * 255.0),
				G: clampU8(gSum / aSum * 255.0),
				B: clampU8(bSum / aSum * 255.0),
				A: clampU8(aAvg * 255.0),
			})
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func sampleBrandPixel(u, v float64) (r, g, b, a float64) {
	// 1. 圆角超椭圆底板 (padding 0.04, corner radius 0.22)
	dOuter := sdRoundedBox(u-0.5, v-0.5, 0.46, 0.46, 0.22)
	if dOuter > 0 {
		return 0, 0, 0, 0
	}

	// 深蓝 Linear 渐变底色 (#0F172A -> #1E3A8A -> #2563EB)
	t := clamp01(0.15 + 0.55*u + 0.45*(1.0-v))
	r = lerp(0.06, 0.145, t)
	g = lerp(0.10, 0.388, t)
	b = lerp(0.22, 0.922, t)
	a = 1.0

	// 顶部柔和高光
	glow := math.Exp(-((u-0.30)*(u-0.30)+(v-0.22)*(v-0.22)) / 0.14)
	r = clamp01(r + 0.10*glow)
	g = clamp01(g + 0.16*glow)
	b = clamp01(b + 0.22*glow)

	// 细腻内描边环
	if dOuter > -0.022 {
		r = lerp(r, 0.48, 0.45)
		g = lerp(g, 0.68, 0.45)
		b = lerp(b, 0.99, 0.45)
	}

	// 2. 几何显示器外框（居中偏上）
	monOuter := sdRoundedBox(u-0.5, v-0.44, 0.31, 0.22, 0.055)
	monInner := sdRoundedBox(u-0.5, v-0.44, 0.255, 0.165, 0.028)
	if monOuter <= 0 && monInner > 0 {
		return 0.96, 0.97, 0.99, 1.0
	}
	// 显示器深色玻璃屏内底
	if monInner <= 0 {
		r = lerp(r, 0.04, 0.58)
		g = lerp(g, 0.07, 0.58)
		b = lerp(b, 0.15, 0.58)
	}

	// 3. 屏内运维心电脉冲折线（翠绿渐变发光线）
	pts := [][2]float64{
		{0.28, 0.46},
		{0.38, 0.46},
		{0.44, 0.36},
		{0.51, 0.54},
		{0.58, 0.41},
		{0.63, 0.46},
		{0.72, 0.46},
	}
	minDist := 1.0
	for i := 0; i < len(pts)-1; i++ {
		d := sdSegment(u, v, pts[i][0], pts[i][1], pts[i+1][0], pts[i+1][1])
		if d < minDist {
			minDist = d
		}
	}
	if monInner <= 0 && minDist <= 0.024 {
		return 0.204, 0.827, 0.600, 1.0 // #34D399 Emerald
	}

	// 4. 显示器立柱与底座横杠
	standStem := sdRoundedBox(u-0.5, v-0.71, 0.035, 0.065, 0.01)
	standBase := sdRoundedBox(u-0.5, v-0.775, 0.145, 0.028, 0.018)
	if standStem <= 0 || standBase <= 0 {
		return 0.90, 0.94, 0.99, 1.0
	}

	// 5. 右下角翠绿在线守护圆点（带深色隔离环）
	dotDist := math.Hypot(u-0.755, v-0.745)
	if dotDist <= 0.072 {
		return 0.204, 0.827, 0.600, 1.0
	}
	if dotDist <= 0.095 {
		return 0.06, 0.10, 0.22, 1.0
	}

	return r, g, b, a
}

func sdRoundedBox(px, py, bx, by, radius float64) float64 {
	qx := math.Abs(px) - bx + radius
	qy := math.Abs(py) - by + radius
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - radius
}

func sdSegment(px, py, ax, ay, bx, by float64) float64 {
	pax, pay := px-ax, py-ay
	bax, bay := bx-ax, by-ay
	denom := bax*bax + bay*bay
	if denom == 0 {
		return math.Hypot(pax, pay)
	}
	h := clamp01((pax*bax + pay*bay) / denom)
	return math.Hypot(pax-bax*h, pay-bay*h)
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
func clampU8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

// ==================== ICO / RT_GROUP_ICON / RT_MANIFEST / RT_VERSION ====================

func buildICO(sizes []int, pngLayers [][]byte) []byte {
	var buf bytes.Buffer
	// ICONDIR: Reserved(2)=0, Type(2)=1, Count(2)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(sizes)))

	offset := uint32(6 + len(sizes)*16)
	for i, sz := range sizes {
		w := byte(sz)
		if sz >= 256 {
			w = 0
		}
		buf.WriteByte(w)
		buf.WriteByte(w)
		buf.WriteByte(0) // ColorCount
		buf.WriteByte(0) // Reserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))                 // Planes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))                // BitCount
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngLayers[i]))) // BytesInRes
		_ = binary.Write(&buf, binary.LittleEndian, offset)                    // ImageOffset
		offset += uint32(len(pngLayers[i]))
	}
	for _, layer := range pngLayers {
		buf.Write(layer)
	}
	return buf.Bytes()
}

func buildGroupIconDir(sizes []int, pngLayers [][]byte) []byte {
	var buf bytes.Buffer
	// GRPICONDIR: Reserved(2)=0, Type(2)=1, Count(2)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(sizes)))

	for i, sz := range sizes {
		w := byte(sz)
		if sz >= 256 {
			w = 0
		}
		buf.WriteByte(w)
		buf.WriteByte(w)
		buf.WriteByte(0)
		buf.WriteByte(0)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngLayers[i])))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(i+1)) // RT_ICON ID
	}
	return buf.Bytes()
}

func buildManifestXML() []byte {
	const xml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity version="1.0.0.0" processorArchitecture="*" name="PCManager.Enterprise.Agent" type="win32"/>
  <description>PCManager Enterprise PC Operations Agent</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
    </windowsSettings>
  </application>
</assembly>`
	return []byte(xml)
}

func buildVersionInfo() []byte {
	// VS_FIXEDFILEINFO (52 bytes)
	var fixed bytes.Buffer
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0xFEEF04BD)) // dwSignature
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00010000)) // dwStrucVersion
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00010000)) // dwFileVersionMS (1.0)
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00000000)) // dwFileVersionLS (0.0)
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00010000)) // dwProductVersionMS (1.0)
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00000000)) // dwProductVersionLS (0.0)
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x0000003F)) // dwFileFlagsMask
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00000000)) // dwFileFlags
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00040004)) // VOS_NT_WINDOWS32
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00000001)) // VFT_APP
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00000000)) // dwFileSubtype
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00000000)) // dwFileDateMS
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00000000)) // dwFileDateLS

	kvPairs := [][2]string{
		{"CompanyName", "PCManager"},
		{"FileDescription", "PCManager 企业办公电脑运维客户端"},
		{"FileVersion", "1.0.0.0"},
		{"InternalName", "pcmanager-agent"},
		{"OriginalFilename", "pcmanager-agent.exe"},
		{"ProductName", "PCManager Enterprise Agent"},
		{"ProductVersion", "1.0.0.0"},
	}
	var stringEntries [][]byte
	for _, kv := range kvPairs {
		stringEntries = append(stringEntries, buildVersionStringNode(kv[0], kv[1]))
	}
	stringTable := buildVersionBlock("040904b0", 1, nil, stringEntries)
	stringFileInfo := buildVersionBlock("StringFileInfo", 1, nil, [][]byte{stringTable})

	var transVal bytes.Buffer
	_ = binary.Write(&transVal, binary.LittleEndian, uint16(0x0409)) // English US
	_ = binary.Write(&transVal, binary.LittleEndian, uint16(0x04B0)) // Unicode
	translation := buildVersionBlock("Translation", 0, transVal.Bytes(), nil)
	varFileInfo := buildVersionBlock("VarFileInfo", 1, nil, [][]byte{translation})

	return buildVersionBlock("VS_VERSION_INFO", 0, fixed.Bytes(), [][]byte{stringFileInfo, varFileInfo})
}

func buildVersionStringNode(key, value string) []byte {
	valUTF16 := encodeUTF16Z(value)
	var buf bytes.Buffer
	// wLength, wValueLength (in uint16 words including NUL), wType=1 (text)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(valUTF16)/2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	buf.Write(encodeUTF16Z(key))
	padAlign4(&buf)
	buf.Write(valUTF16)
	raw := buf.Bytes()
	binary.LittleEndian.PutUint16(raw[0:2], uint16(len(raw)))
	return raw
}

func buildVersionBlock(key string, wType uint16, value []byte, children [][]byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(value)))
	_ = binary.Write(&buf, binary.LittleEndian, wType)
	buf.Write(encodeUTF16Z(key))
	padAlign4(&buf)
	if len(value) > 0 {
		buf.Write(value)
		padAlign4(&buf)
	}
	for i, child := range children {
		buf.Write(child)
		if i < len(children)-1 {
			padAlign4(&buf)
		}
	}
	raw := buf.Bytes()
	binary.LittleEndian.PutUint16(raw[0:2], uint16(len(raw)))
	return raw
}

func encodeUTF16Z(s string) []byte {
	u := utf16.Encode([]rune(s))
	u = append(u, 0)
	out := make([]byte, len(u)*2)
	for i, w := range u {
		binary.LittleEndian.PutUint16(out[i*2:], w)
	}
	return out
}

func padAlign4(buf *bytes.Buffer) {
	for buf.Len()%4 != 0 {
		buf.WriteByte(0)
	}
}

// ==================== 标准 PE/COFF .rsrc .syso 生成器 ====================

type rsrcEntry struct {
	typeID uint32
	nameID uint32
	langID uint32
	data   []byte
}

func buildCOFF(machine uint16, relocType uint16, entries []rsrcEntry) []byte {
	// 按 TypeID -> NameID -> LangID 严格升序排列（PE 规范强制要求）
	sorted := append([]rsrcEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].typeID != sorted[j].typeID {
			return sorted[i].typeID < sorted[j].typeID
		}
		if sorted[i].nameID != sorted[j].nameID {
			return sorted[i].nameID < sorted[j].nameID
		}
		return sorted[i].langID < sorted[j].langID
	})

	type langNode struct {
		langID uint32
		data   []byte
	}
	type nameNode struct {
		nameID uint32
		langs  []langNode
	}
	type typeNode struct {
		typeID uint32
		names  []nameNode
	}

	var tree []typeNode
	for _, e := range sorted {
		if len(tree) == 0 || tree[len(tree)-1].typeID != e.typeID {
			tree = append(tree, typeNode{typeID: e.typeID})
		}
		tn := &tree[len(tree)-1]
		if len(tn.names) == 0 || tn.names[len(tn.names)-1].nameID != e.nameID {
			tn.names = append(tn.names, nameNode{nameID: e.nameID})
		}
		nn := &tn.names[len(tn.names)-1]
		nn.langs = append(nn.langs, langNode{langID: e.langID, data: e.data})
	}

	// 计算三层目录偏移：
	// Level 1 (Type): 16 + 8*len(tree)
	// Level 2 (Name): 每个 typeNode 一个目录
	// Level 3 (Lang): 每个 nameNode 一个目录
	// DataEntries:    每个 langNode 16 字节 IMAGE_RESOURCE_DATA_ENTRY
	// Payloads:       8 字节对齐后的原始资源负载
	off := uint32(16 + 8*len(tree))
	typeDirOffs := make([]uint32, len(tree))
	for i, tn := range tree {
		typeDirOffs[i] = off
		off += uint32(16 + 8*len(tn.names))
	}
	nameDirOffs := make([][]uint32, len(tree))
	for i, tn := range tree {
		nameDirOffs[i] = make([]uint32, len(tn.names))
		for j, nn := range tn.names {
			nameDirOffs[i][j] = off
			off += uint32(16 + 8*len(nn.langs))
		}
	}
	dataEntryBase := off
	totalLeaves := 0
	for _, tn := range tree {
		for _, nn := range tn.names {
			totalLeaves += len(nn.langs)
		}
	}
	off += uint32(totalLeaves * 16)
	for off%8 != 0 {
		off++
	}
	payloadBase := off

	var rsrc bytes.Buffer
	writeDirHeader := func(count int) {
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0)) // Characteristics
		_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0)) // TimeDateStamp
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // MajorVersion
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // MinorVersion
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // NumberOfNamedEntries
		_ = binary.Write(&rsrc, binary.LittleEndian, uint16(count))
	}

	// Level 1 目录
	writeDirHeader(len(tree))
	for i, tn := range tree {
		_ = binary.Write(&rsrc, binary.LittleEndian, tn.typeID)
		_ = binary.Write(&rsrc, binary.LittleEndian, typeDirOffs[i]|0x80000000)
	}
	// Level 2 目录
	for i, tn := range tree {
		writeDirHeader(len(tn.names))
		for j, nn := range tn.names {
			_ = binary.Write(&rsrc, binary.LittleEndian, nn.nameID)
			_ = binary.Write(&rsrc, binary.LittleEndian, nameDirOffs[i][j]|0x80000000)
		}
	}
	// Level 3 目录
	leafIdx := 0
	for _, tn := range tree {
		for _, nn := range tn.names {
			writeDirHeader(len(nn.langs))
			for _, ln := range nn.langs {
				_ = binary.Write(&rsrc, binary.LittleEndian, ln.langID)
				_ = binary.Write(&rsrc, binary.LittleEndian, dataEntryBase+uint32(leafIdx*16))
				leafIdx++
			}
		}
	}

	// IMAGE_RESOURCE_DATA_ENTRY 列表（记录每个 OffsetToData 的偏移以生成重定位项）
	relocOffsets := make([]uint32, 0, totalLeaves)
	curPayload := payloadBase
	var payloads [][]byte
	for _, tn := range tree {
		for _, nn := range tn.names {
			for _, ln := range nn.langs {
				relocOffsets = append(relocOffsets, uint32(rsrc.Len()))
				_ = binary.Write(&rsrc, binary.LittleEndian, curPayload)           // OffsetToData (RVA via reloc)
				_ = binary.Write(&rsrc, binary.LittleEndian, uint32(len(ln.data))) // Size
				_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0))            // CodePage
				_ = binary.Write(&rsrc, binary.LittleEndian, uint32(0))            // Reserved
				payloads = append(payloads, ln.data)
				curPayload += uint32(len(ln.data))
				for curPayload%8 != 0 {
					curPayload++
				}
			}
		}
	}
	for uint32(rsrc.Len()) < payloadBase {
		rsrc.WriteByte(0)
	}
	for _, p := range payloads {
		rsrc.Write(p)
		for rsrc.Len()%8 != 0 {
			rsrc.WriteByte(0)
		}
	}

	rsrcBytes := rsrc.Bytes()
	const rawDataOff = uint32(20 + 40) // COFF Header (20) + Section Header (40)
	relocTableOff := rawDataOff + uint32(len(rsrcBytes))
	symTableOff := relocTableOff + uint32(len(relocOffsets)*10)

	var coff bytes.Buffer
	// COFF Header (20 bytes)
	_ = binary.Write(&coff, binary.LittleEndian, machine)
	_ = binary.Write(&coff, binary.LittleEndian, uint16(1))           // NumberOfSections
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0))           // TimeDateStamp
	_ = binary.Write(&coff, binary.LittleEndian, symTableOff)         // PointerToSymbolTable
	_ = binary.Write(&coff, binary.LittleEndian, uint32(1))           // NumberOfSymbols
	_ = binary.Write(&coff, binary.LittleEndian, uint16(0))           // SizeOfOptionalHeader
	_ = binary.Write(&coff, binary.LittleEndian, uint16(0x0104))      // Characteristics

	// Section Header ".rsrc" (40 bytes)
	coff.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0))                  // VirtualSize
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0))                  // VirtualAddress
	_ = binary.Write(&coff, binary.LittleEndian, uint32(len(rsrcBytes)))     // SizeOfRawData
	_ = binary.Write(&coff, binary.LittleEndian, rawDataOff)                 // PointerToRawData
	_ = binary.Write(&coff, binary.LittleEndian, relocTableOff)              // PointerToRelocations
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0))                  // PointerToLinenumbers
	_ = binary.Write(&coff, binary.LittleEndian, uint16(len(relocOffsets)))  // NumberOfRelocations
	_ = binary.Write(&coff, binary.LittleEndian, uint16(0))                  // NumberOfLinenumbers
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0x40000040))         // INITIALIZED_DATA | MEM_READ

	// Section Raw Data
	coff.Write(rsrcBytes)

	// Relocations (10 bytes each)
	for _, rvaOff := range relocOffsets {
		_ = binary.Write(&coff, binary.LittleEndian, rvaOff)    // VirtualAddress
		_ = binary.Write(&coff, binary.LittleEndian, uint32(0)) // SymbolTableIndex (.rsrc)
		_ = binary.Write(&coff, binary.LittleEndian, relocType) // ADDR32NB
	}

	// Symbol Table (18 bytes): Symbol 0 = ".rsrc"
	coff.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0)) // Value
	_ = binary.Write(&coff, binary.LittleEndian, int16(1))  // SectionNumber (1-based)
	_ = binary.Write(&coff, binary.LittleEndian, uint16(0)) // Type
	coff.WriteByte(3)                                       // IMAGE_SYM_CLASS_STATIC
	coff.WriteByte(0)                                       // NumberOfAuxSymbols

	// String Table (4 bytes, empty)
	_ = binary.Write(&coff, binary.LittleEndian, uint32(4))

	return coff.Bytes()
}
