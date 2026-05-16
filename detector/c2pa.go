package main

import (
	"bytes"
	"fmt"
)

// detectC2PA runs the C2PA detector on a single-pass ParsedFile.
func detectC2PA(pf *ParsedFile, _ int) []Signal {
	payload := extractJUMBFPayload(pf)
	if payload == nil || len(payload.Data) == 0 {
		return nil
	}

	// Quick reject: a JUMBF blob without any C2PA-flavoured marker is not ours.
	if !containsC2PALabel(payload.Data) {
		return nil
	}

	tree := ParseJUMBF(payload.Data, payload.FileOffset)
	info := AnalyzeC2PA(tree)

	if !info.Found {
		// Structured parse failed, but raw markers exist — emit a weaker signal.
		return []Signal{{
			Source:     "c2pa",
			Confidence: Strong.String(),
			Detail:     "C2PA-flavoured JUMBF data found but manifest structure could not be parsed",
			Location:   payload.Location,
			FileOffset: payload.FileOffset,
			Field:      "raw scan",
			Value:      "c2pa",
		}}
	}

	sig := Signal{
		Source:     "c2pa",
		Confidence: Definite.String(),
		Detail:     "C2PA Content Credentials manifest (cryptographically signed provenance)",
		Location:   fmt.Sprintf("%s -> c2pa manifest store", payload.Location),
		FileOffset: info.ManifestStoreOff,
		Field:      "JUMBF c2pa superbox",
		Value:      "c2pa",
	}

	if info.ClaimGenerator != "" {
		sig.Generator = normalizeGenerator(info.ClaimGenerator)
		sig.Detail += fmt.Sprintf("; claim_generator=%q", info.ClaimGenerator)
		sig.Field = "claim_generator"
		sig.Value = info.ClaimGenerator
		sig.Match = info.ClaimGenerator
		if info.GeneratorOffset >= 0 {
			sig.FileOffset = info.GeneratorOffset
		}
	} else {
		// Fall back to regex-style scan on the raw payload for older manifests.
		if gen := scanGeneratorString(payload.Data); gen != "" {
			sig.Generator = normalizeGenerator(gen)
			sig.Detail += fmt.Sprintf("; generator hint=%q", gen)
			sig.Field = "claim_generator (heuristic)"
			sig.Value = gen
			sig.Match = gen
		}
	}

	if info.HasAIAssertion {
		sig.Detail += fmt.Sprintf("; AI-generation assertion %q present", info.AIAssertionLabel)
		if info.AssertionOffset >= 0 {
			sig.Match = info.AIAssertionLabel
		}
	}

	if len(info.AssertionLabels) > 0 {
		sig.Detail += fmt.Sprintf("; %d assertion(s): %s",
			len(info.AssertionLabels),
			truncate(formatLabels(info.AssertionLabels), 200))
	}

	return []Signal{sig}
}

func formatLabels(labels []string) string {
	if len(labels) == 0 {
		return ""
	}
	var buf bytes.Buffer
	for i, l := range labels {
		if i > 0 {
			buf.WriteString(", ")
		}
		buf.WriteString(l)
	}
	return buf.String()
}

// ---------------------------------------------------------------------------
// JUMBF payload extraction from each container format
// ---------------------------------------------------------------------------

type jumbfPayload struct {
	Data       []byte
	FileOffset int
	Location   string
}

func extractJUMBFPayload(pf *ParsedFile) *jumbfPayload {
	switch pf.FileType {
	case "png":
		return jumbfFromPNG(pf.PNG)
	case "jpeg":
		return jumbfFromJPEG(pf.JPEG)
	case "webp":
		return jumbfFromWebP(pf.WebP)
	default:
		if isISOBMFF(pf.FileType) {
			return jumbfFromISOBMFF(pf.ISOBMFF)
		}
	}
	// Last-ditch raw scan, useful for unknown containers.
	if idx := bytes.Index(pf.Data, []byte("c2pa\x00")); idx >= 0 {
		start := idx - 8
		if start < 0 {
			start = 0
		}
		end := idx + 65536
		if end > len(pf.Data) {
			end = len(pf.Data)
		}
		return &jumbfPayload{
			Data:       pf.Data[start:end],
			FileOffset: start,
			Location:   "raw scan",
		}
	}
	return nil
}

