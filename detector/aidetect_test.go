package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTemp writes data to a temporary file with the given basename and
// returns its path.
func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// findSignal returns the first signal with the given source, or nil.
func findSignal(sigs []Signal, source string) *Signal {
	for i := range sigs {
		if sigs[i].Source == source {
			return &sigs[i]
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// File-type detection
// ---------------------------------------------------------------------------

func TestFileTypeDetection(t *testing.T) {
	cases := []struct {
		name, want string
		data       []byte
	}{
		{"png", "png", []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0}},
		{"jpeg", "jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE0}},
		{"gif", "gif", []byte("GIF89a")},
		{"webp", "webp", append(append([]byte("RIFF"), []byte{0, 0, 0, 0}...), []byte("WEBP")...)},
		{"unknown", "unknown", []byte{0, 1, 2, 3, 4, 5, 6, 7}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := detectFileType(c.data); got != c.want {
				t.Fatalf("detectFileType(%s) = %q, want %q", c.name, got, c.want)
			}
		})
	}
}

func TestISOBMFFDetection(t *testing.T) {
	// ftyp box: size(4) + "ftyp" + brand(4) + ...
	build := func(brand string) []byte {
		b := []byte{0, 0, 0, 24}
		b = append(b, []byte("ftyp")...)
		b = append(b, []byte(brand)...)
		// minor version + compat brands
		b = append(b, 0, 0, 0, 0)
		b = append(b, []byte("mif1")...)
		b = append(b, []byte("heic")...)
		return b
	}
	cases := map[string]string{"heic": "heic", "avif": "avif", "mif1": "heif"}
	for brand, want := range cases {
		if got := detectFileType(build(brand)); got != want {
			t.Errorf("brand %q: got %q want %q", brand, got, want)
		}
	}
}

// ---------------------------------------------------------------------------
// C2PA / JUMBF
// ---------------------------------------------------------------------------

func TestC2PAEmbeddedInPNG(t *testing.T) {
	jumbf := buildFakeC2PAJUMBF("OpenAI DALL-E 3", true)
	png := buildPNG([]pngChunk{cabxChunk(jumbf)})
	tmp := writeTemp(t, "test.png", png)
	res := Analyze(tmp, 1)

	if !res.IsAI {
		t.Fatalf("expected IsAI=true, got false; signals=%+v", res.Signals)
	}
	if res.Confidence != "definite" {
		t.Fatalf("confidence: got %q, want %q", res.Confidence, "definite")
	}
	if !strings.Contains(strings.ToLower(res.Generator), "openai") {
		t.Fatalf("generator %q should contain 'openai'", res.Generator)
	}
	sig := findSignal(res.Signals, "c2pa")
	if sig == nil {
		t.Fatal("no c2pa signal emitted")
	}
	if sig.Location == "" || sig.Field == "" || sig.Value == "" {
		t.Errorf("missing provenance: location=%q field=%q value=%q",
			sig.Location, sig.Field, sig.Value)
	}
	if sig.FileOffset < 0 {
		t.Errorf("c2pa FileOffset should be >= 0, got %d", sig.FileOffset)
	}
	if !strings.Contains(sig.Detail, "AI-generation assertion") {
		t.Errorf("c2pa Detail should mention AI-generation assertion; got %q", sig.Detail)
	}
}

func TestC2PAInJPEGAPP11(t *testing.T) {
	jumbf := buildFakeC2PAJUMBF("Adobe Firefly", true)
	// JPEG APP11 layout: 2-byte CI + 2-byte En + 4-byte Z + JUMBF
	app11Data := append([]byte{0x4A, 0x50, 0, 0, 0, 0, 0, 0}, jumbf...)
	jpg := buildJPEG([]jpegSegment{{marker: 0xEB, data: app11Data}})
	tmp := writeTemp(t, "test.jpg", jpg)
	res := Analyze(tmp, 0)
	if !res.IsAI || res.Confidence != "definite" {
		t.Fatalf("expected IsAI=true definite, got isAI=%v conf=%q", res.IsAI, res.Confidence)
	}
	if !strings.Contains(res.Generator, "Firefly") {
		t.Errorf("generator should mention Firefly, got %q", res.Generator)
	}
	if findSignal(res.Signals, "c2pa") == nil {
		t.Error("no c2pa signal found")
	}
}

// ---------------------------------------------------------------------------
// XMP
// ---------------------------------------------------------------------------

func TestXMPCreatorTool(t *testing.T) {
	xmp := buildXMPPacket(
		`<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" ` +
			`xmp:CreatorTool="Adobe Firefly v2.5"/>`)
	png := buildPNG([]pngChunk{itxtChunk("XML:com.adobe.xmp", string(xmp))})
	tmp := writeTemp(t, "ff.png", png)
	res := Analyze(tmp, 0)

	if !res.IsAI {
		t.Fatalf("expected IsAI=true, got false; signals=%+v", res.Signals)
	}
	if !strings.Contains(strings.ToLower(res.Generator), "firefly") {
		t.Errorf("generator should mention firefly, got %q", res.Generator)
	}
	sig := findSignal(res.Signals, "xmp")
	if sig == nil {
		t.Fatal("no xmp signal")
	}
	if !strings.Contains(sig.Field, "CreatorTool") {
		t.Errorf("field should mention CreatorTool, got %q", sig.Field)
	}
	if !strings.Contains(sig.Value, "Firefly") {
		t.Errorf("value should contain Firefly, got %q", sig.Value)
	}
	if !strings.Contains(strings.ToLower(sig.Match), "firefly") {
		t.Errorf("match should contain firefly, got %q", sig.Match)
	}
}

func TestIPTCDigitalSourceType(t *testing.T) {
	body := `<rdf:Description xmlns:Iptc4xmpExt="http://iptc.org/std/Iptc4xmpExt/2008-02-29/">` +
		`<Iptc4xmpExt:DigitalSourceType>http://cv.iptc.org/newscodes/digitalsourcetype/trainedAlgorithmicMedia</Iptc4xmpExt:DigitalSourceType>` +
		`</rdf:Description>`
	xmp := buildXMPPacket(body)
	png := buildPNG([]pngChunk{itxtChunk("XML:com.adobe.xmp", string(xmp))})
	tmp := writeTemp(t, "iptc.png", png)
	res := Analyze(tmp, 0)

	if !res.IsAI || res.Confidence != "definite" {
		t.Fatalf("expected definite AI, got isAI=%v conf=%q", res.IsAI, res.Confidence)
	}
	sig := findSignal(res.Signals, "xmp")
	if sig == nil {
		t.Fatal("no xmp signal")
	}
	if !strings.Contains(sig.Value, "trainedAlgorithmicMedia") {
		t.Errorf("xmp Value should contain trainedAlgorithmicMedia, got %q", sig.Value)
	}
}

// ---------------------------------------------------------------------------
// EXIF
// ---------------------------------------------------------------------------

func TestEXIFSoftwarePNG(t *testing.T) {
	exif := buildEXIF("Midjourney v6")
	png := buildPNG([]pngChunk{exifChunk(exif)})
	tmp := writeTemp(t, "mj.png", png)
	res := Analyze(tmp, 0)

	if !res.IsAI {
		t.Fatalf("expected IsAI=true")
	}
	if !strings.Contains(strings.ToLower(res.Generator), "midjourney") {
		t.Errorf("generator should mention Midjourney, got %q", res.Generator)
	}
	sig := findSignal(res.Signals, "exif")
	if sig == nil {
		t.Fatal("no exif signal")
	}
	if !strings.Contains(sig.Field, "Software") {
		t.Errorf("field should mention Software, got %q", sig.Field)
	}
	if !strings.Contains(sig.Value, "Midjourney") {
		t.Errorf("value should mention Midjourney, got %q", sig.Value)
	}
	if sig.FileOffset < 0 {
		t.Errorf("FileOffset should be >= 0, got %d", sig.FileOffset)
	}
}

func TestEXIFInJPEG(t *testing.T) {
	exif := buildEXIF("Midjourney v6")
	jpg := buildJPEG([]jpegSegment{jpegAPP1EXIF(exif)})
	tmp := writeTemp(t, "mj.jpg", jpg)
	res := Analyze(tmp, 0)
	if !res.IsAI {
		t.Fatalf("expected IsAI=true")
	}
	if findSignal(res.Signals, "exif") == nil {
		t.Error("no exif signal from JPEG APP1")
	}
}

// ---------------------------------------------------------------------------
// PNG text chunks
// ---------------------------------------------------------------------------

func TestSDParametersInTEXt(t *testing.T) {
	blob := "masterpiece, 1girl\nNegative prompt: low quality\n" +
		"Steps: 30, Sampler: Euler a, CFG scale: 7.5, " +
		"Seed: 12345, Model hash: abc123, Model: sd_xl_base, Version: 1.6.0"
	png := buildPNG([]pngChunk{textChunk("parameters", blob)})
	tmp := writeTemp(t, "sd.png", png)
	res := Analyze(tmp, 0)

	if !res.IsAI {
		t.Fatalf("expected IsAI=true, signals=%+v", res.Signals)
	}
	if !strings.Contains(res.Generator, "Stable Diffusion") {
		t.Errorf("generator should mention Stable Diffusion, got %q", res.Generator)
	}
	sig := findSignal(res.Signals, "png-text")
	if sig == nil {
		t.Fatal("no png-text signal")
	}
	if sig.Field != "parameters" {
		t.Errorf("field=%q, want 'parameters'", sig.Field)
	}
	if sig.FileOffset < 0 {
		t.Errorf("FileOffset should be >= 0, got %d", sig.FileOffset)
	}
	if sig.Match == "" {
		t.Error("Match should be set")
	}
}

func TestComfyUIWorkflow(t *testing.T) {
	workflow := `{"1":{"class_type":"CheckpointLoaderSimple","inputs":{"ckpt_name":"sdxl.safetensors"}},` +
		`"2":{"class_type":"KSampler","inputs":{"sampler_name":"euler"}}}`
	png := buildPNG([]pngChunk{textChunk("workflow", workflow)})
	tmp := writeTemp(t, "comfy.png", png)
	res := Analyze(tmp, 0)
	if !res.IsAI {
		t.Fatalf("expected IsAI=true for ComfyUI workflow, signals=%+v", res.Signals)
	}
	if !strings.Contains(res.Generator, "ComfyUI") {
		t.Errorf("generator should mention ComfyUI, got %q", res.Generator)
	}
}

func TestNovelAIComment(t *testing.T) {
	comment := `{"steps":28,"sampler":"k_euler_ancestral","sm":true,"sm_dyn":false,"signed_hash":"abc","uc":"low quality"}`
	png := buildPNG([]pngChunk{textChunk("Comment", comment)})
	tmp := writeTemp(t, "nai.png", png)
	res := Analyze(tmp, 0)
	if !res.IsAI {
		t.Fatalf("expected IsAI=true for NovelAI Comment, signals=%+v", res.Signals)
	}
	if !strings.Contains(res.Generator, "NovelAI") {
		t.Errorf("generator should mention NovelAI, got %q", res.Generator)
	}
}

// ---------------------------------------------------------------------------
// Filename heuristics
// ---------------------------------------------------------------------------

func TestFilenameOnly(t *testing.T) {
	png := buildPNG(nil)
	tmp := writeTemp(t, "midjourney_image_xyz.png", png)
	res := Analyze(tmp, 0)
	if res.IsAI {
		t.Fatalf("filename hint alone should not flip IsAI; got true, signals=%+v", res.Signals)
	}
	if res.Confidence != "hint" {
		t.Fatalf("confidence: got %q, want hint", res.Confidence)
	}
	if findSignal(res.Signals, "filename") == nil {
		t.Errorf("no filename signal found; signals=%+v", res.Signals)
	}
}

// ---------------------------------------------------------------------------
// Clean-input baselines
// ---------------------------------------------------------------------------

func TestCleanPNGProducesNothing(t *testing.T) {
	png := buildPNG(nil)
	tmp := writeTemp(t, "clean.png", png)
	res := Analyze(tmp, 0)
	if res.IsAI {
		t.Fatalf("clean PNG marked as AI; signals=%+v", res.Signals)
	}
	if len(res.Signals) > 0 {
		t.Errorf("clean PNG should produce no signals, got %+v", res.Signals)
	}
}

func TestStrippedMetadataMissed(t *testing.T) {
	png := buildPNG(nil)
	tmp := writeTemp(t, "screenshot_2024_01_15.png", png)
	res := Analyze(tmp, 0)
	if res.IsAI {
		t.Fatalf("stripped-metadata PNG with neutral filename should not be AI")
	}
}

// ---------------------------------------------------------------------------
// Verbose / hex output
// ---------------------------------------------------------------------------

func TestHexWindowVerbosity(t *testing.T) {
	exif := buildEXIF("Midjourney v6")
	png := buildPNG([]pngChunk{exifChunk(exif)})
	tmp := writeTemp(t, "mj.png", png)
	res := Analyze(tmp, 2)
	sig := findSignal(res.Signals, "exif")
	if sig == nil {
		t.Fatal("no exif signal")
	}
	if sig.Hex == "" {
		t.Errorf("Hex should be populated at verbosity=2; got empty")
	}
	if !strings.Contains(sig.Hex, "[+0x") {
		t.Errorf("Hex should contain offset prefix; got %q", sig.Hex)
	}
}

// ---------------------------------------------------------------------------
// Classifier
// ---------------------------------------------------------------------------

func TestClassifyToolString(t *testing.T) {
	cases := []struct {
		in     string
		wantAI bool
		want   string
	}{
		{"Adobe Firefly v2.5", true, "firefly"},
		{"DALL·E 3", true, "openai"},
		{"OpenAI gpt-image-1", true, "openai"},
		{"Midjourney", true, "midjourney"},
		{"Stable Diffusion 1.5", true, "stable diffusion"},
		{"ComfyUI", true, "comfyui"},
		{"Google Imagen 3", true, "imagen"},
		{"NovelAI", true, "novelai"},
		{"InvokeAI", true, "invokeai"},
		{"Adobe Photoshop 25.0", false, ""},
		{"iPhone 15 Pro", false, ""},
		{"", false, ""},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got, isAI := classifyToolString(c.in)
			if isAI != c.wantAI {
				t.Errorf("classifyToolString(%q) isAI=%v, want %v (got name=%q)",
					c.in, isAI, c.wantAI, got)
			}
			if c.wantAI && !strings.Contains(strings.ToLower(got), c.want) {
				t.Errorf("classifyToolString(%q) name=%q, want contains %q",
					c.in, got, c.want)
			}
		})
	}
}

