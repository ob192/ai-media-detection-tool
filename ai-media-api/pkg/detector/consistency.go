package detector

import (
	"fmt"
	"strings"
)

func detectConsistency(signals []Signal) []Signal {
	if len(signals) == 0 {
		return nil
	}

	var cameraSignals, aiSignals []Signal
	for _, s := range signals {
		if s.Generator == "" {
			continue
		}
		if isCameraGenerator(s.Generator) {
			cameraSignals = append(cameraSignals, s)
		} else {
			aiSignals = append(aiSignals, s)
		}
	}

	var out []Signal

	if len(cameraSignals) > 0 && len(aiSignals) > 0 {
		out = append(out, Signal{
			Source:     "consistency",
			Confidence: Strong.String(),
			Detail: fmt.Sprintf(
				"Contradictory provenance: camera-style metadata (%s) coexists with AI signals (%s); image may be AI with planted camera EXIF, or AI-edited from a real photo",
				summarizeGenerators(cameraSignals),
				summarizeGenerators(aiSignals),
			),
			Location:   "cross-signal",
			FileOffset: -1,
			Field:      "consistency check",
			Value:      fmt.Sprintf("camera=[%s] ai=[%s]", summarizeGenerators(cameraSignals), summarizeGenerators(aiSignals)),
		})
	}

	if disagreeing := disagreeingAIGenerators(aiSignals); len(disagreeing) > 1 {
		out = append(out, Signal{
			Source:     "consistency",
			Confidence: Moderate.String(),
			Detail: fmt.Sprintf(
				"Multiple AI tools claimed: %s — likely AI-edited AI image, or metadata from a multi-tool pipeline",
				strings.Join(disagreeing, ", "),
			),
			Location:   "cross-signal",
			FileOffset: -1,
			Field:      "consistency check",
			Value:      strings.Join(disagreeing, ", "),
		})
	}

	hintOnly, metadataMissing := filenameWithoutSupport(signals)
	if hintOnly && metadataMissing {
		out = append(out, Signal{
			Source:     "consistency",
			Confidence: Hint.String(),
			Detail:     "Filename suggests AI origin but no embedded metadata supports it; likely re-encoded, screenshotted, or stripped",
			Location:   "cross-signal",
			FileOffset: -1,
			Field:      "consistency check",
			Value:      "filename-only signal",
		})
	}

	return out
}

func summarizeGenerators(sigs []Signal) string {
	seen := map[string]struct{}{}
	var list []string
	for _, s := range sigs {
		if _, ok := seen[s.Generator]; ok {
			continue
		}
		seen[s.Generator] = struct{}{}
		list = append(list, s.Generator)
	}
	return strings.Join(list, ", ")
}

func disagreeingAIGenerators(aiSignals []Signal) []string {
	seen := map[string]struct{}{}
	var list []string
	for _, s := range aiSignals {
		base := strings.TrimSpace(strings.SplitN(s.Generator, " (", 2)[0])
		if _, ok := seen[base]; ok {
			continue
		}
		seen[base] = struct{}{}
		list = append(list, base)
	}
	return list
}

func filenameWithoutSupport(signals []Signal) (hintOnly, otherMissing bool) {
	var hasFilename, hasMetadata bool
	for _, s := range signals {
		if s.Source == "filename" {
			hasFilename = true
			continue
		}
		hasMetadata = true
	}
	return hasFilename && !hasMetadata, hasFilename && !hasMetadata
}
