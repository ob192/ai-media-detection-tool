package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// ---------------------------------------------------------------------------
// Benchmark helpers
// ---------------------------------------------------------------------------

// makePNGWithC2PA builds a PNG containing a full C2PA/JUMBF manifest.
func makePNGWithC2PA(b *testing.B, generator string) string {
	b.Helper()
	jumbf := buildFakeC2PAJUMBF(generator, true)
	png := buildPNG([]pngChunk{cabxChunk(jumbf)})
	return writeTempB(b, "bench_c2pa.png", png)
}

// makePNGWithEXIF builds a PNG with an EXIF chunk.
func makePNGWithEXIF(b *testing.B, software string) string {
	b.Helper()
	png := buildPNG([]pngChunk{exifChunk(buildEXIF(software))})
	return writeTempB(b, "bench_exif.png", png)
}

// makePNGWithXMP builds a PNG with an XMP iTXt chunk.
func makePNGWithXMP(b *testing.B, tool string) string {
	b.Helper()
	xmp := buildXMPPacket(
		`<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:CreatorTool="` + tool + `"/>`)
	png := buildPNG([]pngChunk{itxtChunk("XML:com.adobe.xmp", string(xmp))})
	return writeTempB(b, "bench_xmp.png", png)
}

// makePNGWithSDParams builds a PNG with a Stable Diffusion parameters chunk.
func makePNGWithSDParams(b *testing.B) string {
	b.Helper()
	blob := "masterpiece, best quality, 1girl\n" +
		"Negative prompt: low quality, bad anatomy\n" +
		"Steps: 30, Sampler: Euler a, CFG scale: 7, Seed: 42, " +
		"Model hash: abc123, Model: realisticVisionV51, Version: 1.7.0"
	png := buildPNG([]pngChunk{textChunk("parameters", blob)})
	return writeTempB(b, "bench_sd.png", png)
}

// makeCleanPNG builds a minimal PNG with no AI signals.
func makeCleanPNG(b *testing.B) string {
	b.Helper()
	return writeTempB(b, "bench_clean.png", buildPNG(nil))
}

// makeJPEGWithC2PA builds a JPEG with a C2PA APP11 segment.
func makeJPEGWithC2PA(b *testing.B, generator string) string {
	b.Helper()
	jumbf := buildFakeC2PAJUMBF(generator, true)
	app11 := append([]byte{0x4A, 0x50, 0, 0, 0, 0, 0, 0}, jumbf...)
	jpg := buildJPEG([]jpegSegment{{marker: 0xEB, data: app11}})
	return writeTempB(b, "bench_c2pa.jpg", jpg)
}

// makeWebPWithXMP builds a WebP file carrying XMP metadata.
func makeWebPWithXMP(b *testing.B, tool string) string {
	b.Helper()
	xmp := buildXMPPacket(
		`<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:CreatorTool="` + tool + `"/>`)
	wp := buildWebP([]webpChunk{{fourcc: "XMP ", data: xmp}})
	return writeTempB(b, "bench_xmp.webp", wp)
}

// writeTempB writes data to a temporary file for use in benchmarks.
func writeTempB(b *testing.B, name string, data []byte) string {
	b.Helper()
	dir := b.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		b.Fatal(err)
	}
	return p
}

// ---------------------------------------------------------------------------
// Top-level Analyze benchmarks
// ---------------------------------------------------------------------------

