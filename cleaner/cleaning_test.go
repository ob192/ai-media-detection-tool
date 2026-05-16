// Tests that the cleaner removes exactly what the detector reads.
//
// Each test builds an AI-laden fixture using the same byte-level
// construction the detector's own test suite uses, runs Clean over it,
// then asserts that all detector-relevant containers are gone from the
// cleaned output. This is a structural test — we don't link against
// the detector package, we check the byte patterns the detector looks
// for. That makes the test self-contained and runnable here.
package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Fixture builders (copied/adapted from the detector's testhelpers_test.go)
// ---------------------------------------------------------------------------

type pngTestChunk struct {
	kind string
	data []byte
}

func mkPNG(extra []pngTestChunk) []byte {
	var buf bytes.Buffer
	buf.Write(magicPNG)

	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 1)
	binary.BigEndian.PutUint32(ihdr[4:], 1)
	ihdr[8] = 8
	writeTestChunk(&buf, "IHDR", ihdr)

	for _, c := range extra {
		writeTestChunk(&buf, c.kind, c.data)
	}

	var idat bytes.Buffer
	zw := zlib.NewWriter(&idat)
	zw.Write([]byte{0, 0})
	zw.Close()
	writeTestChunk(&buf, "IDAT", idat.Bytes())
	writeTestChunk(&buf, "IEND", nil)
	return buf.Bytes()
}

func writeTestChunk(buf *bytes.Buffer, kind string, data []byte) {
	var lb [4]byte
	binary.BigEndian.PutUint32(lb[:], uint32(len(data)))
	buf.Write(lb[:])
	hdr := []byte(kind)
	buf.Write(hdr)
	buf.Write(data)
	c := crc32.NewIEEE()
	c.Write(hdr)
	c.Write(data)
	var cb [4]byte
	binary.BigEndian.PutUint32(cb[:], c.Sum32())
	buf.Write(cb[:])
}

func mkText(keyword, text string) pngTestChunk {
	d := append([]byte(keyword), 0)
	d = append(d, []byte(text)...)
	return pngTestChunk{"tEXt", d}
}

func mkITxt(keyword, text string) pngTestChunk {
	d := []byte(keyword)
	d = append(d, 0, 0, 0, 0, 0)
	d = append(d, []byte(text)...)
	return pngTestChunk{"iTXt", d}
}

func mkCabx(jumbf []byte) pngTestChunk { return pngTestChunk{"caBX", jumbf} }
func mkExif(tiff []byte) pngTestChunk  { return pngTestChunk{"eXIf", tiff} }

func mkTIFFSoftware(software string) []byte {
	val := []byte(software + "\x00")
	var buf bytes.Buffer
	buf.WriteString("II")
	binary.Write(&buf, binary.LittleEndian, uint16(0x002A))
	binary.Write(&buf, binary.LittleEndian, uint32(8))
	binary.Write(&buf, binary.LittleEndian, uint16(1)) // n entries
	binary.Write(&buf, binary.LittleEndian, uint16(0x0131))
	binary.Write(&buf, binary.LittleEndian, uint16(2))
	binary.Write(&buf, binary.LittleEndian, uint32(len(val)))
	valOffPos := buf.Len()
	binary.Write(&buf, binary.LittleEndian, uint32(0))
	binary.Write(&buf, binary.LittleEndian, uint32(0))
	out := buf.Bytes()
	valOff := uint32(len(out))
	binary.LittleEndian.PutUint32(out[valOffPos:valOffPos+4], valOff)
	out = append(out, val...)
	return out
}

func mkFakeJUMBF(generator string) []byte {
	// Minimal byte pattern: just enough to trip the detector's substring scan.
	// The detector's structural parser will fail and fall back to a
	// raw "c2pa\x00" search — we want both to fail post-clean.
	return []byte("c2pa\x00" + generator + " gpt-image-1\x00ai_generated\x00")
}

// ---------------------------------------------------------------------------
// JPEG fixtures
// ---------------------------------------------------------------------------

type jpegSeg struct {
	marker byte
	data   []byte
}

