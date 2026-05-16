package main

import (
	"bytes"
	"encoding/binary"
)

// ParsedFile is the result of one container-level walk.  Detectors consume
// this structure instead of re-walking the file bytes, eliminating
// redundant work and giving each detector typed access to its data.
type ParsedFile struct {
	Data     []byte
	FileType string

	PNG     *PNGStructure
	JPEG    *JPEGStructure
	WebP    *WebPStructure
	ISOBMFF *ISOBMFFStructure
}

// ---------------------------------------------------------------------------
// PNG
// ---------------------------------------------------------------------------

type PNGChunk struct {
	Type    string
	Length  int
	Data    []byte
	Offset  int // absolute file offset of payload (after length+type)
	Index   int // index among all chunks
	TypeIdx int // index among chunks of same type
}

type PNGStructure struct {
	Chunks []PNGChunk
	ByType map[string][]int // chunk type -> indices into Chunks
}

// FindAll returns all chunks of a given type, preserving order.
func (p *PNGStructure) FindAll(typ string) []PNGChunk {
	if p == nil {
		return nil
	}
	idxs := p.ByType[typ]
	out := make([]PNGChunk, 0, len(idxs))
	for _, i := range idxs {
		out = append(out, p.Chunks[i])
	}
	return out
}

func parsePNG(data []byte) *PNGStructure {
	if !bytes.HasPrefix(data, magicPNG) {
		return nil
	}
	s := &PNGStructure{ByType: make(map[string][]int)}
	pos := 8
	typeCount := make(map[string]int)
	for pos+12 <= len(data) {
		chunkLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		if chunkLen < 0 || pos+12+chunkLen > len(data) {
			break
		}
		typ := string(data[pos+4 : pos+8])
		ds := pos + 8
		c := PNGChunk{
			Type:    typ,
			Length:  chunkLen,
			Data:    data[ds : ds+chunkLen],
			Offset:  ds,
			Index:   len(s.Chunks),
			TypeIdx: typeCount[typ],
		}
		typeCount[typ]++
		s.ByType[typ] = append(s.ByType[typ], len(s.Chunks))
		s.Chunks = append(s.Chunks, c)
		pos = ds + chunkLen + 4 // skip CRC
		if typ == "IEND" {
			break
		}
	}
	return s
}

// ---------------------------------------------------------------------------
// JPEG
// ---------------------------------------------------------------------------

type JPEGSegment struct {
	Marker byte
	Length int
	Data   []byte // segment body without marker+length
	Offset int    // absolute file offset of body
	SegNum int    // 1-based segment number
}

type JPEGStructure struct {
	Segments []JPEGSegment
	ByMarker map[byte][]int
}

// FindAll returns all segments matching marker (e.g. 0xE1 for APP1).
func (j *JPEGStructure) FindAll(marker byte) []JPEGSegment {
	if j == nil {
		return nil
	}
	idxs := j.ByMarker[marker]
	out := make([]JPEGSegment, 0, len(idxs))
	for _, i := range idxs {
		out = append(out, j.Segments[i])
	}
	return out
}

func parseJPEG(data []byte) *JPEGStructure {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil
	}
	s := &JPEGStructure{ByMarker: make(map[byte][]int)}
	pos := 2
	segNum := 0
	for pos < len(data)-1 {
		if data[pos] != 0xFF {
			pos++
			continue
		}
		marker := data[pos+1]
		// SOS / EOI end of metadata region.
		if marker == 0xDA || marker == 0xD9 {
			break
		}
		// Standalone markers without length: RSTn, TEM, NUL.
		if (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 || marker == 0x00 || marker == 0xFF {
			pos += 2
			continue
		}
		if pos+4 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if segLen < 2 || pos+2+segLen > len(data) {
			break
		}
		bodyStart := pos + 4
		bodyEnd := pos + 2 + segLen
		segNum++
		seg := JPEGSegment{
			Marker: marker,
			Length: segLen,
			Data:   data[bodyStart:bodyEnd],
			Offset: bodyStart,
			SegNum: segNum,
		}
		s.ByMarker[marker] = append(s.ByMarker[marker], len(s.Segments))
		s.Segments = append(s.Segments, seg)
		pos = bodyEnd
	}
	return s
}

// ---------------------------------------------------------------------------
// WebP (RIFF)
// ---------------------------------------------------------------------------

type WebPChunk struct {
	FourCC string
	Length int
	Data   []byte
	Offset int
}

type WebPStructure struct {
	Chunks []WebPChunk
	ByCC   map[string][]int
}

func (w *WebPStructure) Find(fourcc string) *WebPChunk {
	if w == nil {
		return nil
	}
	idxs := w.ByCC[fourcc]
	if len(idxs) == 0 {
		return nil
	}
	c := w.Chunks[idxs[0]]
	return &c
}

