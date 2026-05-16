package detector

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ---------------------------------------------------------------------------
// Confidence levels
// ---------------------------------------------------------------------------

type Confidence int

const (
	None Confidence = iota
	Hint
	Moderate
	Strong
	Definite
)

func (c Confidence) String() string {
	return [...]string{"none", "hint", "moderate", "strong", "definite"}[c]
}

func parseConfidence(s string) Confidence {
	switch s {
	case "definite":
		return Definite
	case "strong":
		return Strong
	case "moderate":
		return Moderate
	case "hint":
		return Hint
	}
	return None
}

// ---------------------------------------------------------------------------
// Public types
// ---------------------------------------------------------------------------

// Signal is one piece of evidence from one detector.
type Signal struct {
	Source     string `json:"source"`
	Confidence string `json:"confidence"`
	Generator  string `json:"generator,omitempty"`
	Detail     string `json:"detail"`
	Location   string `json:"location,omitempty"`
	FileOffset int    `json:"file_offset"`
	Field      string `json:"field,omitempty"`
	Value      string `json:"value,omitempty"`
	Match      string `json:"match,omitempty"`
	Hex        string `json:"hex,omitempty"`
}

// Result is the full detection result for a single file.
type Result struct {
	File       string   `json:"file"`
	IsAI       bool     `json:"is_ai"`
	Confidence string   `json:"confidence"`
	Generator  string   `json:"generator,omitempty"`
	Signals    []Signal `json:"signals"`
	FileType   string   `json:"file_type"`
	Errors     []string `json:"errors,omitempty"`
}

// ---------------------------------------------------------------------------
// Detector dispatch
// ---------------------------------------------------------------------------

type detectorFn func(*ParsedFile, int) []Signal

var detectors = []detectorFn{
	detectC2PA,
	detectXMP,
	detectEXIF,
	detectPNGText,
}

// Analyze is the main entry point. verbosity 0 = minimal, 2 = hex windows.
func Analyze(path string, verbosity int) Result {
	res := Result{File: path, Signals: []Signal{}}

	data, err := os.ReadFile(path)
	if err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("read file: %v", err))
		res.Confidence = None.String()
		return res
	}

	pf := parseFile(data)
	res.FileType = pf.FileType

	results := make([][]Signal, len(detectors))
	var wg sync.WaitGroup
	for i, det := range detectors {
		i, det := i, det
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = det(pf, verbosity)
		}()
	}
	wg.Wait()

	for _, sigs := range results {
		if verbosity >= 2 {
			for i := range sigs {
				if sigs[i].FileOffset >= 0 && sigs[i].Hex == "" {
					sigs[i].Hex = hexWindow(data, sigs[i].FileOffset, 32)
				}
			}
		}
		res.Signals = append(res.Signals, sigs...)
	}

	if fn := detectFilename(filepath.Base(path)); fn != nil {
		res.Signals = append(res.Signals, fn...)
	}

	res.Signals = append(res.Signals, detectConsistency(res.Signals)...)

	strongest := None
	var bestGenConf Confidence
	for _, s := range res.Signals {
		if s.Source == "consistency" {
			continue
		}
		c := parseConfidence(s.Confidence)
		if c > strongest {
			strongest = c
		}
		if s.Generator != "" && c >= bestGenConf {
			bestGenConf = c
			res.Generator = s.Generator
		}
	}
	res.Confidence = strongest.String()
	res.IsAI = strongest >= Moderate
	return res
}

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

func hexWindow(data []byte, offset, n int) string {
	half := n / 2
	start := offset - half
	if start < 0 {
		start = 0
	}
	end := start + n
	if end > len(data) {
		end = len(data)
	}
	raw := data[start:end]
	var sb strings.Builder
	sb.WriteString(hex.EncodeToString(raw))
	sb.WriteString("  |")
	for _, b := range raw {
		if b >= 0x20 && b < 0x7F {
			sb.WriteByte(b)
		} else {
			sb.WriteByte('.')
		}
	}
	sb.WriteByte('|')
	return fmt.Sprintf("[+0x%X] %s", start, sb.String())
}

func matchContext(val, keyword string, ctx int) string {
	idx := strings.Index(strings.ToLower(val), strings.ToLower(keyword))
	if idx < 0 {
		return keyword
	}
	start := idx - ctx
	if start < 0 {
		start = 0
	}
	end := idx + len(keyword) + ctx
	if end > len(val) {
		end = len(val)
	}
	excerpt := val[start:end]
	if start > 0 {
		excerpt = "…" + excerpt
	}
	if end < len(val) {
		excerpt = excerpt + "…"
	}
	return excerpt
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
