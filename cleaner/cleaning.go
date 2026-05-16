package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// ---------------------------------------------------------------------------
// Magic bytes (kept here so the cleaner is self-contained — mirrors detector)
// ---------------------------------------------------------------------------

var (
	magicPNG   = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	magicJPEG  = []byte{0xFF, 0xD8, 0xFF}
	magicGIF   = []byte("GIF8")
	magicRIFF  = []byte("RIFF")
	magicWebP  = []byte("WEBP")
	magicTIFF1 = []byte{0x49, 0x49, 0x2A, 0x00}
	magicTIFF2 = []byte{0x4D, 0x4D, 0x00, 0x2A}
)

var isobmffBrands = map[string]bool{
	"heic": true, "heix": true, "hevc": true, "hevx": true,
	"heim": true, "heis": true, "hevm": true, "hevs": true,
	"mif1": true, "msf1": true, "avif": true, "avis": true,
}

// detectFileType identifies the container format from leading bytes.
// Mirrors the detector's logic so the two stay in sync.
func detectFileType(data []byte) string {
	switch {
	case bytes.HasPrefix(data, magicPNG):
		return "png"
	case bytes.HasPrefix(data, magicJPEG):
		return "jpeg"
	case bytes.HasPrefix(data, magicGIF):
		return "gif"
	case len(data) >= 12 && bytes.HasPrefix(data, magicRIFF) && bytes.Equal(data[8:12], magicWebP):
		return "webp"
	case bytes.HasPrefix(data, magicTIFF1) || bytes.HasPrefix(data, magicTIFF2):
		return "tiff"
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		if isobmffBrands[string(data[8:12])] {
			return classifyISOBrand(string(data[8:12]))
		}
		if len(data) >= 32 {
			for off := 16; off+4 <= 32 && off+4 <= len(data); off += 4 {
				if isobmffBrands[string(data[off:off+4])] {
					return classifyISOBrand(string(data[off : off+4]))
				}
			}
		}
	}
	return "unknown"
}

func classifyISOBrand(brand string) string {
	switch brand {
	case "avif", "avis":
		return "avif"
	case "mif1", "msf1":
		return "heif"
	default:
		return "heic"
	}
}

// ---------------------------------------------------------------------------
// CleanReport — structured output instead of []string
// ---------------------------------------------------------------------------

// RemovedItem describes one piece of metadata that was stripped.
type RemovedItem struct {
	Kind   string // "PNG chunk", "JPEG APP segment", "WebP chunk", ...
	Name   string // chunk type / marker hex / etc.
	Offset int    // file offset in the original input
	Size   int    // payload size in bytes
	Reason string // why it was removed
}

// CleanReport summarizes what a single cleaning pass did.
type CleanReport struct {
	FileType   string
	InputSize  int
	OutputSize int
	Removed    []RemovedItem
}

// BytesSaved returns the number of bytes removed.
func (r *CleanReport) BytesSaved() int { return r.InputSize - r.OutputSize }

// add appends a removal record. Recording is unconditional; the CLI
// decides whether to display the full list.
func (r *CleanReport) add(kind, name string, offset, size int, reason string) {
	r.Removed = append(r.Removed, RemovedItem{
		Kind: kind, Name: name, Offset: offset, Size: size, Reason: reason,
	})
}

// ---------------------------------------------------------------------------
// Top-level dispatcher
// ---------------------------------------------------------------------------