// BenchmarkAnalyze_CleanPNG measures overhead for a file with no signals —
// the baseline / best-case path.
func BenchmarkAnalyze_CleanPNG(b *testing.B) {
	path := makeCleanPNG(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// BenchmarkAnalyze_C2PA_PNG measures the full pipeline for a PNG carrying
// a complete JUMBF/C2PA manifest.
func BenchmarkAnalyze_C2PA_PNG(b *testing.B) {
	path := makePNGWithC2PA(b, "OpenAI DALL-E 3")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// BenchmarkAnalyze_C2PA_JPEG measures C2PA detection in a JPEG APP11 segment.
func BenchmarkAnalyze_C2PA_JPEG(b *testing.B) {
	path := makeJPEGWithC2PA(b, "Adobe Firefly")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// BenchmarkAnalyze_EXIF_PNG measures EXIF detection in a PNG eXIf chunk.
func BenchmarkAnalyze_EXIF_PNG(b *testing.B) {
	path := makePNGWithEXIF(b, "Midjourney v6")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// BenchmarkAnalyze_XMP_PNG measures XMP parsing in a PNG iTXt chunk.
func BenchmarkAnalyze_XMP_PNG(b *testing.B) {
	path := makePNGWithXMP(b, "Adobe Firefly v3.0")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// BenchmarkAnalyze_SDParams_PNG measures SD parameters blob detection.
func BenchmarkAnalyze_SDParams_PNG(b *testing.B) {
	path := makePNGWithSDParams(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// BenchmarkAnalyze_WebP_XMP measures the full pipeline for a WebP file.
func BenchmarkAnalyze_WebP_XMP(b *testing.B) {
	path := makeWebPWithXMP(b, "Adobe Firefly")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// BenchmarkAnalyze_AllSignals measures the worst-case scenario: a file with
// contradictory signals triggering every detector + consistency check.
func BenchmarkAnalyze_AllSignals(b *testing.B) {
	exif := buildEXIF("Leica M11-P")
	jumbf := buildFakeC2PAJUMBF("OpenAI DALL-E 3", true)
	xmp := buildXMPPacket(
		`<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:CreatorTool="Adobe Firefly"/>`)
	blob := "masterpiece\nNegative prompt: bad\nSteps: 20, Sampler: Euler a, CFG scale: 7, Model hash: x"
	png := buildPNG([]pngChunk{
		cabxChunk(jumbf),
		exifChunk(exif),
		itxtChunk("XML:com.adobe.xmp", string(xmp)),
		textChunk("parameters", blob),
	})
	path := writeTempB(b, "bench_all.png", png)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// BenchmarkAnalyze_VerboseHex measures verbosity=2, which adds hex-window
// computation for every signal.
func BenchmarkAnalyze_VerboseHex(b *testing.B) {
	path := makePNGWithC2PA(b, "Midjourney v6")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 2)
	}
}

// BenchmarkAnalyze_FilenameOnly measures the filename-heuristic path when
// no metadata signals fire.
func BenchmarkAnalyze_FilenameOnly(b *testing.B) {
	png := buildPNG(nil)
	path := writeTempB(b, "midjourney_abc123.png", png)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// ---------------------------------------------------------------------------
// Sub-component benchmarks — isolate individual detectors
// ---------------------------------------------------------------------------

// BenchmarkParseFile benchmarks container parsing only (no detection).
func BenchmarkParseFile_PNG_C2PA(b *testing.B) {
	jumbf := buildFakeC2PAJUMBF("OpenAI DALL-E 3", true)
	data := buildPNG([]pngChunk{cabxChunk(jumbf)})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		parseFile(data)
	}
}

func BenchmarkParseFile_JPEG(b *testing.B) {
	jumbf := buildFakeC2PAJUMBF("Adobe Firefly", false)
	app11 := append([]byte{0x4A, 0x50, 0, 0, 0, 0, 0, 0}, jumbf...)
	data := buildJPEG([]jpegSegment{{marker: 0xEB, data: app11}})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		parseFile(data)
	}
}

func BenchmarkParseFile_WebP(b *testing.B) {
	xmp := buildXMPPacket(`<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:CreatorTool="Adobe Firefly"/>`)
	data := buildWebP([]webpChunk{{fourcc: "XMP ", data: xmp}})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		parseFile(data)
	}
}

// BenchmarkDetectC2PA isolates the C2PA detector.
func BenchmarkDetectC2PA(b *testing.B) {
	jumbf := buildFakeC2PAJUMBF("OpenAI DALL-E 3", true)
	data := buildPNG([]pngChunk{cabxChunk(jumbf)})
	pf := parseFile(data)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		detectC2PA(pf, 0)
	}
}

// BenchmarkDetectEXIF isolates the EXIF detector.
func BenchmarkDetectEXIF(b *testing.B) {
	data := buildPNG([]pngChunk{exifChunk(buildEXIF("Midjourney v6"))})
	pf := parseFile(data)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		detectEXIF(pf, 0)
	}
}

// BenchmarkDetectXMP isolates the XMP detector.
func BenchmarkDetectXMP(b *testing.B) {
	xmp := buildXMPPacket(
		`<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:CreatorTool="Adobe Firefly v3"/>`)
	data := buildPNG([]pngChunk{itxtChunk("XML:com.adobe.xmp", string(xmp))})
	pf := parseFile(data)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		detectXMP(pf, 0)
	}
}

// BenchmarkDetectPNGText isolates the PNG text detector.
func BenchmarkDetectPNGText(b *testing.B) {
	blob := "best quality\nNegative prompt: low quality\n" +
		"Steps: 30, Sampler: Euler a, CFG scale: 7, Seed: 1, Model hash: abc, Model: sdxl"
	data := buildPNG([]pngChunk{textChunk("parameters", blob)})
	pf := parseFile(data)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		detectPNGText(pf, 0)
	}
}

// BenchmarkDetectConsistency isolates the consistency checker with a
// realistic pre-built signal set.
func BenchmarkDetectConsistency(b *testing.B) {
	signals := []Signal{
		{Source: "exif", Generator: "Leica Camera", Confidence: "hint"},
		{Source: "c2pa", Generator: "OpenAI (DALL-E / ChatGPT image)", Confidence: "definite"},
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		detectConsistency(signals)
	}
}

// ---------------------------------------------------------------------------
// Classifier micro-benchmarks
// ---------------------------------------------------------------------------

// BenchmarkClassifyToolString_Hit measures a hit in the classifier.
func BenchmarkClassifyToolString_Hit(b *testing.B) {
	for i := 0; i < b.N; i++ {
		classifyToolString("Adobe Firefly v2.5")
	}
}

// BenchmarkClassifyToolString_Miss measures a miss (real camera software).
func BenchmarkClassifyToolString_Miss(b *testing.B) {
	for i := 0; i < b.N; i++ {
		classifyToolString("Adobe Photoshop 25.0")
	}
}

// BenchmarkClassifyToolString_RequireAll measures a multi-keyword rule.
func BenchmarkClassifyToolString_RequireAll(b *testing.B) {
	for i := 0; i < b.N; i++ {
		classifyToolString("FLUX.1 by Black Forest Labs")
	}
}

// BenchmarkClassifyToolString_Empty measures the early-exit on empty input.
func BenchmarkClassifyToolString_Empty(b *testing.B) {
	for i := 0; i < b.N; i++ {
		classifyToolString("")
	}
}

// BenchmarkDetectFilename measures filename-pattern matching.
func BenchmarkDetectFilename_Hit(b *testing.B) {
	for i := 0; i < b.N; i++ {
		detectFilename("chatgpt-image-abc123.png")
	}
}

func BenchmarkDetectFilename_Miss(b *testing.B) {
	for i := 0; i < b.N; i++ {
		detectFilename("screenshot_2024_01_15.png")
	}
}

// ---------------------------------------------------------------------------
// JUMBF / C2PA micro-benchmarks
// ---------------------------------------------------------------------------

// BenchmarkParseJUMBF measures JUMBF tree parsing alone.
func BenchmarkParseJUMBF(b *testing.B) {
	data := buildFakeC2PAJUMBF("OpenAI DALL-E 3", true)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ParseJUMBF(data, 0)
	}
}

// BenchmarkAnalyzeC2PA measures C2PA info extraction from a parsed tree.
func BenchmarkAnalyzeC2PA(b *testing.B) {
	data := buildFakeC2PAJUMBF("OpenAI DALL-E 3", true)
	tree := ParseJUMBF(data, 0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		AnalyzeC2PA(tree)
	}
}

// BenchmarkParseTIFF measures EXIF/TIFF IFD walking.
func BenchmarkParseTIFF(b *testing.B) {
	tiff := buildEXIF("Midjourney v6")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		parseTIFF(tiff)
	}
}

