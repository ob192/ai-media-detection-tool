package main

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"strings"
)

func detectPNGText(pf *ParsedFile, _ int) []Signal {
	if pf.PNG == nil {
		return nil
	}
	chunks := readPNGTextChunks(pf.PNG)
	if len(chunks) == 0 {
		return nil
	}

	var sigs []Signal
	for _, c := range chunks {
		key := c.Keyword
		val := c.Value
		lowKey := strings.ToLower(key)

		// Direct software-name keys.
		switch lowKey {
		case "software", "creator tool", "creatortool", "source":
			if gen, isAI := classifyToolString(val); isAI {
				trigger := triggerKeyword(val)
				sigs = append(sigs, Signal{
					Source:     "png-text",
					Confidence: Strong.String(),
					Detail:     fmt.Sprintf("PNG text key %q names AI tool", key),
					Location:   fmt.Sprintf("PNG chunk %s[%d]", c.ChunkType, c.ChunkIndex),
					FileOffset: c.ValueOffset,
					Field:      key,
					Value:      truncate(val, 200),
					Match:      matchContext(val, trigger, 20),
					Generator:  gen,
				})
				continue
			}
		}

		// Tool-specific blob recognisers.
		if gen, marker, off, ok := recognizeAIBlob(key, val, c.ValueOffset); ok {
			sigs = append(sigs, Signal{
				Source:     "png-text",
				Confidence: Moderate.String(),
				Detail:     fmt.Sprintf("%s parameters blob in PNG text chunk (key=%q)", gen, key),
				Location:   fmt.Sprintf("PNG chunk %s[%d]", c.ChunkType, c.ChunkIndex),
				FileOffset: off,
				Field:      key,
				Value:      truncate(val, 200),
				Match:      marker,
				Generator:  gen,
			})
			continue
		}

		// Free-text scan for tool names in any field.
		if gen, isAI := classifyToolString(val); isAI {
			trigger := triggerKeyword(val)
			sigs = append(sigs, Signal{
				Source:     "png-text",
				Confidence: Moderate.String(),
				Detail:     fmt.Sprintf("PNG text key %q contains AI tool name", key),
				Location:   fmt.Sprintf("PNG chunk %s[%d]", c.ChunkType, c.ChunkIndex),
				FileOffset: c.ValueOffset,
				Field:      key,
				Value:      truncate(val, 200),
				Match:      matchContext(val, trigger, 20),
				Generator:  gen,
			})
		}
	}
	return sigs
}

// ---------------------------------------------------------------------------
// AI-blob recognizers
// ---------------------------------------------------------------------------

// recognizeAIBlob identifies known AI-tool metadata payloads embedded in
// PNG text chunks. It returns the canonical generator name, a marker
// string identifying *which* signal triggered, the file offset of the
// marker, and whether anything matched.
func recognizeAIBlob(key, val string, baseOff int) (generator, marker string, fileOff int, ok bool) {
	lowKey := strings.ToLower(key)

	// AUTOMATIC1111 / Forge / Fooocus: "parameters" with Steps/Sampler/CFG.
	if lowKey == "parameters" {
		if m, off := firstHit(val, baseOff, []string{
			"Negative prompt:", "Sampler:", "CFG scale:", "Model hash:", "Steps:",
		}, 2); m != "" {
			return "Stable Diffusion (Automatic1111 / Forge / Fooocus)", m, off, true
		}
	}

	// ComfyUI: "workflow" / "prompt" with JSON nodes carrying "class_type".
	if lowKey == "workflow" || lowKey == "prompt" {
		if m, off := firstHit(val, baseOff, []string{
			`"class_type"`, `"ckpt_name"`, `"sampler_name"`, `"CheckpointLoader"`,
		}, 2); m != "" {
			return "ComfyUI (Stable Diffusion / FLUX)", m, off, true
		}
	}

	// InvokeAI: dedicated key.
	if lowKey == "sd-metadata" || lowKey == "invokeai_metadata" {
		return "InvokeAI (Stable Diffusion)", key, baseOff, true
	}

	// Fooocus: dedicated key.
	if lowKey == "fooocus_scheme" || lowKey == "fooocus" {
		return "Fooocus (Stable Diffusion)", key, baseOff, true
	}

	// NovelAI: Comment field containing "{"prompt":..."sampler":..."uc":...}".
	if lowKey == "comment" {
		if m, off := firstHit(val, baseOff, []string{
			`"sm":`, `"sm_dyn":`, `"signed_hash":`, `"steps":`, `"uc":`,
		}, 3); m != "" {
			return "NovelAI", m, off, true
		}
	}

	// Generic fallback: any chunk whose value looks like an SD blob.
	if isSDBlob(val) {
		if m, off := firstHit(val, baseOff, []string{
			"Negative prompt:", "Sampler:", "CFG scale:", "Model hash:", "Steps:",
		}, 1); m != "" {
			return "Stable Diffusion (via WebUI/ComfyUI/similar)", m, off, true
		}
	}

	return "", "", baseOff, false
}

