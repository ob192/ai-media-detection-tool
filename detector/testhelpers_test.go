// Helper to generate test PNG/JPEG/WebP/HEIC files with controllable metadata.
package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
)

// ---------------------------------------------------------------------------
// PNG builders
// ---------------------------------------------------------------------------

func buildPNG(extra []pngChunk) []byte {
	var buf bytes.Buffer
	buf.Write(magicPNG)

	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 1)
	binary.BigEndian.PutUint32(ihdr[4:], 1)
	ihdr[8] = 8
	writeChunk(&buf, "IHDR", ihdr)

	for _, c := range extra {
		writeChunk(&buf, c.kind, c.data)
	}

	var idat bytes.Buffer
	zw := zlib.NewWriter(&idat)
	zw.Write([]byte{0, 0})
	zw.Close()
	writeChunk(&buf, "IDAT", idat.Bytes())
	writeChunk(&buf, "IEND", nil)
	return buf.Bytes()
}

type pngChunk struct {
	kind string
	data []byte
}

func writeChunk(buf *bytes.Buffer, kind string, data []byte) {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
	buf.Write(lenBuf[:])
	header := []byte(kind)
	buf.Write(header)
	buf.Write(data)
	crc := crc32.NewIEEE()
	crc.Write(header)
	crc.Write(data)
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
	buf.Write(crcBuf[:])
}

func textChunk(keyword, text string) pngChunk {
	d := append([]byte(keyword), 0)
	d = append(d, []byte(text)...)
	return pngChunk{"tEXt", d}
}

func itxtChunk(keyword, text string) pngChunk {
	d := []byte(keyword)
	d = append(d, 0, 0, 0, 0, 0)
	d = append(d, []byte(text)...)
	return pngChunk{"iTXt", d}
}

func cabxChunk(jumbf []byte) pngChunk {
	return pngChunk{"caBX", jumbf}
}

func exifChunk(tiff []byte) pngChunk {
	return pngChunk{"eXIf", tiff}
}

// ---------------------------------------------------------------------------
// EXIF builder
// ---------------------------------------------------------------------------