// Clean dispatches to the format-specific cleaner.
// stripAll: remove all ancillary/optional metadata, not just AI-related.
// The returned CleanReport always lists every removed item with its
// offset and reason; the caller decides what to display.
func Clean(data []byte, stripAll bool) ([]byte, *CleanReport, error) {
	ft := detectFileType(data)
	report := &CleanReport{FileType: ft, InputSize: len(data)}

	var out []byte
	var err error
	switch ft {
	case "png":
		out, err = cleanPNG(data, stripAll, report)
	case "jpeg":
		out, err = cleanJPEG(data, stripAll, report)
	case "webp":
		out, err = cleanWebP(data, stripAll, report)
	case "heic", "heif", "avif":
		out, err = cleanISOBMFF(data, stripAll, report)
	case "tiff":
		out, err = cleanTIFF(data, stripAll, report)
	case "gif":
		// GIF carries virtually no AI metadata containers we track.
		// Detection is filename-only. Pass through unchanged.
		out = data
	default:
		err = fmt.Errorf("unsupported file type: %s", ft)
	}

	if err != nil {
		return nil, report, err
	}
	report.OutputSize = len(out)
	return out, report, nil
}

// ---------------------------------------------------------------------------
// PNG
// ---------------------------------------------------------------------------

// PNG chunks the detector reads. The cleaner removes exactly these in
// default mode, and removes all non-critical chunks in strip-all mode.
// iCCP is intentionally NOT here: ICC profiles are needed for correct
// color rendering and the detector does not parse them for AI signals.
// Users who want to scrub ICC too can pass -strip-all.
var pngAIChunks = map[string]string{
	"caBX": "C2PA Content Credentials (JUMBF)",
	"eXIf": "EXIF metadata",
	"tEXt": "PNG text chunk (may carry SD/ComfyUI/NovelAI parameters)",
	"zTXt": "PNG compressed text chunk",
	"iTXt": "PNG international text chunk (may carry XMP)",
}

// pngCriticalChunks are the chunks that must be preserved for the image
// to render. (Per the PNG spec: chunk types whose first letter is
// uppercase are critical; PLTE/IHDR/IDAT/IEND specifically must be kept.)
var pngCriticalChunks = map[string]bool{
	"IHDR": true, "PLTE": true, "IDAT": true, "IEND": true,
}

// pngSafeAncillary lists ancillary chunks we keep in default mode because
// they affect rendering and don't carry AI fingerprints.
var pngSafeAncillary = map[string]bool{
	"tRNS": true, "cHRM": true, "gAMA": true, "sBIT": true,
	"sRGB": true, "bKGD": true, "hIST": true, "pHYs": true,
	"sPLT": true, "tIME": true, "iCCP": true,
	"acTL": true, "fcTL": true, "fdAT": true,
}

func cleanPNG(data []byte, stripAll bool, report *CleanReport) ([]byte, error) {
	if !bytes.HasPrefix(data, magicPNG) {
		return nil, fmt.Errorf("not a valid PNG")
	}
	if len(data) < 8 {
		return nil, fmt.Errorf("PNG too short")
	}

	// Single allocation: output cannot exceed input size.
	out := make([]byte, 0, len(data))
	out = append(out, data[:8]...) // signature

	pos := 8
	for pos+12 <= len(data) {
		chunkLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		if chunkLen < 0 || pos+12+chunkLen > len(data) {
			return nil, fmt.Errorf("truncated PNG chunk at offset 0x%X", pos)
		}
		chunkType := string(data[pos+4 : pos+8])
		chunkEnd := pos + 12 + chunkLen // length(4) + type(4) + data + crc(4)

		keep := shouldKeepPNGChunk(chunkType, stripAll)
		if keep {
			out = append(out, data[pos:chunkEnd]...)
		} else {
			reason := pngAIChunks[chunkType]
			if reason == "" {
				reason = "non-essential ancillary chunk"
			}
			report.add("PNG chunk", chunkType, pos, chunkLen, reason)
		}

		pos = chunkEnd
		if chunkType == "IEND" {
			break
		}
	}

	// Append any trailing bytes after IEND (rare but valid for some tools).
	// We deliberately drop them — they're a known place to hide metadata.
	return out, nil
}