func TestFLUXRequiresContext(t *testing.T) {
	// "FLUX" alone shouldn't trigger (would false-positive on unrelated software).
	if _, isAI := classifyToolString("flux"); isAI {
		t.Errorf("bare 'flux' should not classify as AI without Black Forest / BFL context")
	}
	if name, isAI := classifyToolString("FLUX.1 by Black Forest Labs"); !isAI || !strings.Contains(name, "FLUX") {
		t.Errorf("FLUX + Black Forest Labs should classify, got name=%q isAI=%v", name, isAI)
	}
}

// ---------------------------------------------------------------------------
// Cross-signal consistency
// ---------------------------------------------------------------------------

func TestConsistencyCameraVsAI(t *testing.T) {
	// Build a PNG with EXIF claiming a Leica + C2PA claiming DALL-E.
	exif := buildEXIF("Leica M11-P")
	jumbf := buildFakeC2PAJUMBF("OpenAI DALL-E 3", true)
	png := buildPNG([]pngChunk{
		exifChunk(exif),
		cabxChunk(jumbf),
	})
	tmp := writeTemp(t, "tampered.png", png)
	res := Analyze(tmp, 0)

	if !res.IsAI {
		t.Fatalf("expected IsAI=true (C2PA AI assertion); got false")
	}
	// Find a consistency signal flagging the contradiction.
	var found bool
	for _, s := range res.Signals {
		if s.Source == "consistency" && strings.Contains(s.Detail, "Contradictory provenance") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected a consistency signal flagging camera-vs-AI mismatch; signals=%+v", res.Signals)
	}
}

