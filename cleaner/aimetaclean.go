// aimetaclean — strip AI-detection metadata from images.
//
// Removes the exact metadata containers the aidetect tool flags:
//
//	PNG    : caBX (C2PA), eXIf (EXIF), iTXt/tEXt/zTXt (text chunks), iCCP
//	JPEG   : APP1 (EXIF / XMP / Extended XMP), APP11 (C2PA JUMBF), APP13 (IPTC)
//	WebP   : EXIF, XMP, JUMB, ICCP (in strip-all); updates VP8X flags
//	HEIC   : top-level jumb box, meta box, XMP uuid box — neutered to "free"
//	AVIF   : same as HEIC
//	HEIF   : same as HEIC
//	TIFF   : drops Make/Model/Software/Artist/Copyright/UserComment/ExifIFD
//
// Usage:
//
//	aimetaclean [flags] <image-path>
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	var (
		stripAll = flag.Bool("strip-all", false,
			"Remove all metadata, not just AI-related (more aggressive)")
		verbose = flag.Bool("v", false,
			"Verbose: print each removed item with offset and reason")
		jsonOut = flag.Bool("json", false,
			"Emit a machine-readable JSON report on stdout")
		outPath = flag.String("o", "",
			"Output file path (default: clean_<input>)")
		inPlace = flag.Bool("in-place", false,
			"Edit the input file in place (writes via temp + atomic rename)")
		backup = flag.Bool("backup", false,
			"With -in-place: keep the original as <input>.bak")
		quiet = flag.Bool("q", false,
			"Suppress all non-error output (useful in scripts)")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr,
			"aimetaclean — strip AI-detection metadata from images\n\n"+
				"Usage: %s [flags] <image-path>\n\n", os.Args[0])
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nSupported formats: PNG, JPEG, WebP, HEIC, HEIF, AVIF, TIFF\n")
		fmt.Fprintf(os.Stderr, "Exit code: 0 on success, 1 on read/parse error, 2 on usage error.\n")
	}
	flag.Parse()

	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	if *inPlace && *outPath != "" {
		fmt.Fprintln(os.Stderr, "error: -in-place and -o are mutually exclusive")
		os.Exit(2)
	}

	inputPath := flag.Arg(0)
	start := time.Now()

	data, err := os.ReadFile(inputPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error reading %q: %v\n", inputPath, err)
		os.Exit(1)
	}

	cleaned, report, err := Clean(data, *stripAll)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error cleaning %q: %v\n", inputPath, err)
		os.Exit(1)
	}

	target := chooseOutputPath(inputPath, *outPath, *inPlace)
	if err := writeOutput(target, cleaned, inputPath, *inPlace, *backup); err != nil {
		fmt.Fprintf(os.Stderr, "error writing output: %v\n", err)
		os.Exit(1)
	}

	elapsed := time.Since(start)

	if *jsonOut {
		emitJSON(os.Stdout, inputPath, target, report, elapsed)
		return
	}
	if !*quiet {
		emitHuman(os.Stderr, inputPath, target, report, elapsed, *verbose)
	}
}

// chooseOutputPath returns the path the cleaned bytes should be written to.
func chooseOutputPath(input, explicit string, inPlace bool) string {
	if inPlace {
		return input
	}
	if explicit != "" {
		return explicit
	}
	dir := filepath.Dir(input)
	base := filepath.Base(input)
	return filepath.Join(dir, "clean_"+base)
}

// writeOutput writes the cleaned bytes to disk. In-place writes go through
// a same-directory temp file and an atomic rename to avoid leaving a
// partial file if the process is interrupted.
func writeOutput(target string, data []byte, original string, inPlace, backup bool) error {
	if !inPlace {
		return os.WriteFile(target, data, 0o644)
	}

	if backup {
		bak := original + ".bak"
		// os.Rename is atomic within the same filesystem.
		if err := os.Rename(original, bak); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
	}

	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".aimetaclean-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// ---------------------------------------------------------------------------
// Output formatting
// ---------------------------------------------------------------------------

type jsonReport struct {
	Input      string        `json:"input"`
	Output     string        `json:"output"`
	FileType   string        `json:"file_type"`
	InputSize  int           `json:"input_size"`
	OutputSize int           `json:"output_size"`
	BytesSaved int           `json:"bytes_saved"`
	Removed    []RemovedItem `json:"removed"`
	ElapsedMS  float64       `json:"elapsed_ms"`
}

func emitJSON(w *os.File, input, output string, r *CleanReport, elapsed time.Duration) {
	rep := jsonReport{
		Input:      input,
		Output:     output,
		FileType:   r.FileType,
		InputSize:  r.InputSize,
		OutputSize: r.OutputSize,
		BytesSaved: r.BytesSaved(),
		Removed:    r.Removed,
		ElapsedMS:  float64(elapsed.Microseconds()) / 1000.0,
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rep)
}

func emitHuman(w *os.File, input, output string, r *CleanReport, elapsed time.Duration, verbose bool) {
	fmt.Fprintf(w, "Input:      %s (%s, %s)\n", input, r.FileType, fmtBytes(r.InputSize))
	fmt.Fprintf(w, "Output:     %s (%s)\n", output, fmtBytes(r.OutputSize))

	saved := r.BytesSaved()
	switch {
	case len(r.Removed) == 0:
		fmt.Fprintf(w, "Result:     no metadata removed (file was already clean)\n")
	case saved == 0:
		fmt.Fprintf(w, "Result:     %d item(s) neutered in place\n", len(r.Removed))
	default:
		pct := float64(saved) * 100 / float64(r.InputSize)
		fmt.Fprintf(w, "Result:     %d item(s) removed, %s saved (%.1f%%)\n",
			len(r.Removed), fmtBytes(saved), pct)
	}
	fmt.Fprintf(w, "Elapsed:    %s\n", elapsed.Round(time.Microsecond))

	if verbose && len(r.Removed) > 0 {
		fmt.Fprintln(w, "\nRemoved:")
		// Group by Kind for readability.
		byKind := map[string][]RemovedItem{}
		var order []string
		for _, it := range r.Removed {
			if _, seen := byKind[it.Kind]; !seen {
				order = append(order, it.Kind)
			}
			byKind[it.Kind] = append(byKind[it.Kind], it)
		}
		for _, kind := range order {
			fmt.Fprintf(w, "  %s:\n", kind)
			for _, it := range byKind[kind] {
				reason := it.Reason
				if reason == "" {
					reason = "(no reason recorded)"
				}
				fmt.Fprintf(w, "    - %-8s at 0x%X (%s) — %s\n",
					it.Name, it.Offset, fmtBytes(it.Size), reason)
			}
		}
	}
}

func fmtBytes(n int) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for x := int64(n) / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	return strings.TrimRight(strings.TrimRight(
		fmt.Sprintf("%.2f", float64(n)/float64(div)), "0"), ".") +
		" " + string("KMGTPE"[exp]) + "B"
}