func shouldKeepPNGChunk(chunkType string, stripAll bool) bool {
	if pngCriticalChunks[chunkType] {
		return true
	}
	if _, isAI := pngAIChunks[chunkType]; isAI {
		return false // always strip these
	}
	if stripAll {
		return false // remove every other ancillary chunk
	}
	if pngSafeAncillary[chunkType] {
		return true
	}
	// Unknown ancillary chunk: drop in stripAll, keep otherwise.
	// (Unknown chunks have been a vector for steganographic payloads;
	// callers who care should use -strip-all.)
	return true
}

// ---------------------------------------------------------------------------
// JPEG
// ---------------------------------------------------------------------------

// JPEG markers that carry AI metadata the detector reads.
const (
	markerSOI   = 0xD8
	markerEOI   = 0xD9
	markerSOS   = 0xDA
	markerAPP0  = 0xE0
	markerAPP1  = 0xE1
	markerAPP2  = 0xE2
	markerAPP11 = 0xEB
	markerAPP13 = 0xED
	markerCOM   = 0xFE
)

// XMP namespace prefixes — main packet and Adobe's Extended XMP scheme.
var (
	jpegEXIFSig      = []byte("Exif\x00\x00")
	jpegXMPSig       = []byte("http://ns.adobe.com/xap/1.0/\x00")
	jpegXMPExtSig    = []byte("http://ns.adobe.com/xmp/extension/\x00")
	jpegC2PASig      = []byte{0x4A, 0x50} // "JP" — APP11 Common Identifier for JUMBF
	jpegPhotoshopSig = []byte("Photoshop 3.0\x00")
	jpegICCSig       = []byte("ICC_PROFILE\x00")
)

func cleanJPEG(data []byte, stripAll bool, report *CleanReport) ([]byte, error) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != markerSOI {
		return nil, fmt.Errorf("not a valid JPEG")
	}

	out := make([]byte, 0, len(data))
	out = append(out, data[0], data[1]) // SOI

	pos := 2
	for pos < len(data)-1 {
		// Skip fill bytes (multiple 0xFF in a row are legal padding).
		if data[pos] != 0xFF {
			pos++
			continue
		}
		// Walk past any 0xFF padding to find the actual marker byte.
		mp := pos + 1
		for mp < len(data) && data[mp] == 0xFF {
			mp++
		}
		if mp >= len(data) {
			break
		}
		marker := data[mp]

		// Standalone markers without length payload.
		switch {
		case marker == 0x00 || marker == 0x01:
			pos = mp + 1
			continue
		case marker >= 0xD0 && marker <= 0xD7: // RST0..RST7
			out = append(out, 0xFF, marker)
			pos = mp + 1
			continue
		case marker == markerSOS:
			// SOS begins the scan; copy SOS marker + everything to EOI.
			// We trust the encoder didn't put metadata inside compressed data.
			out = append(out, data[pos:]...)
			return out, nil
		case marker == markerEOI:
			out = append(out, 0xFF, markerEOI)
			pos = mp + 1
			continue
		}

		// Marker with a length-prefixed segment.
		if mp+3 >= len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[mp+1 : mp+3]))
		if segLen < 2 {
			return nil, fmt.Errorf("invalid JPEG segment length at 0x%X", mp)
		}
		segStart := pos           // includes leading 0xFF
		segEnd := mp + 1 + segLen // marker byte + length field length
		if segEnd > len(data) {
			return nil, fmt.Errorf("truncated JPEG segment at 0x%X", mp)
		}
		payload := data[mp+3 : segEnd] // segment payload after marker + length

		keep, reason := shouldKeepJPEGSegment(marker, payload, stripAll)
		if keep {
			out = append(out, data[segStart:segEnd]...)
		} else {
			report.add("JPEG APP segment",
				fmt.Sprintf("0xFF%02X", marker),
				segStart, segEnd-segStart, reason)
		}
		pos = segEnd
	}

	return out, nil
}

