package detector

import (
	"bytes"
	"encoding/binary"
)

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
	Offset  int
	Index   int
	TypeIdx int
}

type PNGStructure struct {
	Chunks []PNGChunk
	ByType map[string][]int
}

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
		pos = ds + chunkLen + 4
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
	Data   []byte
	Offset int
	SegNum int
}

type JPEGStructure struct {
	Segments []JPEGSegment
	ByMarker map[byte][]int
}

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
		if marker == 0xDA || marker == 0xD9 {
			break
		}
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
// WebP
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
		advance := clen
		if advance%2 == 1 {
			advance++
		}
		pos = ds + advance
	}
	return s
}

// ---------------------------------------------------------------------------
// ISO BMFF
// ---------------------------------------------------------------------------

type ISOBox struct {
	Type     string
	Size     int64
	Data     []byte
	Offset   int
	Children []ISOBox
}

type ISOBMFFStructure struct {
	Boxes []ISOBox
}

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

func readISOBoxes(data []byte, baseOff int, recurse bool) []ISOBox {
	var out []ISOBox
	pos := 0
	for pos+8 <= len(data) {
		size := int64(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := string(data[pos+4 : pos+8])
		hdr := 8
		switch size {
		case 0:
			size = int64(len(data) - pos)
		case 1:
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