func parseWebP(data []byte) *WebPStructure {
	// RIFF header: "RIFF" + 4-byte LE size + "WEBP" + chunks
	if len(data) < 12 || !bytes.HasPrefix(data, magicRIFF) || !bytes.Equal(data[8:12], magicWebP) {
		return nil
	}
	s := &WebPStructure{ByCC: make(map[string][]int)}
	pos := 12
	for pos+8 <= len(data) {
		fourcc := string(data[pos : pos+4])
		clen := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		if clen < 0 || pos+8+clen > len(data) {
			break
		}
		ds := pos + 8
		c := WebPChunk{
			FourCC: fourcc,
			Length: clen,
			Data:   data[ds : ds+clen],
			Offset: ds,
		}
		s.ByCC[fourcc] = append(s.ByCC[fourcc], len(s.Chunks))
		s.Chunks = append(s.Chunks, c)
		// RIFF chunks are padded to even length.
		advance := clen
		if advance%2 == 1 {
			advance++
		}
		pos = ds + advance
	}
	return s
}

// ---------------------------------------------------------------------------
// ISO BMFF (HEIC, AVIF, HEIF)
// ---------------------------------------------------------------------------

type ISOBox struct {
	Type     string
	Size     int64
	Data     []byte // payload, excluding size+type header
	Offset   int    // absolute file offset of payload
	Children []ISOBox
}

type ISOBMFFStructure struct {
	Boxes []ISOBox
}

// FindAll returns boxes with the given type, scanning top-level only.
func (i *ISOBMFFStructure) FindAll(typ string) []ISOBox {
	if i == nil {
		return nil
	}
	var out []ISOBox
	for _, b := range i.Boxes {
		if b.Type == typ {
			out = append(out, b)
		}
	}
	return out
}

// FindRecursive returns the first box with the given type, walking children.
func (i *ISOBMFFStructure) FindRecursive(typ string) *ISOBox {
	if i == nil {
		return nil
	}
	var walk func(boxes []ISOBox) *ISOBox
	walk = func(boxes []ISOBox) *ISOBox {
		for j := range boxes {
			if boxes[j].Type == typ {
				return &boxes[j]
			}
			if b := walk(boxes[j].Children); b != nil {
				return b
			}
		}
		return nil
	}
	return walk(i.Boxes)
}

// Container box types whose payload should be recursively parsed as more boxes.
var isoContainerBoxes = map[string]bool{
	"moov": true, "trak": true, "mdia": true, "minf": true,
	"stbl": true, "udta": true, "meta": true, "iprp": true,
	"ipco": true, "iref": true, "dinf": true,
}

func parseISOBMFF(data []byte) *ISOBMFFStructure {
	s := &ISOBMFFStructure{}
	s.Boxes = readISOBoxes(data, 0, true)
	return s
}

// readISOBoxes parses a slice of ISO BMFF boxes starting at absolute file
// offset baseOff. If recurse is true, container boxes have their children
// parsed too.
func readISOBoxes(data []byte, baseOff int, recurse bool) []ISOBox {
	var out []ISOBox
	pos := 0
	for pos+8 <= len(data) {
		size := int64(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := string(data[pos+4 : pos+8])
		hdr := 8
		switch size {
		case 0:
			// Box extends to end of file.
			size = int64(len(data) - pos)
		case 1:
			// Extended 64-bit size.
			if pos+16 > len(data) {
				return out
			}
			size = int64(binary.BigEndian.Uint64(data[pos+8 : pos+16]))
			hdr = 16
		}
		if size < int64(hdr) || pos+int(size) > len(data) {
			return out
		}
		ds := pos + hdr
		de := pos + int(size)
		payload := data[ds:de]
		// meta box has a 4-byte version/flags header before children.
		if typ == "meta" && len(payload) >= 4 {
			payload = payload[4:]
		}
		box := ISOBox{
			Type:   typ,
			Size:   size,
			Data:   payload,
			Offset: baseOff + ds,
		}
		if recurse && isoContainerBoxes[typ] {
			box.Children = readISOBoxes(payload, box.Offset, true)
		}
		out = append(out, box)
		pos = de
	}
	return out
}

// ---------------------------------------------------------------------------
// Top-level dispatcher
// ---------------------------------------------------------------------------

// parseFile performs a single container-level walk.
func parseFile(data []byte) *ParsedFile {
	pf := &ParsedFile{
		Data:     data,
		FileType: detectFileType(data),
	}
	switch pf.FileType {
	case "png":
		pf.PNG = parsePNG(data)
	case "jpeg":
		pf.JPEG = parseJPEG(data)
	case "webp":
		pf.WebP = parseWebP(data)
	default:
		if isISOBMFF(pf.FileType) {
			pf.ISOBMFF = parseISOBMFF(data)
		}
	}
	return pf
}