// shouldKeepJPEGSegment decides per-segment retention. It inspects the
// payload prefix to discriminate between AI-relevant APP segments and
// rendering-relevant ones (e.g. APP0 JFIF, APP2 ICC profile).
func shouldKeepJPEGSegment(marker byte, payload []byte, stripAll bool) (bool, string) {
	// APP markers occupy 0xE0..0xEF; everything else (DQT, DHT, SOFn, COM, etc.)
	// is either structural or comment-only.
	if marker < markerAPP0 || marker > 0xEF {
		// Drop comments in strip-all mode; otherwise keep structural markers.
		if marker == markerCOM && stripAll {
			return false, "JPEG comment (strip-all)"
		}
		return true, ""
	}

	if stripAll {
		return false, fmt.Sprintf("strip-all: APP%d segment", marker-markerAPP0)
	}

	switch marker {
	case markerAPP1:
		switch {
		case bytes.HasPrefix(payload, jpegEXIFSig):
			return false, "APP1 EXIF metadata"
		case bytes.HasPrefix(payload, jpegXMPSig):
			return false, "APP1 XMP packet (xap namespace)"
		case bytes.HasPrefix(payload, jpegXMPExtSig):
			return false, "APP1 Extended XMP"
		}
	case markerAPP11:
		if len(payload) >= 2 && bytes.HasPrefix(payload, jpegC2PASig) {
			return false, "APP11 C2PA JUMBF manifest"
		}
	case markerAPP13:
		// APP13 carries Photoshop IRB blocks which include IPTC IIM and
		// often the IPTC DigitalSourceType the detector reads.
		if bytes.HasPrefix(payload, jpegPhotoshopSig) {
			return false, "APP13 Photoshop/IPTC metadata"
		}
	}

	// Keep APP0 (JFIF), APP2 (ICC profile in default mode), etc.
	return true, ""
}

// ---------------------------------------------------------------------------
// WebP
// ---------------------------------------------------------------------------

// WebP RIFF chunk FourCCs the detector reads.
var webpAIChunks = map[string]string{
	"EXIF": "WebP EXIF chunk",
	"XMP ": "WebP XMP chunk",
	"JUMB": "WebP C2PA JUMBF chunk",
}

// WebP chunks we keep in default mode (image data + ICC).
var webpKeepDefault = map[string]bool{
	"VP8 ": true, "VP8L": true, "VP8X": true,
	"ANIM": true, "ANMF": true, "ALPH": true,
	"ICCP": true, // keep ICC in default mode; strip-all removes it
}

func cleanWebP(data []byte, stripAll bool, report *CleanReport) ([]byte, error) {
	if len(data) < 12 || !bytes.HasPrefix(data, magicRIFF) || !bytes.Equal(data[8:12], magicWebP) {
		return nil, fmt.Errorf("not a valid WebP")
	}

	// Output buffer: RIFF header (12) + filtered chunks.
	// We rewrite the RIFF size field at the end.
	out := make([]byte, 0, len(data))
	out = append(out, data[:12]...) // "RIFF" + size placeholder + "WEBP"

	pos := 12
	for pos+8 <= len(data) {
		fourcc := string(data[pos : pos+4])
		chunkLen := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		if chunkLen < 0 || pos+8+chunkLen > len(data) {
			return nil, fmt.Errorf("truncated WebP chunk %q at 0x%X", fourcc, pos)
		}
		// RIFF chunks are padded to even length.
		paddedLen := chunkLen
		if paddedLen%2 == 1 {
			paddedLen++
		}
		chunkEnd := pos + 8 + paddedLen
		if chunkEnd > len(data) {
			chunkEnd = len(data) // tolerate missing pad byte at EOF
		}

		keep := shouldKeepWebPChunk(fourcc, stripAll)
		if keep {
			out = append(out, data[pos:chunkEnd]...)
		} else {
			reason := webpAIChunks[fourcc]
			if reason == "" {
				reason = "non-essential chunk"
			}
			report.add("WebP chunk", fourcc, pos, chunkLen, reason)
		}
		pos = chunkEnd
	}

	// Fix up RIFF size: everything after the 8-byte RIFF header.
	riffSize := uint32(len(out) - 8)
	binary.LittleEndian.PutUint32(out[4:8], riffSize)

	// Important: if we stripped EXIF/XMP, also clear the VP8X feature flag
	// bits that advertise those chunks, otherwise some decoders will warn.
	clearVP8XFlags(out)

	return out, nil
}

