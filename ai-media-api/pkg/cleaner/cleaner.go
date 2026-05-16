// Package cleaner wraps the aimetaclean logic as an importable library.
package cleaner

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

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

// RemovedItem describes one piece of metadata that was stripped.
type RemovedItem struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Offset int    `json:"offset"`
	Size   int    `json:"size"`
	Reason string `json:"reason"`
}

// CleanReport summarizes what a single cleaning pass did.
type CleanReport struct {
	FileType   string        `json:"file_type"`
	InputSize  int           `json:"input_size"`
	OutputSize int           `json:"output_size"`
	BytesSaved int           `json:"bytes_saved"`
	Removed    []RemovedItem `json:"removed"`
}

func (r *CleanReport) bytesSaved() int { return r.InputSize - r.OutputSize }

func (r *CleanReport) add(kind, name string, offset, size int, reason string) {
	r.Removed = append(r.Removed, RemovedItem{Kind: kind, Name: name, Offset: offset, Size: size, Reason: reason})
}

// Clean strips AI-detection metadata from image bytes.
// stripAll removes all ancillary metadata, not just AI-related.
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
		out = data
	default:
		err = fmt.Errorf("unsupported file type: %s", ft)
	}

	if err != nil {
		return nil, report, err
	}
	report.OutputSize = len(out)
	report.BytesSaved = report.bytesSaved()
	return out, report, nil
}

// ---------------------------------------------------------------------------
// PNG
// ---------------------------------------------------------------------------

var pngAIChunks = map[string]string{
	"caBX": "C2PA Content Credentials (JUMBF)",
	"eXIf": "EXIF metadata",
	"tEXt": "PNG text chunk (may carry SD/ComfyUI/NovelAI parameters)",
	"zTXt": "PNG compressed text chunk",
	"iTXt": "PNG international text chunk (may carry XMP)",
}

var pngCriticalChunks = map[string]bool{
	"IHDR": true, "PLTE": true, "IDAT": true, "IEND": true,
}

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
	out := make([]byte, 0, len(data))
	out = append(out, data[:8]...)
	pos := 8
	for pos+12 <= len(data) {
		chunkLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		if chunkLen < 0 || pos+12+chunkLen > len(data) {
			return nil, fmt.Errorf("truncated PNG chunk at offset 0x%X", pos)
		}
		chunkType := string(data[pos+4 : pos+8])
		chunkEnd := pos + 12 + chunkLen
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
	return out, nil
}

func shouldKeepPNGChunk(chunkType string, stripAll bool) bool {
	if pngCriticalChunks[chunkType] {
		return true
	}
	if _, isAI := pngAIChunks[chunkType]; isAI {
		return false
	}
	if stripAll {
		return false
	}
	if pngSafeAncillary[chunkType] {
		return true
	}
	return true
}

// ---------------------------------------------------------------------------
// JPEG
// ---------------------------------------------------------------------------

const (
	markerSOI   = 0xD8
	markerEOI   = 0xD9
	markerSOS   = 0xDA
	markerAPP0  = 0xE0
	markerAPP1  = 0xE1
	markerAPP11 = 0xEB
	markerAPP13 = 0xED
	markerCOM   = 0xFE
)

var (
	jpegEXIFSig      = []byte("Exif\x00\x00")
	jpegXMPSig       = []byte("http://ns.adobe.com/xap/1.0/\x00")
	jpegXMPExtSig    = []byte("http://ns.adobe.com/xmp/extension/\x00")
	jpegC2PASig      = []byte{0x4A, 0x50}
	jpegPhotoshopSig = []byte("Photoshop 3.0\x00")
)

func cleanJPEG(data []byte, stripAll bool, report *CleanReport) ([]byte, error) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != markerSOI {
		return nil, fmt.Errorf("not a valid JPEG")
	}
	out := make([]byte, 0, len(data))
	out = append(out, data[0], data[1])
	pos := 2
	for pos < len(data)-1 {
		if data[pos] != 0xFF {
			pos++
			continue
		}
		mp := pos + 1
		for mp < len(data) && data[mp] == 0xFF {
			mp++
		}
		if mp >= len(data) {
			break
		}
		marker := data[mp]
		switch {
		case marker == 0x00 || marker == 0x01:
			pos = mp + 1
			continue
		case marker >= 0xD0 && marker <= 0xD7:
			out = append(out, 0xFF, marker)
			pos = mp + 1
			continue
		case marker == markerSOS:
			out = append(out, data[pos:]...)
			return out, nil
		case marker == markerEOI:
			out = append(out, 0xFF, markerEOI)
			pos = mp + 1
			continue
		}
		if mp+3 >= len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[mp+1 : mp+3]))
		if segLen < 2 {
			return nil, fmt.Errorf("invalid JPEG segment length at 0x%X", mp)
		}
		segStart := pos
		segEnd := mp + 1 + segLen
		if segEnd > len(data) {
			return nil, fmt.Errorf("truncated JPEG segment at 0x%X", mp)
		}
		payload := data[mp+3 : segEnd]
		keep, reason := shouldKeepJPEGSegment(marker, payload, stripAll)
		if keep {
			out = append(out, data[segStart:segEnd]...)
		} else {
			report.add("JPEG APP segment", fmt.Sprintf("0xFF%02X", marker), segStart, segEnd-segStart, reason)
		}
		pos = segEnd
	}
	return out, nil
}

