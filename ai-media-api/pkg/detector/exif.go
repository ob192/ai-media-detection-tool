package detector

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

func detectEXIF(pf *ParsedFile, _ int) []Signal {
	payload := extractEXIFPayload(pf)
	if payload == nil || len(payload.Data) == 0 {
		return nil
	}
	tags := parseTIFF(payload.Data)
	if len(tags) == 0 {
		return nil
	}
	var sigs []Signal
	for _, t := range tags {
		if t.Value == "" {
			continue
		}
		gen, isAI := classifyToolString(t.Value)
		valueFileOffset := -1
		if payload.FileOffset >= 0 && t.ValueOffset >= 0 {
			valueFileOffset = payload.FileOffset + t.ValueOffset
		}
		if isAI {
			trigger := triggerKeyword(t.Value)
			sigs = append(sigs, Signal{
				Source:     "exif",
				Confidence: Strong.String(),
				Detail:     fmt.Sprintf("EXIF %s.%s=%q", t.IFD, t.Name, truncate(t.Value, 80)),
				Location: fmt.Sprintf("%s (%s tag 0x%04X, entry at offset 0x%X)",
					payload.Location, t.IFD, t.Tag, payload.FileOffset+t.EntryOffset),
				FileOffset: valueFileOffset,
				Field:      fmt.Sprintf("%s.%s (0x%04X)", t.IFD, t.Name, t.Tag),
				Value:      truncate(t.Value, 200),
				Match:      matchContext(t.Value, trigger, 20),
				Generator:  gen,
			})
			continue
		}
		if (t.Tag == 0x010F || t.Tag == 0x0110 || t.Tag == 0x0131) && isCameraGenerator(t.Value) {
			sigs = append(sigs, Signal{
				Source:     "exif",
				Confidence: Hint.String(),
				Detail:     fmt.Sprintf("EXIF %s.%s=%q (camera context for consistency check)", t.IFD, t.Name, truncate(t.Value, 80)),
				Location:   payload.Location,
				FileOffset: valueFileOffset,
				Field:      fmt.Sprintf("%s.%s (0x%04X)", t.IFD, t.Name, t.Tag),
				Value:      truncate(t.Value, 200),
				Generator:  normalizeGenerator(t.Value),
			})
		}
	}
	return sigs
}

type exifPayload struct {
	Data       []byte
	FileOffset int
	Location   string
}

func extractEXIFPayload(pf *ParsedFile) *exifPayload {
	switch pf.FileType {
	case "jpeg":
		return exifFromJPEG(pf.JPEG)
	case "png":
		return exifFromPNG(pf.PNG)
	case "webp":
		return exifFromWebP(pf.WebP)
	case "tiff":
		return &exifPayload{Data: pf.Data, FileOffset: 0, Location: "TIFF root IFD"}
	default:
		if isISOBMFF(pf.FileType) {
			return exifFromISOBMFF(pf.Data, pf.ISOBMFF)
		}
	}
	return nil
}

func exifFromJPEG(s *JPEGStructure) *exifPayload {
	if s == nil {
		return nil
	}
	for _, seg := range s.FindAll(0xE1) {
		if bytes.HasPrefix(seg.Data, []byte("Exif\x00\x00")) {
			return &exifPayload{Data: seg.Data[6:], FileOffset: seg.Offset + 6,
				Location: fmt.Sprintf("JPEG APP1 segment %d", seg.SegNum)}
		}
	}
	return nil
}

func exifFromPNG(s *PNGStructure) *exifPayload {
	if s == nil {
		return nil
	}
	chunks := s.FindAll("eXIf")
	if len(chunks) == 0 {
		return nil
	}
	c := chunks[0]
	return &exifPayload{Data: c.Data, FileOffset: c.Offset,
		Location: fmt.Sprintf("PNG chunk eXIf[%d]", c.TypeIdx)}
}