func shouldKeepWebPChunk(fourcc string, stripAll bool) bool {
	// Always drop AI-relevant metadata chunks.
	if _, isAI := webpAIChunks[fourcc]; isAI {
		return false
	}
	// In strip-all mode keep only image-data chunks (no ICCP, no unknowns).
	if stripAll {
		return webpKeepDefault[fourcc] && fourcc != "ICCP"
	}
	// Default mode: keep image-data + ICCP, also keep any unrecognized
	// chunks (forward compatibility with future codec extensions).
	return true
}

// clearVP8XFlags clears the EXIF/XMP/ICCP/ANIM advertise bits in the VP8X
// chunk after we've removed the corresponding chunks. The VP8X header
// layout: 4 bytes flags, 3 bytes canvas-width-1, 3 bytes canvas-height-1.
// Per WebP spec, flag bits in the first byte (LSB-first reading):
//
//	0x02 Animation, 0x04 XMP, 0x08 EXIF, 0x10 Alpha, 0x20 ICC profile.
func clearVP8XFlags(buf []byte) {
	// Find VP8X chunk in the filtered output.
	pos := 12
	for pos+8 <= len(buf) {
		fourcc := string(buf[pos : pos+4])
		chunkLen := int(binary.LittleEndian.Uint32(buf[pos+4 : pos+8]))
		if fourcc == "VP8X" && chunkLen >= 10 && pos+8+10 <= len(buf) {
			flags := buf[pos+8]
			// Build a set of FourCCs that still exist in output.
			present := scanWebPFourCCs(buf)
			if !present["EXIF"] {
				flags &^= 0x08 // bit 3
			}
			if !present["XMP "] {
				flags &^= 0x04 // bit 2 (per spec)
			}
			if !present["ICCP"] {
				flags &^= 0x20 // bit 5
			}
			buf[pos+8] = flags
			return
		}
		paddedLen := chunkLen
		if paddedLen%2 == 1 {
			paddedLen++
		}
		pos += 8 + paddedLen
	}
}

func scanWebPFourCCs(buf []byte) map[string]bool {
	present := map[string]bool{}
	pos := 12
	for pos+8 <= len(buf) {
		fourcc := string(buf[pos : pos+4])
		present[fourcc] = true
		chunkLen := int(binary.LittleEndian.Uint32(buf[pos+4 : pos+8]))
		paddedLen := chunkLen
		if paddedLen%2 == 1 {
			paddedLen++
		}
		pos += 8 + paddedLen
	}
	return present
}

// ---------------------------------------------------------------------------
// ISO BMFF (HEIC / HEIF / AVIF)
// ---------------------------------------------------------------------------

// ISO BMFF stores metadata in two places we care about:
//   1. Top-level "jumb" box (modern C2PA carrier).
//   2. The "meta" box, which contains Exif/XMP via iinf/iloc indirection.
//
// Fully reconstructing meta is invasive (we'd need to renumber items and
// rewrite iloc offsets). Instead we replace these boxes with a "free" box
// of the same size — preserving all subsequent file offsets while
// neutering the metadata. Decoders ignore free boxes.