// ---------------------------------------------------------------------------
// Parallelism benchmark — mirrors the goroutine fan-out in Analyze()
// ---------------------------------------------------------------------------

// BenchmarkAnalyze_Parallel runs Analyze in parallel goroutines to verify
// there are no data races and to measure throughput under concurrency.
func BenchmarkAnalyze_Parallel(b *testing.B) {
	path := makePNGWithC2PA(b, "OpenAI DALL-E 3")
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			Analyze(path, 0)
		}
	})
}

// ---------------------------------------------------------------------------
// Scaling benchmarks — payload size sensitivity
// ---------------------------------------------------------------------------

// BenchmarkAnalyze_LargeSDParams benchmarks detection with an unusually
// large Stable Diffusion parameters blob (simulates long prompt + lora list).
func BenchmarkAnalyze_LargeSDParams(b *testing.B) {
	loras := ""
	for i := 0; i < 50; i++ {
		loras += fmt.Sprintf("<lora:model_%d:0.8>, ", i)
	}
	blob := loras + "masterpiece, 1girl\n" +
		"Negative prompt: low quality, worst quality\n" +
		"Steps: 30, Sampler: DPM++ 2M Karras, CFG scale: 7, Seed: 999999999, " +
		"Model hash: deadbeef, Model: juggernautXL_v9, Version: 1.9.4"
	png := buildPNG([]pngChunk{textChunk("parameters", blob)})
	path := writeTempB(b, "bench_large_sd.png", png)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// BenchmarkAnalyze_ManyChunks benchmarks a PNG with many text chunks
// (simulates ComfyUI workflow graphs with many nodes).
func BenchmarkAnalyze_ManyChunks(b *testing.B) {
	chunks := make([]pngChunk, 0, 30)
	for i := 0; i < 25; i++ {
		chunks = append(chunks, textChunk(
			fmt.Sprintf("custom_key_%d", i),
			fmt.Sprintf("some random metadata value %d", i),
		))
	}
	// Add the triggering chunk at the end.
	workflow := `{"1":{"class_type":"CheckpointLoaderSimple","inputs":{"ckpt_name":"sdxl.safetensors"}},` +
		`"2":{"class_type":"KSampler","inputs":{"sampler_name":"euler"}}}`
	chunks = append(chunks, textChunk("workflow", workflow))
	png := buildPNG(chunks)
	path := writeTempB(b, "bench_many_chunks.png", png)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// ---------------------------------------------------------------------------
// Memory allocation benchmarks
// ---------------------------------------------------------------------------

// BenchmarkAnalyze_Allocs reports allocation counts for key paths via
// b.ReportAllocs() (enabled by default with -benchmem).
func BenchmarkAnalyze_Allocs_Clean(b *testing.B) {
	path := makeCleanPNG(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

func BenchmarkAnalyze_Allocs_C2PA(b *testing.B) {
	path := makePNGWithC2PA(b, "Adobe Firefly")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

func BenchmarkAnalyze_Allocs_SDParams(b *testing.B) {
	path := makePNGWithSDParams(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(path, 0)
	}
}

// ---------------------------------------------------------------------------
// Helper — runtime info (printed once per run)
// ---------------------------------------------------------------------------

func TestBenchmarkInfo(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping in short mode")
	}
	t.Logf("GOMAXPROCS=%d  NumCPU=%d", runtime.GOMAXPROCS(0), runtime.NumCPU())
}
