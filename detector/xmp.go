package main

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// detectXMP runs the XMP detector on a parsed file.
func detectXMP(pf *ParsedFile, _ int) []Signal {
	payload := extractXMPPayload(pf)
	if payload == nil || len(payload.Data) == 0 {
		return nil
	}

	xmp := payload.Data
	var sigs []Signal

	for _, f := range xmpFields {
		v := extractXMPField(xmp, f.xmlTag)
		if v == "" {
			continue
		}
		valueOff := -1
		if payload.FileOffset >= 0 {
			if idx := bytes.Index(xmp, []byte(v)); idx >= 0 {
				valueOff = payload.FileOffset + idx
			}
		}

		if f.xmlTag == "Iptc4xmpExt:DigitalSourceType" {
			sigs = append(sigs, classifyDigitalSourceType(v, payload, valueOff, f.friendlyName))
			continue
		}

		gen, isAI := classifyToolString(v)
		if !isAI {
			continue
		}
		trigger := triggerKeyword(v)
		sigs = append(sigs, Signal{
			Source:     "xmp",
			Confidence: Strong.String(),
			Detail:     fmt.Sprintf("%s=%q", f.friendlyName, truncate(v, 80)),
			Location:   payload.Location,
			FileOffset: valueOff,
			Field:      f.friendlyName,
			Value:      truncate(v, 200),
			Match:      matchContext(v, trigger, 20),
			Generator:  gen,
		})
	}

	// Raw byte-pattern fallback for IPTC markers not caught by named-field extraction.
	for _, m := range rawXMPMarkers {
		if hasMarkerCovered(sigs, m.needle) {
			continue
		}
		if idx := bytes.Index(xmp, []byte(m.needle)); idx >= 0 {
			fo := -1
			if payload.FileOffset >= 0 {
				fo = payload.FileOffset + idx
			}
			sigs = append(sigs, Signal{
				Source:     "xmp",
				Confidence: m.confidence,
				Detail:     m.detail,
				Location:   payload.Location,
				FileOffset: fo,
				Field:      "Iptc4xmpExt:DigitalSourceType (raw)",
				Value:      m.needle,
				Match:      m.needle,
			})
		}
	}

	return sigs
}

var xmpFields = []struct {
	xmlTag       string
	friendlyName string
}{
	{"xmp:CreatorTool", "xmp:CreatorTool"},
	{"tiff:Software", "tiff:Software"},
	{"stEvt:softwareAgent", "xmpMM:History/stEvt:softwareAgent"},
	{"photoshop:Credit", "photoshop:Credit"},
	{"Iptc4xmpExt:DigitalSourceType", "Iptc4xmpExt:DigitalSourceType"},
	{"plus:Licensor/plus:LicensorName", "plus:LicensorName"},
}

var rawXMPMarkers = []struct {
	needle     string
	confidence string
	detail     string
}{
	{"trainedAlgorithmicMedia", Definite.String(),
		"IPTC trainedAlgorithmicMedia marker (raw scan)"},
	{"compositeWithTrainedAlgorithmicMedia", Strong.String(),
		"IPTC compositeWithTrainedAlgorithmicMedia marker (raw scan)"},
	{"algorithmicMedia", Moderate.String(),
		"IPTC algorithmicMedia marker (raw scan)"},
}

func hasMarkerCovered(sigs []Signal, marker string) bool {
	for _, s := range sigs {
		if strings.Contains(s.Value, marker) || strings.Contains(s.Detail, marker) {
			return true
		}
	}
	return false
}

func classifyDigitalSourceType(v string, payload *xmpPayload, valueOff int, friendly string) Signal {
	conf := Strong.String()
	detail := fmt.Sprintf("IPTC DigitalSourceType=%q", truncate(v, 100))
	match := v
	switch {
	case strings.Contains(v, "trainedAlgorithmicMedia"):
		conf = Definite.String()
		detail = "IPTC DigitalSourceType=trainedAlgorithmicMedia (canonical AI declaration)"
		match = matchContext(v, "trainedAlgorithmic", 10)
	case strings.Contains(v, "compositeWithTrainedAlgorithmicMedia"):
		detail = "IPTC DigitalSourceType=compositeWithTrainedAlgorithmicMedia (AI-composite)"
		match = matchContext(v, "compositeWithTrained", 10)
	case strings.Contains(v, "algorithmicMedia"):
		conf = Moderate.String()
		detail = "IPTC DigitalSourceType=algorithmicMedia (algorithmic)"
	}
	return Signal{
		Source:     "xmp",
		Confidence: conf,
		Detail:     detail,
		Location:   payload.Location,
		FileOffset: valueOff,
		Field:      friendly,
		Value:      truncate(v, 200),
		Match:      match,
	}
}

// ---------------------------------------------------------------------------
// XMP payload extraction (all formats)
// ---------------------------------------------------------------------------

type xmpPayload struct {
	Data       []byte
	FileOffset int
	Location   string
}

func extractXMPPayload(pf *ParsedFile) *xmpPayload {
	switch pf.FileType {
	case "png":
		return xmpFromPNG(pf.PNG)
	case "jpeg":
		return xmpFromJPEG(pf.JPEG)
	case "webp":
		return xmpFromWebP(pf.WebP)
	default:
		if isISOBMFF(pf.FileType) {
			return xmpFromISOBMFF(pf.Data)
		}
	}
	// Last-ditch raw scan.
	if raw := extractXMPRaw(pf.Data); raw != nil {
		idx := bytes.Index(pf.Data, raw)
		return &xmpPayload{Data: raw, FileOffset: idx, Location: "raw XMP scan"}
	}
	return nil
}

