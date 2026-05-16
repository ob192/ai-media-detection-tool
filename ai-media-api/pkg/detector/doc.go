// Package detector wraps the aidetect logic as an importable library.
// The source files from the detector/ directory are copied here verbatim
// with the package declaration changed from "main" to "detector".
//
// Public surface:
//   - Analyze(path string, verbosity int) Result
//   - Result, Signal (re-exported types)
package detector