// ---------------------------------------------------------------------------
// WebP coverage
// ---------------------------------------------------------------------------

func TestWebPCarriesXMP(t *testing.T) {
	xmp := buildXMPPacket(
		`<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:CreatorTool="Adobe Firefly"/>`)
	wp := buildWebP([]webpChunk{{fourcc: "XMP ", data: xmp}})
	tmp := writeTemp(t, "ff.webp", wp)
	res := Analyze(tmp, 0)
	if res.FileType != "webp" {
		t.Fatalf("expected file type webp, got %q", res.FileType)
	}
	if !res.IsAI {
		t.Fatalf("expected IsAI=true from WebP XMP; signals=%+v", res.Signals)
	}
	if !strings.Contains(strings.ToLower(res.Generator), "firefly") {
		t.Errorf("expected Firefly generator, got %q", res.Generator)
	}
}

func TestWebPCarriesEXIF(t *testing.T) {
	exif := buildEXIF("Midjourney v6")
	wp := buildWebP([]webpChunk{{fourcc: "EXIF", data: exif}})
	tmp := writeTemp(t, "mj.webp", wp)
	res := Analyze(tmp, 0)
	if !res.IsAI {
		t.Fatalf("expected IsAI=true from WebP EXIF; signals=%+v", res.Signals)
	}
}