func xmpFromPNG(s *PNGStructure) *xmpPayload {
	if s == nil {
		return nil
	}
	for _, c := range s.FindAll("iTXt") {
		keyword, text := parseITXtChunk(c.Data)
		if strings.EqualFold(keyword, "XML:com.adobe.xmp") || strings.EqualFold(keyword, "xmp") {
			off := c.Offset
			if len(text) >= 16 {
				if idx := bytes.Index(c.Data, text[:16]); idx >= 0 {
					off = c.Offset + idx
				}
			}
			return &xmpPayload{
				Data:       text,
				FileOffset: off,
				Location:   fmt.Sprintf("PNG chunk iTXt[%d] keyword=%q", c.TypeIdx, keyword),
			}
		}
		if xmp := extractXMPRaw(text); xmp != nil {
			off := c.Offset
			if idx := bytes.Index(c.Data, xmp); idx >= 0 {
				off = c.Offset + idx
			}
			return &xmpPayload{Data: xmp, FileOffset: off, Location: fmt.Sprintf("PNG chunk iTXt[%d]", c.TypeIdx)}
		}
	}
	for _, c := range s.FindAll("tEXt") {
		if xmp := extractXMPRaw(c.Data); xmp != nil {
			off := c.Offset
			if idx := bytes.Index(c.Data, xmp); idx >= 0 {
				off = c.Offset + idx
			}
			return &xmpPayload{Data: xmp, FileOffset: off, Location: fmt.Sprintf("PNG chunk tEXt[%d]", c.TypeIdx)}
		}
	}
	return nil
}

func xmpFromJPEG(s *JPEGStructure) *xmpPayload {
	if s == nil {
		return nil
	}
	const xapNS = "http://ns.adobe.com/xap/1.0/\x00"
	for _, seg := range s.FindAll(0xE1) {
		if bytes.HasPrefix(seg.Data, []byte(xapNS)) {
			return &xmpPayload{
				Data:       seg.Data[len(xapNS):],
				FileOffset: seg.Offset + len(xapNS),
				Location:   fmt.Sprintf("JPEG APP1 segment %d (XAP/XMP)", seg.SegNum),
			}
		}
	}
	return nil
}

func xmpFromWebP(s *WebPStructure) *xmpPayload {
	if s == nil {
		return nil
	}
	// WebP XMP chunk is "XMP " with trailing space.
	if c := s.Find("XMP "); c != nil {
		return &xmpPayload{
			Data:       c.Data,
			FileOffset: c.Offset,
			Location:   "WebP chunk \"XMP \"",
		}
	}
	return nil
}

func xmpFromISOBMFF(data []byte) *xmpPayload {
	if raw := extractXMPRaw(data); raw != nil {
		idx := bytes.Index(data, raw)
		return &xmpPayload{Data: raw, FileOffset: idx, Location: "ISO BMFF (raw XMP scan)"}
	}
	return nil
}

// ---------------------------------------------------------------------------
// iTXt chunk decoder
// ---------------------------------------------------------------------------

func parseITXtChunk(chunk []byte) (keyword string, text []byte) {
	parts := bytes.SplitN(chunk, []byte{0}, 2)
	if len(parts) != 2 || len(parts[1]) < 4 {
		return "", nil
	}
	keyword = string(parts[0])
	rest := parts[1]
	compFlag := rest[0]
	rest = rest[2:]
	if i := bytes.IndexByte(rest, 0); i >= 0 {
		rest = rest[i+1:]
	}
	if i := bytes.IndexByte(rest, 0); i >= 0 {
		rest = rest[i+1:]
	}
	if compFlag == 1 {
		if r, err := zlib.NewReader(bytes.NewReader(rest)); err == nil {
			decoded, _ := io.ReadAll(r)
			r.Close()
			return keyword, decoded
		}
	}
	return keyword, rest
}

// ---------------------------------------------------------------------------
// XMP packet scanner + field extractor (pre-compiled regexes)
// ---------------------------------------------------------------------------

var (
	xmpPacketRE = regexp.MustCompile(`(?s)<\?xpacket begin=.*?<\?xpacket end=.*?\?>`)
	xmpMetaRE   = regexp.MustCompile(`(?s)<x:xmpmeta[^>]*>.*?</x:xmpmeta>`)

	// Cache of compiled per-field regexes (built once on first use).
	xmpElemREs = map[string]*regexp.Regexp{}
	xmpAttrREs = map[string]*regexp.Regexp{}
)

func init() {
	for _, f := range xmpFields {
		// "a/b" is a path expression, not an element name. Use the leaf
		// segment to build a regex that will actually match the wire-form
		// element.
		leaf := f.xmlTag
		if i := strings.LastIndex(leaf, "/"); i >= 0 {
			leaf = leaf[i+1:]
		}
		xmpElemREs[f.xmlTag] = regexp.MustCompile(
			`(?s)<` + regexp.QuoteMeta(leaf) + `[^>]*>(.*?)</` + regexp.QuoteMeta(leaf) + `>`)
		xmpAttrREs[f.xmlTag] = regexp.MustCompile(
			regexp.QuoteMeta(leaf) + `="([^"]*)"`)
	}
}

func extractXMPRaw(data []byte) []byte {
	if m := xmpPacketRE.Find(data); m != nil {
		return m
	}
	if m := xmpMetaRE.Find(data); m != nil {
		return m
	}
	return nil
}

func extractXMPField(xmp []byte, tag string) string {
	if re, ok := xmpElemREs[tag]; ok {
		if m := re.FindSubmatch(xmp); len(m) > 1 {
			return strings.TrimSpace(string(m[1]))
		}
	}
	if re, ok := xmpAttrREs[tag]; ok {
		if m := re.FindSubmatch(xmp); len(m) > 1 {
			return strings.TrimSpace(string(m[1]))
		}
	}
	return ""
}
