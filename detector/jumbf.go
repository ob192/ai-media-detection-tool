package main

import (
	"bytes"
	"encoding/binary"
)

// JUMBF (JPEG Universal Metadata Box Format) box tree parser.
//
// Per ISO/IEC 19566-5, a JUMBF box is:
//   LBox  uint32 BE       box length including header + payload
//   TBox  [4]byte         box type ("jumb", "jumd", "json", "cbor", ...)
//   [XLBox uint64 BE]     present iff LBox == 1
//   payload
//
// A "jumb" superbox begins with a "jumd" description box whose payload is:
//   UUID    [16]byte      identifies the type of content (label conventions per content)
//   Toggles uint8         bit 0: label-present
//   Label   null-terminated UTF-8 string  (if toggles bit 0)
//   [ID     uint32 BE     if toggles bit 1]
//   [Sig    [32]byte      if toggles bit 2]
// Remaining children follow the description box.

// JUMBFBox is a parsed JUMBF box from the tree.
type JUMBFBox struct {
	Type     string
	Label    string // from jumd description (e.g. "c2pa", "c2pa.actions")
	UUID     [16]byte
	Offset   int    // absolute file offset of box header
	Size     int    // total box size including header
	Payload  []byte // raw content payload for leaf boxes (everything after jumd)
	Children []JUMBFBox
}

// ParseJUMBF walks JUMBF data and returns the top-level box tree.
// baseOffset is the absolute file offset of data[0].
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

		box := JUMBFBox{
			Type:   typ,
			Offset: baseOff + pos,
			Size:   int(size),
		}

		if typ == "jumb" {
			// Superbox: first child is "jumd" description, rest are content boxes.
			if desc, rest, ok := parseJUMBD(payload); ok {
				box.Label = desc.Label
				box.UUID = desc.UUID
				box.Children = readJUMBFBoxes(rest, baseOff+ds+int(desc.HeaderSize))
				// Stash the post-jumd payload for code that wants to scan
				// the whole superbox content directly.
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
	HeaderSize int // size of the entire jumd box (header + jumd payload)
}

// parseJUMBD extracts the description box from the start of a jumb superbox
// payload. Returns the jumd info plus the remainder (the actual content).
func parseJUMBD(superPayload []byte) (jumdInfo, []byte, bool) {
	// First child must be a jumd box.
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
		// Null-terminated UTF-8 label.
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
	info.HeaderSize = size
	return info, superPayload[size:], true
}

// ---------------------------------------------------------------------------
// High-level C2PA inspection
// ---------------------------------------------------------------------------

// C2PAInfo summarises what we learned from walking a JUMBF tree.
type C2PAInfo struct {
	Found            bool
	ManifestStoreOff int // file offset of the c2pa superbox
	ClaimGenerator   string
	GeneratorOffset  int // file offset of the claim_generator string in file (-1 if unknown)
	AssertionLabels  []string
	HasAIAssertion   bool
	AIAssertionLabel string
	AssertionOffset  int  // file offset of the AI assertion box (-1 if not found)
	IsTampered       bool // structural integrity issues (truncated payload, etc.)
}

// AnalyzeC2PA walks a JUMBF tree and extracts everything we care about.
func AnalyzeC2PA(boxes []JUMBFBox) C2PAInfo {
	info := C2PAInfo{
		GeneratorOffset: -1,
		AssertionOffset: -1,
	}
	for i := range boxes {
		analyzeC2PARec(&boxes[i], &info)
	}
	return info
}

func analyzeC2PARec(box *JUMBFBox, info *C2PAInfo) {
	// Top-level manifest store has label "c2pa".
	if box.Type == "jumb" && box.Label == "c2pa" {
		info.Found = true
		info.ManifestStoreOff = box.Offset
	}
	// AI assertion labels live on jumb superboxes inside the assertion store.
	if box.Type == "jumb" && isAIAssertionLabel(box.Label) {
		info.HasAIAssertion = true
		info.AIAssertionLabel = box.Label
		info.AssertionOffset = box.Offset
	}
	// Collect every assertion label we see (for diagnostics).
	if box.Type == "jumb" && box.Label != "" && box.Label != "c2pa" &&
		!isClaimOrSignature(box.Label) && !isManifestUUID(box.Label) {
		info.AssertionLabels = append(info.AssertionLabels, box.Label)
	}
	// Claim is a "cbor" leaf inside a "c2pa.claim" or "c2pa.claim.v2" superbox.
	// Search for "claim_generator" as a CBOR text-string key within.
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
	case "c2pa.ai_generated",
		"c2pa.generated",
		"c2pa.training-mining",
		"stds.iptc.photo-metadata",
		"c2pa.actions",
		"c2pa.actions.v2":
		return true
	}
	return false
}

func isClaimOrSignature(label string) bool {
	switch label {
	case "c2pa.claim", "c2pa.claim.v2",
		"c2pa.signature",
		"c2pa.assertions",
		"c2pa.databoxes":
		return true
	}
	return false
}

// Manifest-instance labels are UUIDs (urn:uuid:... or urn:c2pa:...).
func isManifestUUID(label string) bool {
	return len(label) > 8 && (label[:9] == "urn:uuid:" || label[:9] == "urn:c2pa:")
}

// findClaimGenerator scans CBOR/JSON payload for a "claim_generator" key
// followed by its string value. CBOR text strings are length-prefixed; the
// raw bytes of the string still appear contiguously, so a substring scan
// finds the key. Returns the value and its absolute file offset.
func findClaimGenerator(payload []byte, payloadOffset int) (string, int) {
	keys := []string{"claim_generator_info", "claim_generator"}
	for _, key := range keys {
		idx := bytes.Index(payload, []byte(key))
		if idx < 0 {
			continue
		}
		// CBOR: after the key, the next CBOR item is the value.
		// We look ahead past the key for the first text string, which
		// starts with major type 3 (0x60..0x7B for short strings, with
		// the length encoded in the low bits).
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

// scanCBORText walks bytes looking for a CBOR text string of reasonable
// length (3..256 chars, printable ASCII or UTF-8). Returns the text and
// the offset just past it. Used as a cheap CBOR scanner — we don't need
// a full decoder.
func scanCBORText(data []byte) (string, int) {
	for i := 0; i < len(data) && i < 64; i++ {
		b := data[i]
		// Major type 3: 011x xxxx
		if b>>5 != 3 {
			continue
		}
		var strLen int
		var hdr int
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