func jumbfFromPNG(s *PNGStructure) *jumbfPayload {
	if s == nil {
		return nil
	}
	chunks := s.FindAll("caBX")
	if len(chunks) == 0 {
		return nil
	}
	var buf bytes.Buffer
	for _, c := range chunks {
		buf.Write(c.Data)
	}
	return &jumbfPayload{
		Data:       buf.Bytes(),
		FileOffset: chunks[0].Offset,
		Location:   "PNG chunk caBX[0]",
	}
}

func jumbfFromJPEG(s *JPEGStructure) *jumbfPayload {
	if s == nil {
		return nil
	}
	// JPEG APP11 (0xEB) with CI (Common Identifier) = 0x4A50 ("JP") holds JUMBF.
	app11 := s.FindAll(0xEB)
	if len(app11) == 0 {
		return nil
	}
	var buf bytes.Buffer
	firstOff := -1
	firstSeg := 0
	for _, seg := range app11 {
		if len(seg.Data) < 8 {
			continue
		}
		// Body layout: 2-byte CI + 2-byte En + 4-byte Z + JUMBF bytes.
		ci := uint16(seg.Data[0])<<8 | uint16(seg.Data[1])
		if ci != 0x4A50 {
			continue
		}
		if firstOff < 0 {
			firstOff = seg.Offset + 8
			firstSeg = seg.SegNum
		}
		buf.Write(seg.Data[8:])
	}
	if buf.Len() == 0 {
		return nil
	}
	return &jumbfPayload{
		Data:       buf.Bytes(),
		FileOffset: firstOff,
		Location:   fmt.Sprintf("JPEG APP11 segment %d", firstSeg),
	}
}

func jumbfFromWebP(s *WebPStructure) *jumbfPayload {
	if s == nil {
		return nil
	}
	// WebP JUMBF chunk: "JUMB" (4 char) — note no trailing space.
	if c := s.Find("JUMB"); c != nil {
		return &jumbfPayload{
			Data:       c.Data,
			FileOffset: c.Offset,
			Location:   "WebP chunk JUMB",
		}
	}
	return nil
}

func jumbfFromISOBMFF(s *ISOBMFFStructure) *jumbfPayload {
	if s == nil {
		return nil
	}
	// Modern C2PA stores JUMBF directly as a top-level "jumb" box.
	for _, b := range s.Boxes {
		if b.Type == "jumb" {
			// b.Data is the post-header payload of the outer jumb superbox.
			// To get a JUMBF stream parsable by ParseJUMBF we need to
			// reconstruct it as a complete jumb box (length + type + payload).
			full := make([]byte, 8+len(b.Data))
			// Length is the full box size.
			boxSize := uint32(b.Size)
			full[0] = byte(boxSize >> 24)
			full[1] = byte(boxSize >> 16)
			full[2] = byte(boxSize >> 8)
			full[3] = byte(boxSize)
			copy(full[4:8], []byte("jumb"))
			copy(full[8:], b.Data)
			return &jumbfPayload{
				Data:       full,
				FileOffset: b.Offset - 8,
				Location:   "ISO BMFF top-level jumb box",
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Helpers retained from v1
// ---------------------------------------------------------------------------

func containsC2PALabel(jumbf []byte) bool {
	return bytes.Contains(jumbf, []byte("c2pa\x00")) ||
		bytes.Contains(jumbf, []byte("c2pa.claim")) ||
		bytes.Contains(jumbf, []byte("urn:c2pa:"))
}

// scanGeneratorString does a brute-force search for known generator strings
// in raw JUMBF/CBOR bytes. Used as a fallback when the structured parser
// cannot locate claim_generator.
func scanGeneratorString(jumbf []byte) string {
	for _, needle := range []string{
		"Adobe Firefly", "Adobe Photoshop", "Adobe Lightroom",
		"OpenAI", "DALL-E", "DALL·E", "DALL.E", "gpt-image", "ChatGPT",
		"Google Pixel", "Gemini", "Imagen",
		"Microsoft Designer", "Bing Image Creator",
		"Leica", "Sony", "Nikon",
		"Midjourney", "Stable Diffusion",
		"FLUX", "Black Forest Labs", "Recraft", "Ideogram", "Krea",
	} {
		if bytes.Contains(jumbf, []byte(needle)) {
			return needle
		}
	}
	return ""
}