// firstHit scans val for any of needles; returns the first one found and
// its absolute file offset, provided that minHits distinct needles match
// somewhere in val.
func firstHit(val string, baseOff int, needles []string, minHits int) (string, int) {
	hits := 0
	first := ""
	firstOff := -1
	for _, n := range needles {
		if idx := strings.Index(val, n); idx >= 0 {
			hits++
			if first == "" {
				first = n
				if baseOff >= 0 {
					firstOff = baseOff + idx
				} else {
					firstOff = baseOff
				}
			}
		}
	}
	if hits < minHits {
		return "", baseOff
	}
	return first, firstOff
}

func isSDBlob(val string) bool {
	signals := []string{"Negative prompt:", "Sampler:", "CFG scale:", "Model hash:", "Steps:"}
	hits := 0
	for _, s := range signals {
		if strings.Contains(val, s) {
			hits++
		}
	}
	return hits >= 2
}

// ---------------------------------------------------------------------------
// PNG text-chunk reader (consumes ParsedFile, not bytes)
// ---------------------------------------------------------------------------

type textChunkInfo struct {
	ChunkType   string
	ChunkIndex  int
	Keyword     string
	Value       string
	ValueOffset int
}

func readPNGTextChunks(s *PNGStructure) []textChunkInfo {
	if s == nil {
		return nil
	}
	var out []textChunkInfo
	for _, c := range s.Chunks {
		switch c.Type {
		case "tEXt":
			if i := bytes.IndexByte(c.Data, 0); i > 0 {
				out = append(out, textChunkInfo{
					ChunkType:   "tEXt",
					ChunkIndex:  c.TypeIdx,
					Keyword:     string(c.Data[:i]),
					Value:       string(c.Data[i+1:]),
					ValueOffset: c.Offset + i + 1,
				})
			}
		case "zTXt":
			if i := bytes.IndexByte(c.Data, 0); i > 0 && i+2 < len(c.Data) {
				keyword := string(c.Data[:i])
				comp := c.Data[i+2:]
				val := ""
				if r, err := zlib.NewReader(bytes.NewReader(comp)); err == nil {
					decoded, _ := io.ReadAll(r)
					r.Close()
					val = string(decoded)
				}
				out = append(out, textChunkInfo{
					ChunkType:   "zTXt",
					ChunkIndex:  c.TypeIdx,
					Keyword:     keyword,
					Value:       val,
					ValueOffset: -1,
				})
			}
		case "iTXt":
			keyword, textBytes := parseITXtChunk(c.Data)
			if keyword == "" {
				continue
			}
			valOff := -1
			if len(textBytes) >= 4 {
				if idx := bytes.Index(c.Data, textBytes[:4]); idx >= 0 {
					valOff = c.Offset + idx
				}
			}
			out = append(out, textChunkInfo{
				ChunkType:   "iTXt",
				ChunkIndex:  c.TypeIdx,
				Keyword:     keyword,
				Value:       string(textBytes),
				ValueOffset: valOff,
			})
		}
	}
	return out
}