func mkJPEG(segs []jpegSeg) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0xFF, 0xD8}) // SOI
	for _, s := range segs {
		buf.Write([]byte{0xFF, s.marker})
		var lb [2]byte
		binary.BigEndian.PutUint16(lb[:], uint16(len(s.data)+2))
		buf.Write(lb[:])
		buf.Write(s.data)
	}
	buf.Write([]byte{0xFF, 0xDA, 0x00, 0x02}) // SOS (minimal)
	buf.Write([]byte{0xFF, 0xD9})             // EOI
	return buf.Bytes()
}

// ---------------------------------------------------------------------------
// WebP fixtures
// ---------------------------------------------------------------------------

type webpChunkTest struct {
	fourcc string
	data   []byte
}

func mkWebP(chunks []webpChunkTest) []byte {
	var inner bytes.Buffer
	inner.WriteString("WEBP")
	for _, c := range chunks {
		inner.WriteString(c.fourcc)
		var lb [4]byte
		binary.LittleEndian.PutUint32(lb[:], uint32(len(c.data)))
		inner.Write(lb[:])
		inner.Write(c.data)
		if len(c.data)%2 == 1 {
			inner.WriteByte(0)
		}
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	var lb [4]byte
	binary.LittleEndian.PutUint32(lb[:], uint32(inner.Len()))
	out.Write(lb[:])
	out.Write(inner.Bytes())
	return out.Bytes()
}

// ---------------------------------------------------------------------------
// Detector-pattern assertions
// ---------------------------------------------------------------------------

// detectorSignatures lists byte patterns the aidetect tool scans for.
// After cleaning, none should remain.
var detectorSignatures = []struct {
	name    string
	pattern []byte
}{
	{"C2PA caBX chunk type", []byte("caBX")},
	{"PNG eXIf chunk type", []byte("eXIf")},
	{"PNG iTXt chunk type", []byte("iTXt")},
	{"PNG tEXt chunk type", []byte("tEXt")},
	{"PNG zTXt chunk type", []byte("zTXt")},
	{"JPEG Exif APP1 prefix", []byte("Exif\x00\x00")},
	{"JPEG XMP APP1 namespace", []byte("http://ns.adobe.com/xap/1.0/")},
	{"JPEG XMP Extended namespace", []byte("http://ns.adobe.com/xmp/extension/")},
	{"WebP EXIF chunk", []byte("EXIF")},
	{"WebP XMP chunk", []byte("XMP ")},
	{"WebP JUMB chunk", []byte("JUMB")},
	{"C2PA label", []byte("c2pa\x00")},
	{"IPTC trainedAlgorithmicMedia", []byte("trainedAlgorithmicMedia")},
	{"SD Negative prompt marker", []byte("Negative prompt:")},
	{"ComfyUI class_type marker", []byte(`"class_type"`)},
}

func assertCleaned(t *testing.T, cleaned []byte, patterns ...string) {
	t.Helper()
	for _, pat := range patterns {
		if bytes.Contains(cleaned, []byte(pat)) {
			t.Errorf("expected pattern %q to be removed; still present in cleaned output", pat)
		}
	}
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestCleanPNG_RemovesC2PA(t *testing.T) {
	input := mkPNG([]pngTestChunk{mkCabx(mkFakeJUMBF("OpenAI"))})
	cleaned, report, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if report.FileType != "png" {
		t.Errorf("file type: got %q, want png", report.FileType)
	}
	assertCleaned(t, cleaned, "caBX", "c2pa\x00", "OpenAI gpt-image-1")
	if len(report.Removed) == 0 {
		t.Error("expected at least one removed item")
	}
	if !bytes.HasPrefix(cleaned, magicPNG) {
		t.Error("cleaned PNG lost its signature")
	}
	if !bytes.Contains(cleaned, []byte("IHDR")) || !bytes.Contains(cleaned, []byte("IEND")) {
		t.Error("cleaned PNG lost critical chunks")
	}
}

func TestCleanPNG_RemovesEXIF(t *testing.T) {
	input := mkPNG([]pngTestChunk{mkExif(mkTIFFSoftware("Midjourney v6"))})
	cleaned, report, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	assertCleaned(t, cleaned, "eXIf", "Midjourney")
	if !findRemoved(report, "eXIf") {
		t.Errorf("expected eXIf in removed list, got %+v", report.Removed)
	}
}

func TestCleanPNG_RemovesTextChunks(t *testing.T) {
	input := mkPNG([]pngTestChunk{
		mkText("parameters",
			"masterpiece, 1girl\nNegative prompt: low quality\n"+
				"Steps: 30, Sampler: Euler a, CFG scale: 7.5, Model hash: abc123"),
	})
	cleaned, _, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	assertCleaned(t, cleaned, "tEXt", "Negative prompt:", "Sampler:", "Model hash:")
}

func TestCleanPNG_RemovesIPTC(t *testing.T) {
	xmp := `<?xpacket begin=""?><x:xmpmeta xmlns:x="adobe:ns:meta/">` +
		`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		`<rdf:Description xmlns:Iptc4xmpExt="http://iptc.org/std/Iptc4xmpExt/2008-02-29/">` +
		`<Iptc4xmpExt:DigitalSourceType>http://cv.iptc.org/newscodes/digitalsourcetype/trainedAlgorithmicMedia</Iptc4xmpExt:DigitalSourceType>` +
		`</rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>`
	input := mkPNG([]pngTestChunk{mkITxt("XML:com.adobe.xmp", xmp)})
	cleaned, _, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	assertCleaned(t, cleaned, "iTXt", "trainedAlgorithmicMedia")
}

func TestCleanPNG_PreservesCriticalChunks(t *testing.T) {
	// Input has IHDR + a tEXt to be stripped + IDAT + IEND.
	input := mkPNG([]pngTestChunk{mkText("Software", "Midjourney")})
	cleaned, _, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	for _, must := range []string{"IHDR", "IDAT", "IEND"} {
		if !bytes.Contains(cleaned, []byte(must)) {
			t.Errorf("critical chunk %s missing from cleaned output", must)
		}
	}
}

func TestCleanPNG_StripAll_RemovesEverything(t *testing.T) {
	// Add a non-AI tIME chunk that default mode would keep.
	tIME := []byte{0x07, 0xE8, 1, 1, 0, 0, 0} // bogus but valid-shaped
	input := mkPNG([]pngTestChunk{
		{"tIME", tIME},
		mkText("Software", "Midjourney"),
	})
	cleaned, _, err := Clean(input, true)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if bytes.Contains(cleaned, []byte("tIME")) {
		t.Error("strip-all should have removed tIME")
	}
	if !bytes.Contains(cleaned, []byte("IHDR")) {
		t.Error("strip-all destroyed IHDR")
	}
}

func TestCleanPNG_AlreadyClean(t *testing.T) {
	input := mkPNG(nil)
	cleaned, report, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if !bytes.Equal(cleaned, input) {
		t.Error("clean PNG should be unchanged")
	}
	if len(report.Removed) != 0 {
		t.Errorf("clean PNG should have no removals, got %d", len(report.Removed))
	}
	if report.BytesSaved() != 0 {
		t.Errorf("BytesSaved should be 0, got %d", report.BytesSaved())
	}
}

// ---------------------------------------------------------------------------
// JPEG tests
// ---------------------------------------------------------------------------

func TestCleanJPEG_RemovesEXIF(t *testing.T) {
	exif := append([]byte("Exif\x00\x00"), mkTIFFSoftware("Adobe Firefly")...)
	input := mkJPEG([]jpegSeg{{0xE1, exif}})
	cleaned, report, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	assertCleaned(t, cleaned, "Exif\x00\x00", "Adobe Firefly")
	if !findRemoved(report, "0xFFE1") {
		t.Errorf("expected APP1 removal, got %+v", report.Removed)
	}
}

func TestCleanJPEG_RemovesXMP(t *testing.T) {
	xmp := append([]byte("http://ns.adobe.com/xap/1.0/\x00"),
		[]byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><xmp:CreatorTool>DALL-E 3</xmp:CreatorTool></x:xmpmeta>`)...)
	input := mkJPEG([]jpegSeg{{0xE1, xmp}})
	cleaned, _, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	assertCleaned(t, cleaned, "ns.adobe.com/xap/1.0", "DALL-E 3")
}

func TestCleanJPEG_RemovesExtendedXMP(t *testing.T) {
	extXMP := append([]byte("http://ns.adobe.com/xmp/extension/\x00"),
		[]byte("extended xmp payload Midjourney")...)
	input := mkJPEG([]jpegSeg{{0xE1, extXMP}})
	cleaned, _, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	assertCleaned(t, cleaned, "xmp/extension/", "Midjourney")
}

func TestCleanJPEG_RemovesC2PA(t *testing.T) {
	// APP11 with JP CI prefix + JUMBF bytes.
	app11 := []byte{0x4A, 0x50, 0, 0, 0, 0, 0, 0}
	app11 = append(app11, mkFakeJUMBF("OpenAI")...)
	input := mkJPEG([]jpegSeg{{0xEB, app11}})
	cleaned, _, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	assertCleaned(t, cleaned, "c2pa\x00", "OpenAI gpt-image-1")
}

func TestCleanJPEG_PreservesAPP0_JFIF(t *testing.T) {
	jfif := append([]byte("JFIF\x00"), 1, 1, 0, 0, 1, 0, 1, 0, 0)
	input := mkJPEG([]jpegSeg{{0xE0, jfif}})
	cleaned, report, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if !bytes.Contains(cleaned, []byte("JFIF\x00")) {
		t.Error("default mode should preserve APP0 JFIF")
	}
	if len(report.Removed) != 0 {
		t.Errorf("nothing should have been removed, got %+v", report.Removed)
	}
}

func TestCleanJPEG_StripAllRemovesAPP0(t *testing.T) {
	jfif := append([]byte("JFIF\x00"), 1, 1, 0, 0, 1, 0, 1, 0, 0)
	input := mkJPEG([]jpegSeg{{0xE0, jfif}})
	cleaned, _, err := Clean(input, true)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if bytes.Contains(cleaned, []byte("JFIF\x00")) {
		t.Error("strip-all should remove APP0 JFIF")
	}
}

func TestCleanJPEG_PreservesSOSAndScanData(t *testing.T) {
	// Verify the SOI...EOI envelope survives.
	input := mkJPEG([]jpegSeg{{0xE1, append([]byte("Exif\x00\x00"), mkTIFFSoftware("X")...)}})
	cleaned, _, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if !bytes.HasPrefix(cleaned, []byte{0xFF, 0xD8}) {
		t.Error("cleaned JPEG lost SOI")
	}
	if !bytes.HasSuffix(cleaned, []byte{0xFF, 0xD9}) {
		t.Error("cleaned JPEG lost EOI")
	}
}

// ---------------------------------------------------------------------------
// WebP tests
// ---------------------------------------------------------------------------

func TestCleanWebP_RemovesEXIF(t *testing.T) {
	// Need a VP8X to advertise EXIF. VP8X is 10 bytes: flags(4)+w(3)+h(3).
	// Set EXIF bit (0x08).
	vp8x := []byte{0x08, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	input := mkWebP([]webpChunkTest{
		{"VP8X", vp8x},
		{"EXIF", mkTIFFSoftware("Midjourney")},
		{"VP8 ", []byte("fake image data")},
	})
	cleaned, report, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	// EXIF FourCC may still occur in VP8X chunk-name search; check substring
	// at chunk-header positions rather than anywhere.
	if findChunk(cleaned, "EXIF") {
		t.Error("EXIF chunk should be gone")
	}
	if !bytes.Contains(cleaned, []byte("RIFF")) || !bytes.Contains(cleaned, []byte("WEBP")) {
		t.Error("cleaned WebP lost RIFF/WEBP header")
	}
	if !findChunk(cleaned, "VP8 ") {
		t.Error("cleaned WebP lost image data chunk")
	}
	// VP8X EXIF bit should be cleared.
	vp := findChunkData(cleaned, "VP8X")
	if vp == nil || (vp[0]&0x08) != 0 {
		t.Errorf("VP8X EXIF flag should be cleared, got %02X", vp[0])
	}
	if !findRemoved(report, "EXIF") {
		t.Errorf("expected EXIF in removed list, got %+v", report.Removed)
	}
}

func TestCleanWebP_RemovesXMPAndJUMB(t *testing.T) {
	input := mkWebP([]webpChunkTest{
		{"VP8 ", []byte("fake")},
		{"XMP ", []byte("xmp packet trainedAlgorithmicMedia")},
		{"JUMB", mkFakeJUMBF("OpenAI")},
	})
	cleaned, _, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if findChunk(cleaned, "XMP ") {
		t.Error("XMP chunk should be gone")
	}
	if findChunk(cleaned, "JUMB") {
		t.Error("JUMB chunk should be gone")
	}
	if bytes.Contains(cleaned, []byte("trainedAlgorithmicMedia")) {
		t.Error("XMP payload still present")
	}
	if bytes.Contains(cleaned, []byte("c2pa\x00")) {
		t.Error("JUMBF payload still present")
	}
}

func TestCleanWebP_RIFFSizeFieldUpdated(t *testing.T) {
	input := mkWebP([]webpChunkTest{
		{"VP8 ", []byte("img")},
		{"EXIF", make([]byte, 200)},
	})
	cleaned, _, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if len(cleaned) < 12 {
		t.Fatal("cleaned output too small")
	}
	size := binary.LittleEndian.Uint32(cleaned[4:8])
	expected := uint32(len(cleaned) - 8)
	if size != expected {
		t.Errorf("RIFF size field not updated: got %d, want %d", size, expected)
	}
}

// ---------------------------------------------------------------------------
// TIFF tests
// ---------------------------------------------------------------------------

func TestCleanTIFF_RemovesSoftwareTag(t *testing.T) {
	input := mkTIFFSoftware("Adobe Firefly v2.5")
	cleaned, report, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if report.FileType != "tiff" {
		t.Errorf("file type: got %q, want tiff", report.FileType)
	}
	// IFD0 entry count should now be 0.
	if len(cleaned) < 10 {
		t.Fatal("TIFF too short")
	}
	bo := binary.LittleEndian
	ifd0 := int(bo.Uint32(cleaned[4:8]))
	n := bo.Uint16(cleaned[ifd0 : ifd0+2])
	if n != 0 {
		t.Errorf("expected IFD0 entry count = 0 after cleaning, got %d", n)
	}
	if !findRemoved(report, "0x0131") {
		t.Errorf("expected Software tag (0x0131) in removed list, got %+v", report.Removed)
	}
	// The Software string lived outside the entry (>4 bytes), so its
	// value bytes should now be zeroed.
	if bytes.Contains(cleaned, []byte("Adobe Firefly")) {
		t.Error("Software value bytes should have been zeroed")
	}
}

// ---------------------------------------------------------------------------
// ISO BMFF tests
// ---------------------------------------------------------------------------

func TestCleanISOBMFF_NeutersMetaBox(t *testing.T) {
	input := mkMinimalHEIC()
	cleaned, report, err := Clean(input, false)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if report.FileType != "heic" {
		t.Errorf("file type: got %q, want heic", report.FileType)
	}
	// The meta box should now be a free box. Find both 'meta' and 'free'
	// at box-header positions.
	if findBox(cleaned, "meta") {
		t.Error("meta box should have been renamed to free")
	}
	if !findBox(cleaned, "free") {
		t.Error("expected at least one free box from neutering")
	}
	// File size must be unchanged so offsets are preserved.
	if len(cleaned) != len(input) {
		t.Errorf("ISO BMFF cleaning changed file size: %d -> %d", len(input), len(cleaned))
	}
	// Trained marker that was in the meta box should be zeroed.
	if bytes.Contains(cleaned, []byte("trainedAlgorithmicMedia")) {
		t.Error("meta payload should be zeroed")
	}
}

func mkMinimalHEIC() []byte {
	var buf bytes.Buffer
	// ftyp box: size(4) + "ftyp" + "heic" + minor + compat
	ftyp := []byte{0, 0, 0, 24}
	ftyp = append(ftyp, []byte("ftyp")...)
	ftyp = append(ftyp, []byte("heic")...)
	ftyp = append(ftyp, 0, 0, 0, 0)
	ftyp = append(ftyp, []byte("mif1")...)
	ftyp = append(ftyp, []byte("heic")...)
	buf.Write(ftyp)

	// meta box with version/flags + a marker the detector would scan for.
	metaBody := []byte{0, 0, 0, 0} // version+flags
	metaBody = append(metaBody, []byte("Exif\x00\x00fake exif here trainedAlgorithmicMedia")...)
	metaSize := uint32(8 + len(metaBody))
	var sizeBuf [4]byte
	binary.BigEndian.PutUint32(sizeBuf[:], metaSize)
	buf.Write(sizeBuf[:])
	buf.WriteString("meta")
	buf.Write(metaBody)

	// mdat box: actual image data (just opaque bytes for the test).
	mdat := []byte("opaque image data, never touched by cleaner")
	mdatSize := uint32(8 + len(mdat))
	binary.BigEndian.PutUint32(sizeBuf[:], mdatSize)
	buf.Write(sizeBuf[:])
	buf.WriteString("mdat")
	buf.Write(mdat)

	return buf.Bytes()
}

// ---------------------------------------------------------------------------
// Error handling
// ---------------------------------------------------------------------------

func TestCleanUnknownType(t *testing.T) {
	_, _, err := Clean([]byte("not a real image"), false)
	if err == nil {
		t.Error("expected error for unknown file type")
	}
	if !strings.Contains(err.Error(), "unsupported") {
		t.Errorf("error should mention unsupported, got %q", err)
	}
}

func TestCleanTruncatedPNG(t *testing.T) {
	input := mkPNG([]pngTestChunk{mkText("Software", "Midjourney")})
	// Truncate mid-chunk.
	_, _, err := Clean(input[:len(input)-20], false)
	if err == nil {
		t.Error("expected error for truncated PNG")
	}
}

func TestCleanGIFPassThrough(t *testing.T) {
	input := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xFF\xFF\xFF")
	cleaned, report, err := Clean(input, false)
	if err != nil {
		t.Fatalf("GIF should pass through, got error: %v", err)
	}
	if !bytes.Equal(cleaned, input) {
		t.Error("GIF should be unchanged (pass-through)")
	}
	if report.FileType != "gif" {
		t.Errorf("file type: got %q, want gif", report.FileType)
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func findRemoved(r *CleanReport, name string) bool {
	for _, it := range r.Removed {
		if it.Name == name {
			return true
		}
	}
	return false
}

// findChunk reports whether a RIFF/WebP chunk with the given FourCC exists
// at a valid chunk-header position. This avoids false positives from
// FourCCs that happen to appear inside payload data.
func findChunk(buf []byte, fourcc string) bool {
	if len(buf) < 12 {
		return false
	}
	pos := 12
	for pos+8 <= len(buf) {
		if string(buf[pos:pos+4]) == fourcc {
			return true
		}
		clen := int(binary.LittleEndian.Uint32(buf[pos+4 : pos+8]))
		if clen%2 == 1 {
			clen++
		}
		pos += 8 + clen
	}
	return false
}

func findChunkData(buf []byte, fourcc string) []byte {
	if len(buf) < 12 {
		return nil
	}
	pos := 12
	for pos+8 <= len(buf) {
		if string(buf[pos:pos+4]) == fourcc {
			clen := int(binary.LittleEndian.Uint32(buf[pos+4 : pos+8]))
			if pos+8+clen > len(buf) {
				return nil
			}
			return buf[pos+8 : pos+8+clen]
		}
		clen := int(binary.LittleEndian.Uint32(buf[pos+4 : pos+8]))
		if clen%2 == 1 {
			clen++
		}
		pos += 8 + clen
	}
	return nil
}

// findBox reports whether an ISO BMFF box with the given type exists at a
// valid box-header position.
func findBox(buf []byte, typ string) bool {
	pos := 0
	for pos+8 <= len(buf) {
		size := int64(binary.BigEndian.Uint32(buf[pos : pos+4]))
		t := string(buf[pos+4 : pos+8])
		hdr := 8
		switch size {
		case 0:
			size = int64(len(buf) - pos)
		case 1:
			if pos+16 > len(buf) {
				return false
			}
			size = int64(binary.BigEndian.Uint64(buf[pos+8 : pos+16]))
			hdr = 16
		}
		if size < int64(hdr) || pos+int(size) > len(buf) {
			return false
		}
		if t == typ {
			return true
		}
		pos += int(size)
	}
	return false
}