func cleanISOBMFF(data []byte, stripAll bool, report *CleanReport) ([]byte, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("ISO BMFF too short")
	}

	// Work on a copy — we mutate box headers in place.
	out := make([]byte, len(data))
	copy(out, data)

	pos := 0
	for pos+8 <= len(out) {
		size := int64(binary.BigEndian.Uint32(out[pos : pos+4]))
		typ := string(out[pos+4 : pos+8])
		hdrLen := 8
		switch size {
		case 0:
			size = int64(len(out) - pos)
		case 1:
			if pos+16 > len(out) {
				break
			}
			size = int64(binary.BigEndian.Uint64(out[pos+8 : pos+16]))
			hdrLen = 16
		}
		if size < int64(hdrLen) || pos+int(size) > len(out) {
			break
		}

		shouldNeuter := false
		var reason string
		switch typ {
		case "jumb":
			shouldNeuter = true
			reason = "ISO BMFF top-level C2PA JUMBF box"
		case "meta":
			// meta box carries EXIF + XMP indirection; strip in default mode
			// because the detector reads it.
			shouldNeuter = true
			reason = "ISO BMFF meta box (EXIF/XMP container)"
		case "uuid":
			// uuid boxes commonly carry XMP under a well-known UUID.
			if pos+24 <= len(out) {
				shouldNeuter = isXMPUUID(out[pos+hdrLen : pos+hdrLen+16])
				reason = "ISO BMFF uuid XMP box"
			}
		}

		if !shouldNeuter && stripAll {
			switch typ {
			case "udta", "iprp", "sinf":
				shouldNeuter = true
				reason = "strip-all: " + typ + " box"
			}
		}

		if shouldNeuter {
			report.add("ISO BMFF box", typ, pos, int(size), reason)
			neuterBoxToFree(out[pos:pos+int(size)], hdrLen)
		}

		pos += int(size)
	}

	return out, nil
}

// neuterBoxToFree rewrites a box's type to "free" and zeroes its payload
// in place. Size is preserved, so all downstream offsets stay valid.
func neuterBoxToFree(box []byte, hdrLen int) {
	if len(box) < 8 {
		return
	}
	copy(box[4:8], []byte("free"))
	// Zero the payload (after the header).
	for i := hdrLen; i < len(box); i++ {
		box[i] = 0
	}
}

// xmpUUID is the well-known UUID for XMP in ISO BMFF uuid boxes.
var xmpUUID = []byte{
	0xBE, 0x7A, 0xCF, 0xCB, 0x97, 0xA9, 0x42, 0xE8,
	0x9C, 0x71, 0x99, 0x94, 0x91, 0xE3, 0xAF, 0xAC,
}

func isXMPUUID(b []byte) bool {
	return len(b) >= 16 && bytes.Equal(b[:16], xmpUUID)
}

// ---------------------------------------------------------------------------
// TIFF
// ---------------------------------------------------------------------------

// TIFF cleaning is the trickiest format because tags reference values by
// offset and removing tags invalidates downstream offsets. We take a
// conservative approach: rewrite IFD0 with offending tags removed and
// values inlined where possible.
//
// Tags removed in default mode (matches detector's exifTagNames):
//   0x010F Make, 0x0110 Model, 0x0131 Software, 0x013B Artist,
//   0x013C HostComputer, 0x8298 Copyright,
//   0x9286 UserComment (in ExifIFD),
//   0xA433 LensMake, 0xA434 LensModel, 0xA431 BodySerialNumber,
//   0x8769 ExifIFD pointer (drops the whole sub-IFD).

var tiffAITags = map[uint16]string{
	0x010F: "Make",
	0x0110: "Model",
	0x0131: "Software",
	0x013B: "Artist",
	0x013C: "HostComputer",
	0x8298: "Copyright",
	0x8769: "ExifIFD pointer (and its entire sub-IFD)",
	0x8825: "GPSIFD pointer",
}