func buildEXIF(software string) []byte {
	val := []byte(software + "\x00")
	var buf bytes.Buffer
	buf.WriteString("II")
	binary.Write(&buf, binary.LittleEndian, uint16(0x002A))
	binary.Write(&buf, binary.LittleEndian, uint32(8))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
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

// ---------------------------------------------------------------------------
// XMP / JUMBF builders
// ---------------------------------------------------------------------------

func buildXMPPacket(body string) []byte {
	return []byte(`<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>` +
		`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		body +
		`</rdf:RDF></x:xmpmeta><?xpacket end="w"?>`)
}

// buildFakeC2PAJUMBF builds a minimal but structurally valid JUMBF tree
// with a c2pa superbox containing a claim and (optionally) an AI assertion.
func buildFakeC2PAJUMBF(generator string, aiAssertion bool) []byte {
	claimCBOR := buildClaimCBOR(generator)
	claimBox := buildJUMBFBox("cbor", claimCBOR)
	claimSuper := buildJUMBFSuper("c2pa.claim", nil, claimBox)

	children := claimSuper

	if aiAssertion {
		emptyCBOR := []byte{0xA0} // CBOR empty map
		assertionLeaf := buildJUMBFBox("cbor", emptyCBOR)
		aiAssert := buildJUMBFSuper("c2pa.ai_generated", nil, assertionLeaf)
		assertionStore := buildJUMBFSuper("c2pa.assertions", nil, aiAssert)
		children = append(children, assertionStore...)
	}

	manifest := buildJUMBFSuper("urn:c2pa:00000000-0000-0000-0000-000000000000", nil, children)
	manifestStore := buildJUMBFSuper("c2pa", nil, manifest)
	return manifestStore
}

func buildClaimCBOR(generator string) []byte {
	// Map(1) { "claim_generator": <text-string generator> }
	var b bytes.Buffer
	b.WriteByte(0xA1) // map(1)
	writeCBORText(&b, "claim_generator")
	writeCBORText(&b, generator)
	return b.Bytes()
}

func writeCBORText(b *bytes.Buffer, s string) {
	n := len(s)
	switch {
	case n <= 23:
		b.WriteByte(byte(0x60 | n))
	case n <= 0xFF:
		b.WriteByte(0x78)
		b.WriteByte(byte(n))
	case n <= 0xFFFF:
		b.WriteByte(0x79)
		binary.Write(b, binary.BigEndian, uint16(n))
	default:
		b.WriteByte(0x7A)
		binary.Write(b, binary.BigEndian, uint32(n))
	}
	b.WriteString(s)
}

// buildJUMBFBox builds one content box (not a superbox): LBox + TBox + payload.
// Used for "cbor", "json" leaf boxes that go inside a jumb superbox.
func buildJUMBFBox(contentType string, payload []byte) []byte {
	contentLen := uint32(8 + len(payload))
	var content bytes.Buffer
	binary.Write(&content, binary.BigEndian, contentLen)
	content.WriteString(contentType)
	content.Write(payload)
	return content.Bytes()
}

// buildJUMBFSuper builds a jumb superbox with a jumd description carrying
// the given label, plus the given child boxes concatenated as content.
//
// Layout:
//
//	jumb superbox: LBox(4) | "jumb" | jumd box | children
//	jumd box:      LBox(4) | "jumd" | UUID(16) | toggles(1) | label\0
func buildJUMBFSuper(label string, uuid []byte, children []byte) []byte {
	if len(uuid) != 16 {
		uuid = make([]byte, 16)
	}
	// jumd payload: UUID + toggles + null-terminated label.
	var jumd bytes.Buffer
	jumd.Write(uuid)
	jumd.WriteByte(0x01) // toggles: bit 0 (label-present) only
	jumd.WriteString(label)
	jumd.WriteByte(0)

	jumdSize := uint32(8 + jumd.Len())
	var jumdBox bytes.Buffer
	binary.Write(&jumdBox, binary.BigEndian, jumdSize)
	jumdBox.WriteString("jumd")
	jumdBox.Write(jumd.Bytes())

	body := append(jumdBox.Bytes(), children...)
	totalSize := uint32(8 + len(body))
	var super bytes.Buffer
	binary.Write(&super, binary.BigEndian, totalSize)
	super.WriteString("jumb")
	super.Write(body)
	return super.Bytes()
}

// ---------------------------------------------------------------------------
// JPEG builder — minimal valid JPEG carrying APP1/APP11 segments
// ---------------------------------------------------------------------------

func buildJPEG(segments []jpegSegment) []byte {
	var buf bytes.Buffer
	// SOI
	buf.Write([]byte{0xFF, 0xD8})
	for _, s := range segments {
		buf.Write([]byte{0xFF, s.marker})
		var lenBuf [2]byte
		binary.BigEndian.PutUint16(lenBuf[:], uint16(len(s.data)+2))
		buf.Write(lenBuf[:])
		buf.Write(s.data)
	}
	// Minimal SOS + EOI to make the file structurally complete.
	buf.Write([]byte{0xFF, 0xDA, 0x00, 0x02})
	buf.Write([]byte{0xFF, 0xD9})
	return buf.Bytes()
}

type jpegSegment struct {
	marker byte
	data   []byte
}

func jpegAPP1EXIF(tiff []byte) jpegSegment {
	d := append([]byte("Exif\x00\x00"), tiff...)
	return jpegSegment{0xE1, d}
}

func jpegAPP1XMP(packet []byte) jpegSegment {
	d := append([]byte("http://ns.adobe.com/xap/1.0/\x00"), packet...)
	return jpegSegment{0xE1, d}
}

// ---------------------------------------------------------------------------
// WebP builder
// ---------------------------------------------------------------------------

func buildWebP(chunks []webpChunk) []byte {
	var inner bytes.Buffer
	inner.WriteString("WEBP")
	for _, c := range chunks {
		inner.WriteString(c.fourcc)
		var lenBuf [4]byte
		binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(c.data)))
		inner.Write(lenBuf[:])
		inner.Write(c.data)
		if len(c.data)%2 == 1 {
			inner.WriteByte(0)
		}
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(inner.Len()))
	out.Write(lenBuf[:])
	out.Write(inner.Bytes())
	return out.Bytes()
}

type webpChunk struct {
	fourcc string
	data   []byte
}
