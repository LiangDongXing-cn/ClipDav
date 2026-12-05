package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"clipdav/internal/tray"
)

type iconEntry struct {
	size   int
	data   []byte
	isPNG  bool
	planes uint16
	bpp    uint16
}

func main() {
	icoPath := flag.String("ico", filepath.Join("..", "assets", "clipdav.ico"), "Output .ico path")
	sysoPath := flag.String("syso", filepath.Join("cmd", "clipdav", "rsrc_windows_amd64.syso"), "Output amd64 COFF .syso path")
	previewPath := flag.String("preview", "", "Optional 256x256 PNG preview output path")
	flag.Parse()

	brandBlue := color.NRGBA{R: 0x25, G: 0x63, B: 0xEB, A: 0xFF}
	sizes := []int{16, 24, 32, 48, 64, 128, 256}

	entries := make([]iconEntry, 0, len(sizes))
	var previewImg *image.NRGBA

	for _, sz := range sizes {
		img := tray.RenderImage(sz, brandBlue)
		if sz == 256 {
			previewImg = img
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				fatalf("encode 256 PNG: %v", err)
			}
			entries = append(entries, iconEntry{
				size:   sz,
				data:   buf.Bytes(),
				isPNG:  true,
				planes: 1,
				bpp:    32,
			})
		} else {
			entries = append(entries, iconEntry{
				size:   sz,
				data:   encodeIconDIB(img),
				isPNG:  false,
				planes: 1,
				bpp:    32,
			})
		}
	}

	if *previewPath != "" && previewImg != nil {
		var buf bytes.Buffer
		if err := png.Encode(&buf, previewImg); err != nil {
			fatalf("encode preview PNG: %v", err)
		}
		if err := writeFile(*previewPath, buf.Bytes()); err != nil {
			fatalf("write preview PNG: %v", err)
		}
	}

	if *icoPath != "" {
		icoBytes := buildICO(entries)
		if err := writeFile(*icoPath, icoBytes); err != nil {
			fatalf("write .ico: %v", err)
		}
		fmt.Printf("wrote %s (%d bytes, %d sizes)\n", *icoPath, len(icoBytes), len(entries))
	}

	if *sysoPath != "" {
		sysoBytes := buildAMD64Syso(entries)
		if err := writeFile(*sysoPath, sysoBytes); err != nil {
			fatalf("write .syso: %v", err)
		}
		fmt.Printf("wrote %s (%d bytes, %d icons)\n", *sysoPath, len(sysoBytes), len(entries))
	}
}

func encodeIconDIB(img *image.NRGBA) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	andRowBytes := ((w + 31) / 32) * 4
	xorSize := w * h * 4
	andSize := andRowBytes * h

	var buf bytes.Buffer
	buf.Grow(40 + xorSize + andSize)

	// BITMAPINFOHEADER (40 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2)) // XOR + AND masks
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // BI_RGB
	_ = binary.Write(&buf, binary.LittleEndian, uint32(xorSize+andSize))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	// Bottom-up BGRA pixels
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			buf.WriteByte(c.B)
			buf.WriteByte(c.G)
			buf.WriteByte(c.R)
			buf.WriteByte(c.A)
		}
	}

	// Zeroed 1bpp AND mask (32-bit alpha channel handles transparency)
	buf.Write(make([]byte, andSize))
	return buf.Bytes()
}

func icoDimByte(sz int) byte {
	if sz >= 256 {
		return 0
	}
	return byte(sz)
}

func buildICO(entries []iconEntry) []byte {
	var buf bytes.Buffer
	headerSize := 6 + len(entries)*16
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // Reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // Type: ICON
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))

	offset := uint32(headerSize)
	for _, e := range entries {
		buf.WriteByte(icoDimByte(e.size))
		buf.WriteByte(icoDimByte(e.size))
		buf.WriteByte(0) // ColorCount
		buf.WriteByte(0) // Reserved
		_ = binary.Write(&buf, binary.LittleEndian, e.planes)
		_ = binary.Write(&buf, binary.LittleEndian, e.bpp)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(e.data)))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(e.data))
	}
	for _, e := range entries {
		buf.Write(e.data)
	}
	return buf.Bytes()
}