// tiffTypeSize returns the size in bytes of one element of a TIFF data type,
// or 0 for unknown types. Per TIFF 6.0 spec:
//
//	1 BYTE, 2 ASCII, 3 SHORT, 4 LONG, 5 RATIONAL,
//	6 SBYTE, 7 UNDEFINED, 8 SSHORT, 9 SLONG, 10 SRATIONAL,
//	11 FLOAT, 12 DOUBLE
func tiffTypeSize(typ uint16) int {
	switch typ {
	case 1, 2, 6, 7:
		return 1
	case 3, 8:
		return 2
	case 4, 9, 11:
		return 4
	case 5, 10, 12:
		return 8
	}
	return 0
}

func cleanTIFF(data []byte, stripAll bool, report *CleanReport) ([]byte, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("TIFF too short")
	}
	var bo binary.ByteOrder
	switch string(data[0:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return nil, fmt.Errorf("invalid TIFF byte order")
	}
	if bo.Uint16(data[2:4]) != 0x002A {
		return nil, fmt.Errorf("invalid TIFF magic")
	}
	ifd0Off := int(bo.Uint32(data[4:8]))
	if ifd0Off < 8 || ifd0Off+2 > len(data) {
		return nil, fmt.Errorf("invalid IFD0 offset")
	}

	// Copy the file and rewrite IFD0 with offending entries dropped.
	out := make([]byte, len(data))
	copy(out, data)

	n := int(bo.Uint16(out[ifd0Off : ifd0Off+2]))
	if ifd0Off+2+n*12+4 > len(out) {
		return nil, fmt.Errorf("truncated IFD0")
	}

	// Walk entries; build a kept-entries slice and zero out external
	// value blocks referenced by dropped entries.
	kept := make([]byte, 0, n*12)
	for i := 0; i < n; i++ {
		entryOff := ifd0Off + 2 + i*12
		tag := bo.Uint16(out[entryOff : entryOff+2])
		typ := bo.Uint16(out[entryOff+2 : entryOff+4])
		count := int(bo.Uint32(out[entryOff+4 : entryOff+8]))

		drop := false
		var reason string
		if _, isAI := tiffAITags[tag]; isAI {
			drop = true
			reason = "TIFF tag " + tiffAITags[tag]
		} else if stripAll {
			drop = true
			reason = "strip-all: TIFF tag"
		}

		if drop {
			// Zero the value bytes if they live outside the entry slot.
			// TIFF inlines values <=4 bytes in the value/offset field;
			// larger values live elsewhere at the offset stored there.
			typeSize := tiffTypeSize(typ)
			total := count * typeSize
			if typeSize > 0 && total > 4 {
				vo := int(bo.Uint32(out[entryOff+8 : entryOff+12]))
				if vo >= 0 && vo+total <= len(out) {
					for j := vo; j < vo+total; j++ {
						out[j] = 0
					}
				}
			}
			report.add("TIFF tag", fmt.Sprintf("0x%04X", tag), entryOff, 12, reason)
			continue
		}
		kept = append(kept, out[entryOff:entryOff+12]...)
	}

	// Rewrite IFD0: new count + kept entries + next-IFD pointer (0).
	// We zero out the old entry area and any values that were referenced
	// only by removed tags. A correct implementation would garbage-collect
	// unreferenced value blocks; we settle for zeroing IFD entry slots,
	// which is enough to defeat the detector.
	newCount := len(kept) / 12
	bo.PutUint16(out[ifd0Off:ifd0Off+2], uint16(newCount))
	copy(out[ifd0Off+2:], kept)
	// Zero the slots vacated by dropped entries.
	zStart := ifd0Off + 2 + len(kept)
	zEnd := ifd0Off + 2 + n*12
	for i := zStart; i < zEnd; i++ {
		out[i] = 0
	}
	// Next-IFD pointer: set to 0 to terminate the chain (keeps things simple).
	if zEnd+4 <= len(out) {
		bo.PutUint32(out[zEnd:zEnd+4], 0)
	}

	return out, nil
}

// ---------------------------------------------------------------------------
// End of cleaning.go
// ---------------------------------------------------------------------------