func shouldKeepJPEGSegment(marker byte, payload []byte, stripAll bool) (bool, string) {
	if marker < markerAPP0 || marker > 0xEF {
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
		if bytes.HasPrefix(payload, jpegPhotoshopSig) {
			return false, "APP13 Photoshop/IPTC metadata"
		}
	}
	return true, ""
}

// ---------------------------------------------------------------------------
// WebP
// ---------------------------------------------------------------------------

var webpAIChunks = map[string]string{
	"EXIF": "WebP EXIF chunk",
	"XMP ": "WebP XMP chunk",
	"JUMB": "WebP C2PA JUMBF chunk",
}

var webpKeepDefault = map[string]bool{
	"VP8 ": true, "VP8L": true, "VP8X": true,
	"ANIM": true, "ANMF": true, "ALPH": true, "ICCP": true,
}

func cleanWebP(data []byte, stripAll bool, report *CleanReport) ([]byte, error) {
	if len(data) < 12 || !bytes.HasPrefix(data, magicRIFF) || !bytes.Equal(data[8:12], magicWebP) {
		return nil, fmt.Errorf("not a valid WebP")
	}
	out := make([]byte, 0, len(data))
	out = append(out, data[:12]...)
	pos := 12
	for pos+8 <= len(data) {
		fourcc := string(data[pos : pos+4])
		chunkLen := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		if chunkLen < 0 || pos+8+chunkLen > len(data) {
			return nil, fmt.Errorf("truncated WebP chunk %q at 0x%X", fourcc, pos)
		}
		paddedLen := chunkLen
		if paddedLen%2 == 1 {
			paddedLen++
		}
		chunkEnd := pos + 8 + paddedLen
		if chunkEnd > len(data) {
			chunkEnd = len(data)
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
	riffSize := uint32(len(out) - 8)
	binary.LittleEndian.PutUint32(out[4:8], riffSize)
	clearVP8XFlags(out)
	return out, nil
}

func shouldKeepWebPChunk(fourcc string, stripAll bool) bool {
	if _, isAI := webpAIChunks[fourcc]; isAI {
		return false
	}
	if stripAll {
		return webpKeepDefault[fourcc] && fourcc != "ICCP"
	}
	return true
}

func clearVP8XFlags(buf []byte) {
	pos := 12
	for pos+8 <= len(buf) {
		fourcc := string(buf[pos : pos+4])
		chunkLen := int(binary.LittleEndian.Uint32(buf[pos+4 : pos+8]))
		if fourcc == "VP8X" && chunkLen >= 10 && pos+8+10 <= len(buf) {
			flags := buf[pos+8]
			present := scanWebPFourCCs(buf)
			if !present["EXIF"] {
				flags &^= 0x08
			}
			if !present["XMP "] {
				flags &^= 0x04
			}
			if !present["ICCP"] {
				flags &^= 0x20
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
// ISO BMFF
// ---------------------------------------------------------------------------

func cleanISOBMFF(data []byte, stripAll bool, report *CleanReport) ([]byte, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("ISO BMFF too short")
	}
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
			shouldNeuter = true
			reason = "ISO BMFF meta box (EXIF/XMP container)"
		case "uuid":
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

func neuterBoxToFree(box []byte, hdrLen int) {
	if len(box) < 8 {
		return
	}
	copy(box[4:8], []byte("free"))
	for i := hdrLen; i < len(box); i++ {
		box[i] = 0
	}
}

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

var tiffAITags = map[uint16]string{
	0x010F: "Make", 0x0110: "Model", 0x0131: "Software",
	0x013B: "Artist", 0x013C: "HostComputer", 0x8298: "Copyright",
	0x8769: "ExifIFD pointer (and its entire sub-IFD)",
	0x8825: "GPSIFD pointer",
}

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
	out := make([]byte, len(data))
	copy(out, data)
	n := int(bo.Uint16(out[ifd0Off : ifd0Off+2]))
	if ifd0Off+2+n*12+4 > len(out) {
		return nil, fmt.Errorf("truncated IFD0")
	}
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
	newCount := len(kept) / 12
	bo.PutUint16(out[ifd0Off:ifd0Off+2], uint16(newCount))
	copy(out[ifd0Off+2:], kept)
	zStart := ifd0Off + 2 + len(kept)
	zEnd := ifd0Off + 2 + n*12
	for i := zStart; i < zEnd; i++ {
		out[i] = 0
	}
	if zEnd+4 <= len(out) {
		bo.PutUint32(out[zEnd:zEnd+4], 0)
	}
	return out, nil
}