func exifFromWebP(s *WebPStructure) *exifPayload {
	if s == nil {
		return nil
	}
	if c := s.Find("EXIF"); c != nil {
		return &exifPayload{Data: c.Data, FileOffset: c.Offset, Location: "WebP chunk EXIF"}
	}
	return nil
}

func exifFromISOBMFF(data []byte, s *ISOBMFFStructure) *exifPayload {
	if s != nil {
		if meta := s.FindRecursive("meta"); meta != nil {
			if idx := bytes.Index(meta.Data, []byte("Exif\x00\x00")); idx >= 0 {
				return &exifPayload{Data: meta.Data[idx+6:], FileOffset: meta.Offset + idx + 6,
					Location: "HEIF/AVIF meta box (Exif item)"}
			}
		}
	}
	if idx := bytes.Index(data, []byte("Exif\x00\x00")); idx >= 0 {
		return &exifPayload{Data: data[idx+6:], FileOffset: idx + 6, Location: "ISO BMFF (Exif marker scan)"}
	}
	return nil
}

type exifTag struct {
	Tag         uint16
	Name        string
	IFD         string
	Value       string
	EntryOffset int
	ValueOffset int
}

func parseTIFF(data []byte) []exifTag {
	if len(data) < 8 {
		return nil
	}
	var bo binary.ByteOrder
	switch string(data[0:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return nil
	}
	if bo.Uint16(data[2:4]) != 0x002A {
		return nil
	}
	ifd0Off := int(bo.Uint32(data[4:8]))
	if ifd0Off < 8 || ifd0Off+2 > len(data) {
		return nil
	}
	var out []exifTag
	exifSubIFD := 0
	walk(data, ifd0Off, bo, "IFD0", &out, &exifSubIFD)
	if exifSubIFD > 0 && exifSubIFD+2 < len(data) {
		walk(data, exifSubIFD, bo, "ExifIFD", &out, nil)
	}
	return out
}

var exifTagNames = map[uint16]string{
	0x010F: "Make", 0x0110: "Model", 0x0131: "Software",
	0x013B: "Artist", 0x013C: "HostComputer", 0x8298: "Copyright",
	0x9286: "UserComment", 0xA433: "LensMake", 0xA434: "LensModel", 0xA431: "BodySerialNumber",
}

func walk(data []byte, off int, bo binary.ByteOrder, ifdName string, out *[]exifTag, exifSubIFD *int) {
	if off+2 > len(data) {
		return
	}
	n := int(bo.Uint16(data[off : off+2]))
	pos := off + 2
	for i := 0; i < n && pos+12 <= len(data); i++ {
		entryOff := pos
		tag := bo.Uint16(data[pos : pos+2])
		typ := bo.Uint16(data[pos+2 : pos+4])
		count := int(bo.Uint32(data[pos+4 : pos+8]))
		valField := data[pos+8 : pos+12]
		pos += 12
		if exifSubIFD != nil && tag == 0x8769 && typ == 4 && count == 1 {
			*exifSubIFD = int(bo.Uint32(valField))
			continue
		}
		name := exifTagNames[tag]
		if name == "" {
			continue
		}
		var raw []byte
		valueOff := -1
		switch typ {
		case 2, 7:
		default:
			continue
		}
		total := count
		if total <= 4 {
			raw = valField[:total]
			valueOff = entryOff + 8
		} else {
			vo := int(bo.Uint32(valField))
			if vo < 0 || vo+total > len(data) {
				continue
			}
			raw = data[vo : vo+total]
			valueOff = vo
		}
		if tag == 0x9286 && len(raw) > 8 {
			raw = raw[8:]
		}
		raw = bytes.TrimRight(raw, "\x00")
		val := strings.TrimSpace(string(raw))
		if val == "" {
			continue
		}
		*out = append(*out, exifTag{Tag: tag, Name: name, IFD: ifdName, Value: val, EntryOffset: entryOff, ValueOffset: valueOff})
	}
}
