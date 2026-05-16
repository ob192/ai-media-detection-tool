package detector

import (
	"bytes"
	"encoding/binary"
)

type JUMBFBox struct {
	Type     string
	Label    string
	UUID     [16]byte
	Offset   int
	Size     int
	Payload  []byte
	Children []JUMBFBox
}

func ParseJUMBF(data []byte, baseOffset int) []JUMBFBox {
	return readJUMBFBoxes(data, baseOffset)
}

func readJUMBFBoxes(data []byte, baseOff int) []JUMBFBox {
	var out []JUMBFBox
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
		box := JUMBFBox{Type: typ, Offset: baseOff + pos, Size: int(size)}
		if typ == "jumb" {
			if desc, rest, ok := parseJUMBD(payload); ok {
				box.Label = desc.Label
				box.UUID = desc.UUID
				box.Children = readJUMBFBoxes(rest, baseOff+ds+int(desc.HeaderSize))
				box.Payload = rest
			} else {
				box.Payload = payload
			}
		} else {
			box.Payload = payload
		}
		out = append(out, box)
		pos = de
	}
	return out
}

type jumdInfo struct {
	UUID       [16]byte
	Label      string
	HeaderSize int
}

func parseJUMBD(superPayload []byte) (jumdInfo, []byte, bool) {
	if len(superPayload) < 8 {
		return jumdInfo{}, nil, false
	}
	size := int(binary.BigEndian.Uint32(superPayload[0:4]))
	typ := string(superPayload[4:8])
	if typ != "jumd" || size < 8 || size > len(superPayload) {
		return jumdInfo{}, nil, false
	}
	body := superPayload[8:size]
	if len(body) < 17 {
		return jumdInfo{}, nil, false
	}
	var info jumdInfo
	copy(info.UUID[:], body[:16])
	toggles := body[16]
	cur := body[17:]
	if toggles&0x01 != 0 {
		end := bytes.IndexByte(cur, 0)
		if end < 0 {
			return jumdInfo{}, nil, false
		}
		info.Label = string(cur[:end])
		cur = cur[end+1:]
	}
	if toggles&0x02 != 0 {
		if len(cur) < 4 {
			return jumdInfo{}, nil, false
		}
		cur = cur[4:]
	}
	if toggles&0x04 != 0 {
		if len(cur) < 32 {
			return jumdInfo{}, nil, false
		}
		cur = cur[32:]
	}
	_ = cur
	info.HeaderSize = size
	return info, superPayload[size:], true
}

type C2PAInfo struct {
	Found            bool
	ManifestStoreOff int
	ClaimGenerator   string
	GeneratorOffset  int
	AssertionLabels  []string
	HasAIAssertion   bool
	AIAssertionLabel string
	AssertionOffset  int
	IsTampered       bool
}

func AnalyzeC2PA(boxes []JUMBFBox) C2PAInfo {
	info := C2PAInfo{GeneratorOffset: -1, AssertionOffset: -1}
	for i := range boxes {
		analyzeC2PARec(&boxes[i], &info)
	}
	return info
}

func analyzeC2PARec(box *JUMBFBox, info *C2PAInfo) {
	if box.Type == "jumb" && box.Label == "c2pa" {
		info.Found = true
		info.ManifestStoreOff = box.Offset
	}
	if box.Type == "jumb" && isAIAssertionLabel(box.Label) {
		info.HasAIAssertion = true
		info.AIAssertionLabel = box.Label
		info.AssertionOffset = box.Offset
	}
	if box.Type == "jumb" && box.Label != "" && box.Label != "c2pa" &&
		!isClaimOrSignature(box.Label) && !isManifestUUID(box.Label) {
		info.AssertionLabels = append(info.AssertionLabels, box.Label)
	}
	if box.Type == "jumb" && (box.Label == "c2pa.claim" || box.Label == "c2pa.claim.v2") {
		for j := range box.Children {
			child := &box.Children[j]
			if child.Type == "cbor" || child.Type == "json" {
				if gen, off := findClaimGenerator(child.Payload, child.Offset); gen != "" {
					info.ClaimGenerator = gen
					info.GeneratorOffset = off
				}
			}
		}
	}
	for i := range box.Children {
		analyzeC2PARec(&box.Children[i], info)
	}
}

func isAIAssertionLabel(label string) bool {
	switch label {
	case "c2pa.ai_generated", "c2pa.generated", "c2pa.training-mining",
		"stds.iptc.photo-metadata", "c2pa.actions", "c2pa.actions.v2":
		return true
	}
	return false
}

func isClaimOrSignature(label string) bool {
	switch label {
	case "c2pa.claim", "c2pa.claim.v2", "c2pa.signature", "c2pa.assertions", "c2pa.databoxes":
		return true
	}
	return false
}

func isManifestUUID(label string) bool {
	return len(label) > 8 && (label[:9] == "urn:uuid:" || label[:9] == "urn:c2pa:")
}

func findClaimGenerator(payload []byte, payloadOffset int) (string, int) {
	keys := []string{"claim_generator_info", "claim_generator"}
	for _, key := range keys {
		idx := bytes.Index(payload, []byte(key))
		if idx < 0 {
			continue
		}
		scan := payload[idx+len(key):]
		val, _ := scanCBORText(scan)
		if val != "" {
			off := -1
			if payloadOffset >= 0 {
				if rel := bytes.Index(payload, []byte(val)); rel >= 0 {
					off = payloadOffset + rel
				}
			}
			return val, off
		}
	}
	return "", -1
}

func scanCBORText(data []byte) (string, int) {
	for i := 0; i < len(data) && i < 64; i++ {
		b := data[i]
		if b>>5 != 3 {
			continue
		}
		var strLen, hdr int
		switch {
		case b <= 0x77:
			strLen = int(b & 0x1F)
			hdr = 1
		case b == 0x78:
			if i+1 >= len(data) {
				continue
			}
			strLen = int(data[i+1])
			hdr = 2
		case b == 0x79:
			if i+2 >= len(data) {
				continue
			}
			strLen = int(binary.BigEndian.Uint16(data[i+1 : i+3]))
			hdr = 3
		case b == 0x7A:
			if i+4 >= len(data) {
				continue
			}
			strLen = int(binary.BigEndian.Uint32(data[i+1 : i+5]))
			hdr = 5
		default:
			continue
		}
		if strLen < 3 || strLen > 256 || i+hdr+strLen > len(data) {
			continue
		}
		s := data[i+hdr : i+hdr+strLen]
		if !looksPrintable(s) {
			continue
		}
		return string(s), i + hdr + strLen
	}
	return "", 0
}

func looksPrintable(s []byte) bool {
	for _, b := range s {
		if b < 0x09 || (b > 0x0D && b < 0x20) || b == 0x7F {
			return false
		}
	}
	return true
}
