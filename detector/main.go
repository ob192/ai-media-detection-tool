// aidetect — detect AI-generated images via embedded metadata.
//
// Strategy (highest-to-lowest confidence):
//  1. C2PA Content Credentials (JUMBF tree)        → definite
//  2. XMP IPTC DigitalSourceType / CreatorTool     → strong / definite
//  3. EXIF Software / Make / Model / UserComment   → strong
//  4. PNG tEXt/zTXt/iTXt chunks (SD/ComfyUI/etc.)  → moderate
//  5. Filename heuristics                          → hint only
//
// All container parsing happens once up front (parse.go) and detectors
// fan out across goroutines.
//
// Usage:
//
//	aidetect [-json] [-v] [-vv] <image-path>
package main

import (
	"encoding/hex"
	"encoding/json"
	"flag"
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
// main
// ---------------------------------------------------------------------------

func main() {
	jsonOut := flag.Bool("json", false, "Output as JSON")
	verbose := flag.Bool("v", false, "Verbose: show all signals and provenance")
	vverbose := flag.Bool("vv", false, "Very verbose: also show hex dumps")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "aidetect — detect AI-generated images via embedded metadata\n\n")
		fmt.Fprintf(os.Stderr, "Usage: %s [flags] <image-path>\n\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	verbosity := 0
	if *verbose {
		verbosity = 1
	}
	if *vverbose {
		verbosity = 2
	}

	result := Analyze(flag.Arg(0), verbosity)

	if *jsonOut {
		b, _ := json.MarshalIndent(result, "", "  ")
		fmt.Println(string(b))
	} else {
		printHuman(result, verbosity)
	}

	if result.IsAI {
		os.Exit(0)
	}
	os.Exit(1)
}

// ---------------------------------------------------------------------------
// Analyze
// ---------------------------------------------------------------------------

// detector is the new uniform signature: takes a ParsedFile (built once),
// returns its evidence.
type detector func(*ParsedFile, int) []Signal

var detectors = []detector{
	detectC2PA,
	detectXMP,
	detectEXIF,
	detectPNGText,
}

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

	// Fan-out: detectors are pure reads of pf, so they can run in parallel.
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

	// Filename detector is path-driven, not file-driven.
	if fn := detectFilename(filepath.Base(path)); fn != nil {
		res.Signals = append(res.Signals, fn...)
	}

	// Cross-signal consistency check runs last.
	res.Signals = append(res.Signals, detectConsistency(res.Signals)...)

	// Aggregate the strongest signal that isn't from the consistency detector,
	// and independently track the Generator from the highest-confidence
	// signal that actually has one set.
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
// Human-readable output
// ---------------------------------------------------------------------------

func printHuman(r Result, verbosity int) {
	verdict := "NOT detected as AI-generated"
	if r.IsAI {
		verdict = "AI-GENERATED"
	}
	fmt.Printf("File:       %s\n", r.File)
	fmt.Printf("Type:       %s\n", r.FileType)
	fmt.Printf("Verdict:    %s (confidence: %s)\n", verdict, r.Confidence)
	if r.Generator != "" {
		fmt.Printf("Generator:  %s\n", r.Generator)
	}
	if len(r.Errors) > 0 {
		fmt.Printf("Errors:     %s\n", strings.Join(r.Errors, "; "))
	}

	if verbosity > 0 || len(r.Signals) > 0 {
		fmt.Println("\nSignals:")
		if len(r.Signals) == 0 {
			fmt.Println("  (none)")
			return
		}
		for _, s := range r.Signals {
			fmt.Printf("\n  [%s/%s]", s.Source, s.Confidence)
			if s.Generator != "" {
				fmt.Printf("  →  %s", s.Generator)
			}
			fmt.Println()
			fmt.Printf("    Detail:   %s\n", s.Detail)
			if s.Location != "" {
				fmt.Printf("    Location: %s", s.Location)
				if s.FileOffset >= 0 {
					fmt.Printf("  (offset 0x%X / %d)", s.FileOffset, s.FileOffset)
				}
				fmt.Println()
			}
			if s.Field != "" {
				fmt.Printf("    Field:    %s\n", s.Field)
			}
			if s.Value != "" {
				fmt.Printf("    Value:    %s\n", s.Value)
			}
			if s.Match != "" {
				fmt.Printf("    Match:    %s\n", s.Match)
			}
			if verbosity >= 2 && s.Hex != "" {
				fmt.Printf("    Hex:      %s\n", s.Hex)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Helpers shared across detectors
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