func buildGrpIconDir(entries []iconEntry) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // Reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // Type: ICON
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))

	for i, e := range entries {
		buf.WriteByte(icoDimByte(e.size))
		buf.WriteByte(icoDimByte(e.size))
		buf.WriteByte(0)
		buf.WriteByte(0)
		_ = binary.Write(&buf, binary.LittleEndian, e.planes)
		_ = binary.Write(&buf, binary.LittleEndian, e.bpp)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(e.data)))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(i+1)) // RT_ICON ID (1-based)
	}
	return buf.Bytes()
}

func buildAMD64Syso(entries []iconEntry) []byte {
	n := len(entries)
	grpData := buildGrpIconDir(entries)

	// Layout of .rsrc section:
	//   DirRoot (16 + 2*8 = 32): RT_ICON(3), RT_GROUP_ICON(14)
	//   DirTypeIcon (16 + n*8)
	//   DirTypeGroup (16 + 1*8 = 24)
	//   DirLangIcon[0..n-1] (each 16 + 8 = 24)
	//   DirLangGroup (16 + 8 = 24)
	//   DataEntries[0..n] (each 16 bytes; 0..n-1 are icons, n is group)
	//   Blobs (4-byte aligned): icon[0..n-1], grpData

	offRoot := uint32(0)
	offTypeIcon := offRoot + 16 + 2*8
	offTypeGroup := offTypeIcon + 16 + uint32(n)*8
	offLangIconsBase := offTypeGroup + 16 + 8
	offLangGroup := offLangIconsBase + uint32(n)*24
	offDataEntries := offLangGroup + 24
	offBlobs := offDataEntries + uint32(n+1)*16

	align4 := func(v uint32) uint32 {
		return (v + 3) &^ 3
	}

	blobOffsets := make([]uint32, n+1)
	cur := offBlobs
	for i, e := range entries {
		blobOffsets[i] = cur
		cur = align4(cur + uint32(len(e.data)))
	}
	blobOffsets[n] = cur
	rsrcSize := align4(cur + uint32(len(grpData)))

	rsrc := make([]byte, rsrcSize)
	putU16 := func(off uint32, v uint16) {
		binary.LittleEndian.PutUint16(rsrc[off:off+2], v)
	}
	putU32 := func(off uint32, v uint32) {
		binary.LittleEndian.PutUint32(rsrc[off:off+4], v)
	}

	// DirRoot (2 ID entries: RT_ICON=3, RT_GROUP_ICON=14)
	putU16(offRoot+14, 2)
	putU32(offRoot+16, 3)
	putU32(offRoot+20, 0x80000000|offTypeIcon)
	putU32(offRoot+24, 14)
	putU32(offRoot+28, 0x80000000|offTypeGroup)

	// DirTypeIcon (n ID entries: 1..n)
	putU16(offTypeIcon+14, uint16(n))
	for i := 0; i < n; i++ {
		eOff := offTypeIcon + 16 + uint32(i)*8
		putU32(eOff, uint32(i+1))
		putU32(eOff+4, 0x80000000|(offLangIconsBase+uint32(i)*24))
	}

	// DirTypeGroup (1 ID entry: 1)
	putU16(offTypeGroup+14, 1)
	putU32(offTypeGroup+16, 1)
	putU32(offTypeGroup+20, 0x80000000|offLangGroup)

	// DirLangIcon[0..n-1]
	for i := 0; i < n; i++ {
		lOff := offLangIconsBase + uint32(i)*24
		putU16(lOff+14, 1)
		putU32(lOff+16, 0x0409)
		putU32(lOff+20, offDataEntries+uint32(i)*16)
	}

	// DirLangGroup
	putU16(offLangGroup+14, 1)
	putU32(offLangGroup+16, 0x0409)
	putU32(offLangGroup+20, offDataEntries+uint32(n)*16)

	// DataEntries + relocations
	type reloc struct {
		va  uint32
		sym uint32
		typ uint16
	}
	relocs := make([]reloc, 0, n+1)

	for i, e := range entries {
		dOff := offDataEntries + uint32(i)*16
		putU32(dOff, blobOffsets[i])
		putU32(dOff+4, uint32(len(e.data)))
		copy(rsrc[blobOffsets[i]:], e.data)
		relocs = append(relocs, reloc{va: dOff, sym: 0, typ: 3}) // IMAGE_REL_AMD64_ADDR32NB
	}
	grpEntryOff := offDataEntries + uint32(n)*16
	putU32(grpEntryOff, blobOffsets[n])
	putU32(grpEntryOff+4, uint32(len(grpData)))
	copy(rsrc[blobOffsets[n]:], grpData)
	relocs = append(relocs, reloc{va: grpEntryOff, sym: 0, typ: 3})

	// Assemble COFF object
	var coff bytes.Buffer
	const (
		fileHdrSize    = 20
		secHdrSize     = 40
		ptrToRawData   = uint32(fileHdrSize + secHdrSize)
		imageMachAMD64 = uint16(0x8664)
		scnRsrcFlags   = uint32(0x40000040) // IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
	)
	ptrToRelocs := ptrToRawData + uint32(len(rsrc))
	ptrToSymTable := ptrToRelocs + uint32(len(relocs))*10

	// COFF File Header (20 bytes)
	_ = binary.Write(&coff, binary.LittleEndian, imageMachAMD64)
	_ = binary.Write(&coff, binary.LittleEndian, uint16(1)) // NumberOfSections
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0)) // TimeDateStamp
	_ = binary.Write(&coff, binary.LittleEndian, ptrToSymTable)
	_ = binary.Write(&coff, binary.LittleEndian, uint32(1)) // NumberOfSymbols
	_ = binary.Write(&coff, binary.LittleEndian, uint16(0)) // SizeOfOptionalHeader
	_ = binary.Write(&coff, binary.LittleEndian, uint16(0)) // Characteristics

	// Section Header ".rsrc" (40 bytes)
	var secName [8]byte
	copy(secName[:], ".rsrc")
	coff.Write(secName[:])
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0)) // VirtualSize
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0)) // VirtualAddress
	_ = binary.Write(&coff, binary.LittleEndian, uint32(len(rsrc)))
	_ = binary.Write(&coff, binary.LittleEndian, ptrToRawData)
	_ = binary.Write(&coff, binary.LittleEndian, ptrToRelocs)
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0)) // PointerToLinenumbers
	_ = binary.Write(&coff, binary.LittleEndian, uint16(len(relocs)))
	_ = binary.Write(&coff, binary.LittleEndian, uint16(0)) // NumberOfLinenumbers
	_ = binary.Write(&coff, binary.LittleEndian, scnRsrcFlags)

	// Section raw data
	coff.Write(rsrc)

	// Relocations (10 bytes each)
	for _, r := range relocs {
		_ = binary.Write(&coff, binary.LittleEndian, r.va)
		_ = binary.Write(&coff, binary.LittleEndian, r.sym)
		_ = binary.Write(&coff, binary.LittleEndian, r.typ)
	}

	// Symbol table (1 static section symbol ".rsrc", 18 bytes)
	coff.Write(secName[:])
	_ = binary.Write(&coff, binary.LittleEndian, uint32(0)) // Value
	_ = binary.Write(&coff, binary.LittleEndian, int16(1))  // SectionNumber (1-based)
	_ = binary.Write(&coff, binary.LittleEndian, uint16(0)) // Type
	coff.WriteByte(3)                                       // IMAGE_SYM_CLASS_STATIC
	coff.WriteByte(0)                                       // NumberOfAuxSymbols

	// Empty COFF string table (4-byte size = 4)
	_ = binary.Write(&coff, binary.LittleEndian, uint32(4))

	return coff.Bytes()
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
