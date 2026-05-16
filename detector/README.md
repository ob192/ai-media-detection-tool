# aidetect

**Detect AI-generated images by reading the metadata they leave behind.**

`aidetect` is a zero-dependency Go CLI that inspects image files for cryptographic provenance manifests, embedded tool signatures, and structural fingerprints left by AI generators. It is fast, single-binary, scriptable, and produces machine-readable output with byte-level attribution so you can verify every claim it makes.

It does not look at pixels. It does not call out to a model. It reads what generators *put into the file themselves* — and increasingly, they put in a lot.

```
$ aidetect path/to/image.png
File:       path/to/image.png
Type:       png
Verdict:    AI-GENERATED (confidence: definite)
Generator:  OpenAI (DALL-E / ChatGPT image)
```

---

## Why metadata-based detection works

The last two years quietly changed the economics of image provenance. Three things happened in parallel:

1. **C2PA Content Credentials** — a cryptographically signed manifest format defined by Adobe, Microsoft, the BBC, Sony, Leica, OpenAI, Google, and a few dozen other organizations — became the default provenance carrier for major AI products. ChatGPT image generation, Adobe Firefly, Microsoft Designer, Google's Gemini, and an increasing fraction of camera firmware now embed C2PA manifests at file creation time.

2. **IPTC** (the standards body behind newsroom photo metadata since the 1990s) defined a `DigitalSourceType` vocabulary that includes the URI `http://cv.iptc.org/newscodes/digitalsourcetype/trainedAlgorithmicMedia`. This is the canonical XMP-level "this is AI" flag, and most C2PA-emitting tools also write it.

3. **Open-source AI tooling** (Automatic1111, ComfyUI, Fooocus, InvokeAI, NovelAI) has always written its full generation parameters — prompt, model hash, sampler, seed — into PNG text chunks. This was never an attempt at provenance; it was a convenience for reproducing images. But it makes their output trivially identifiable.

The upshot: a serious fraction of AI images in the wild already carry self-declaratory metadata. Not because anyone is trying to be transparent, but because the tools default to it and most users never strip it. `aidetect` is the tool that reads it.

This approach has obvious limits — anyone determined to hide AI provenance can strip metadata in seconds — but those limits are well-understood and discussed in the [Limitations](#limitations) section. The point of `aidetect` is to catch the 90% of cases where nobody bothered to scrub.

---

## What it detects

Five signal sources, ranked by how trustworthy a positive hit is:

| Source | Confidence | What it sees |
|---|---|---|
| **C2PA** | definite | Cryptographically signed provenance manifests in JUMBF boxes (the formal industry standard) |
| **XMP IPTC** | strong–definite | `DigitalSourceType=trainedAlgorithmicMedia` and friends; `xmp:CreatorTool`; software-agent history |
| **EXIF** | strong | `Software`, `Make`, `Model`, `UserComment` in standard TIFF tags and the EXIF SubIFD |
| **PNG text chunks** | moderate | `tEXt`/`zTXt`/`iTXt` payloads from SD WebUI, ComfyUI, NovelAI, InvokeAI, Fooocus |
| **Filename heuristics** | hint | `chatgpt-image-*.png`, `dall-e-*.jpg`, `midjourney_*` patterns — never enough alone |

Plus a sixth, structural signal:

| Source | Confidence | What it sees |
|---|---|---|
| **Consistency** | hint–strong | *Contradictions* between the above (e.g. EXIF says Leica, C2PA says DALL-E → likely tampered) |

Consistency signals never independently flip the verdict; they're audit metadata for the human reading the report.

---

## Quick start

```bash
go build -o aidetect .
./aidetect image.png
./aidetect -v image.png         # show every signal with provenance
./aidetect -vv image.png        # add hex windows at each match offset
./aidetect -json image.png      # machine-readable output
```

Exit code is `0` if the image was flagged as AI, `1` if it was not, `2` on argument error. This makes scripting clean:

```bash
find . -name "*.png" | while read f; do
  if aidetect "$f" >/dev/null; then
    echo "AI: $f"
  fi
done
```

There are no dependencies. Pure Go standard library, builds against `go 1.22+`.

---

## Format support

| Container | C2PA | XMP | EXIF | Text chunks |
|---|---|---|---|---|
| PNG | `caBX` chunk | `iTXt`/`tEXt` (`XML:com.adobe.xmp`) | `eXIf` chunk | `tEXt`/`zTXt`/`iTXt` |
| JPEG | APP11 (`JP` CI) | APP1 (`xap` NS) | APP1 (`Exif\0\0`) | — |
| WebP | `JUMB` chunk | `XMP ` chunk | `EXIF` chunk | — |
| HEIC / HEIF / AVIF | top-level `jumb` box | `meta` box (raw scan) | `meta` box (Exif item) | — |
| TIFF | — | (raw scan) | direct | — |
| GIF | detected only | — | — | — |

Inside a JUMBF stream the parser walks the actual box tree — it does not rely on substring matching — so a JUMBF blob without a real `c2pa` manifest store will not produce a false positive even if the file happens to contain related-looking bytes.

---

## How it works

### One container parse, many detectors

The hot loop is in `parse.go`. Given a file's bytes, it produces one `ParsedFile`:

```go
type ParsedFile struct {
    Data     []byte
    FileType string

    PNG     *PNGStructure       // chunks, indexed by type
    JPEG    *JPEGStructure      // segments, indexed by marker
    WebP    *WebPStructure      // chunks, indexed by FourCC
    ISOBMFF *ISOBMFFStructure   // boxes, with recursive children for containers
}
```

Every detector reads `ParsedFile` instead of re-walking the file bytes. The C2PA detector asks for `PNG.FindAll("caBX")` and gets all instances in a single hashmap lookup; it never reads the IDAT chunks it doesn't care about. The EXIF detector asks for `PNG.FindAll("eXIf")` and likewise.

The original implementation re-walked the PNG chunk list inside every detector — for a typical AI image with C2PA + XMP + EXIF + parameters, that's four passes over the file. The current implementation does one pass and indexes once.

### Concurrent detector dispatch

Once `parseFile()` returns, every detector reads from an immutable structure. They run concurrently:

```go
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
```

For small files this is mostly free. For large HEIC files (hundreds of megabytes) it's a meaningful win, particularly when each detector ends up doing its own `bytes.Index` scan.

### The JUMBF parser

The most interesting piece of the codebase is `jumbf.go`. JUMBF (JPEG Universal Metadata Box Format, ISO/IEC 19566-5) is the carrier format C2PA uses. It's a recursive ISO BMFF-style box tree:

```
jumb (superbox: "c2pa" manifest store)
├── jumd  (description: UUID + label "c2pa")
└── jumb  (superbox: manifest "urn:c2pa:<uuid>")
    ├── jumd  (label "urn:c2pa:<uuid>")
    ├── jumb  (superbox: "c2pa.claim")
    │   ├── jumd  (label "c2pa.claim")
    │   └── cbor  (CBOR-encoded claim: claim_generator, hashes, ...)
    ├── jumb  (superbox: "c2pa.assertions")
    │   ├── jumd  (label "c2pa.assertions")
    │   ├── jumb  (assertion: "c2pa.actions.v2")
    │   │   └── cbor  (action records: created, placed, ...)
    │   └── jumb  (assertion: "c2pa.ai_generated")
    │       └── cbor
    └── jumb  (superbox: "c2pa.signature")
        ├── jumd  (label "c2pa.signature")
        └── cbor  (COSE_Sign1 signature over the claim)
```

Each box header is `[LBox uint32 BE | TBox 4-byte FourCC | optional XLBox uint64 if LBox==1]`. A `jumb` superbox always begins with a `jumd` description box that carries the label.

`ParseJUMBF` walks the tree recursively and produces a `[]JUMBFBox` with labels resolved. `AnalyzeC2PA` then operates on that tree:

- The presence of a `jumb` box with label `c2pa` is what counts as "C2PA is here" — not a substring match.
- The claim is found by walking into the `c2pa.claim` superbox and looking at its `cbor` child.
- `claim_generator` is extracted via a lightweight CBOR scanner that finds the text-string key and reads the following CBOR text item (we don't ship a full CBOR decoder; we'd rather scan for what we need than depend on one).
- AI assertions are identified by label: `c2pa.ai_generated`, `c2pa.training-mining`, `c2pa.actions`, plus the IPTC photo-metadata equivalent.

A consequence of structural parsing: if someone embeds a JUMBF stream that *looks* C2PA-ish in its raw bytes but doesn't actually have a `c2pa` superbox at the top, we report "JUMBF data found but manifest structure could not be parsed" at `strong` confidence — never `definite`. This matters because real-world files contain a lot of metadata fragments from photo editors that touch C2PA-flavoured bytes without producing a valid manifest.

### EXIF: walk IFD0 + ExifIFD via the SubIFD pointer

EXIF lives in TIFF directories. Most simple parsers walk only IFD0 (`Make`, `Model`, `Software`). Tools occasionally hide identification in the ExifIFD SubIFD (`UserComment`, `LensMake`, `LensModel`), which is reached via tag `0x8769` from IFD0.

The parser:
1. Reads the byte-order marker (`II` or `MM`).
2. Walks IFD0, collecting Make / Model / Software / Artist / HostComputer / Copyright.
3. Captures the SubIFD pointer at `0x8769`.
4. If present, walks the ExifIFD too, collecting UserComment (with its 8-byte character-code prefix stripped) and lens fields.

This catches at least one practical case: some AI services write a benign Software string but stash their actual fingerprint in UserComment, hoping naive parsers will miss it.

### PNG text chunks: blob recognizers, not just keys

Naive PNG-text detection looks at the key name. That works for `Software`. It does not work for the genuinely interesting cases:

- **Automatic1111 / Forge / Fooocus** write a `parameters` key carrying free-form text: prompt, then `Negative prompt:`, then `Steps: NN, Sampler: ..., CFG scale: ..., Model hash: ...`.
- **ComfyUI** writes the entire workflow JSON to a `workflow` and a `prompt` key. Recognizable by `class_type`, `ckpt_name`, `sampler_name`, and `CheckpointLoader`.
- **InvokeAI** uses a dedicated `sd-metadata` or `invokeai_metadata` key.
- **Fooocus** uses `fooocus_scheme`.
- **NovelAI** writes a JSON object to `Comment` with characteristic keys: `sm`, `sm_dyn`, `signed_hash`, `uc` (unconditional / negative prompt).

`pngtext.go` has per-tool recognizers with a small voting threshold — at least N distinctive markers must be present before a hit. This avoids false positives on free-form text that happens to mention the word "Sampler".

### Cross-signal consistency analysis

`consistency.go` runs after every other detector and looks for *contradictions*. Three patterns trigger:

1. **Camera-style metadata coexists with AI metadata.** If EXIF claims a Leica M11-P (a real camera that emits C2PA itself) but the C2PA manifest's `claim_generator` says DALL-E 3, something is wrong. Either someone planted EXIF on an AI image, the image is AI-edited from a real photo, or there's a pipeline that legitimately produces both signals — but the user should know.

2. **Multiple disagreeing AI generators.** If the XMP says Firefly but the C2PA says Midjourney, the file has been through at least two AI tools — typically AI generation followed by AI upscaling/editing. Worth surfacing.

3. **Filename hint without metadata support.** The image is named `chatgpt-image-2024-08-12.png` but contains no C2PA, no XMP, no EXIF. This is the screenshot or re-encoding case: the original was AI, but the file you have is a re-export with all metadata stripped.

Consistency signals do not independently flip the verdict — they are audit signals layered on top of the other detectors. The aggregator in `Analyze` explicitly skips them when computing the strongest confidence:

```go
for _, s := range res.Signals {
    if s.Source == "consistency" { continue }
    c := parseConfidence(s.Confidence)
    if c > strongest { strongest = c }
    ...
}
```

This means a consistency hit on a clean photo never produces a false-positive AI verdict, no matter how suggestive the cross-signal pattern looks.

---

## Confidence model

Five levels, from weakest to strongest:

| Level | Meaning | Triggers verdict? |
|---|---|---|
| `none` | No evidence | No |
| `hint` | Suggestive but easily faked (filename, camera context for consistency) | No |
| `moderate` | One AI-tool signal in a forgeable channel (PNG text chunks) | **Yes** |
| `strong` | AI-tool signal in a structured, signed-ish channel (EXIF, XMP, JUMBF-shaped data) | **Yes** |
| `definite` | Cryptographic provenance manifest or canonical IPTC declaration | **Yes** |

`IsAI` is `true` if the strongest non-consistency signal is `moderate` or higher. Threshold is set at `moderate` because below that, you're looking at evidence that requires a human to interpret in context.

A "definite" signal is not the same as "cryptographically verified." `aidetect` does not (yet) verify the COSE signatures on C2PA claims. The presence of a valid claim structure with an AI-generation assertion is reported as definite, but a determined adversary could in principle embed a malformed manifest that parses syntactically. Signature verification is on the roadmap.

---

## Output

### Human-readable (default)

```
$ aidetect dalle.png
File:       dalle.png
Type:       png
Verdict:    AI-GENERATED (confidence: definite)
Generator:  OpenAI (DALL-E / ChatGPT image)

Signals:

  [c2pa/definite]  →  OpenAI (DALL-E / ChatGPT image)
    Detail:   C2PA Content Credentials manifest (cryptographically signed provenance); claim_generator="OpenAI gpt-image-1"; AI-generation assertion "c2pa.ai_generated" present; 1 assertion(s): c2pa.ai_generated
    Location: PNG chunk caBX[0] -> c2pa manifest store  (offset 0x4A2 / 1186)
    Field:    claim_generator
    Value:    OpenAI gpt-image-1
    Match:    c2pa.ai_generated
```

`-v` shows the full list when there's more than one signal. `-vv` adds a hex window at each match offset so you can verify by hand:

```
    Hex:      [+0x494] 00000010000000000000... |claim_generator.|
```

### JSON (`-json`)

```json
{
  "file": "dalle.png",
  "is_ai": true,
  "confidence": "definite",
  "generator": "OpenAI (DALL-E / ChatGPT image)",
  "file_type": "png",
  "signals": [
    {
      "source": "c2pa",
      "confidence": "definite",
      "generator": "OpenAI (DALL-E / ChatGPT image)",
      "detail": "C2PA Content Credentials manifest ...",
      "location": "PNG chunk caBX[0] -> c2pa manifest store",
      "file_offset": 1186,
      "field": "claim_generator",
      "value": "OpenAI gpt-image-1",
      "match": "c2pa.ai_generated"
    }
  ]
}
```

Every signal carries a `file_offset` so downstream tooling can re-read the exact bytes that triggered the detection.

---

## Performance notes

The single-pass parser plus concurrent dispatch means a typical 5 MB AI PNG with C2PA + XMP + EXIF + SD parameters analyses in well under 10 ms on a modern laptop, dominated by `os.ReadFile`. On large HEIC files the win is more visible because the previous implementation would re-scan multi-megabyte payloads inside every detector.

Memory is one allocation for the file bytes plus the slim parsed structures. There is no streaming reader — we load the whole file. For typical image sizes this is the right tradeoff; for use cases involving tens-of-GB video files masquerading as still images, a streaming variant would be worth the complexity, but `aidetect` is not that tool today.

---

## Limitations

Honest limitations matter more than feature lists for tools like this. Things `aidetect` cannot do:

1. **It cannot detect AI images with stripped metadata.** Anyone willing to run `exiftool -all=` or `convert -strip` defeats the entire approach in three keystrokes. This is fundamental, not a bug. Pixel-level detection is a different problem with different tradeoffs (false positives on stylised art, model-specific weaknesses, computational cost) and is out of scope.

2. **It cannot detect AI images screenshotted or re-encoded** without strong filename hints. The consistency detector flags the "filename suggests AI but no metadata" pattern at hint level, but that's a heuristic, not proof.

3. **It does not verify C2PA signatures.** The presence of a well-formed manifest with an AI-generation assertion is reported as definite, but the cryptographic signature is not checked. Embedding a malformed but parseable manifest could in principle produce a false positive. Signature verification (COSE_Sign1 over the claim, X.509 chain validation against a trust list) is on the roadmap.

4. **It does not catch AI tools that emit no metadata at all.** Some open-source forks ship with metadata writing disabled by default. Some closed services intentionally strip on export. These cases produce no signal.

5. **Filename heuristics are easily fooled.** A photographer who happens to name a file `midjourney_sunset.png` will trip the filename detector at hint confidence. The verdict will still be "not AI" because filename hints alone don't cross the threshold, but the signal will appear in `-v` output.

The right way to think about `aidetect`: it catches everything that wasn't deliberately stripped. For a journalism or content-moderation use case where you're checking newly-submitted content, that's most of what's submitted. For a forensic use case where you're investigating an image of unknown provenance, you should pair it with pixel-level analysis tools and human review.

---

## Detection coverage

Generators currently classified:

**Commercial / API**
OpenAI (DALL-E, gpt-image, ChatGPT image, Sora), Adobe Firefly, Midjourney, Niji Journey, Google Imagen, Google Gemini, Google Pixel Camera AI, Microsoft Designer, Bing Image Creator, Microsoft Copilot Designer, Leonardo.AI, Ideogram, Recraft, Krea, Magnific, Runway, Pika Labs, Playground AI.

**Open-source SD ecosystem**
Stable Diffusion (generic), Automatic1111 WebUI, Forge UI, ComfyUI, InvokeAI, Fooocus, NovelAI.

**Diffusion model families**
FLUX (Black Forest Labs).

**Cameras with C2PA-emitting firmware** (surfaced as context, not AI)
Leica, Sony, Nikon, Canon, Fujifilm, Olympus, Panasonic.

Adding a new generator is a one-line addition to `toolPatterns` in `classify.go`, plus optionally a filename pattern in `filename.go` and a blob recognizer in `pngtext.go` if it has a distinctive embedded format.

---

## Building & testing

```bash
go build -o aidetect .
go test -v ./...
```

There are tests for:

- File-type detection (PNG, JPEG, GIF, WebP, HEIC, AVIF, HEIF)
- C2PA embedded in PNG (via `caBX`) and JPEG (via APP11)
- XMP via PNG `iTXt` and via WebP `XMP ` chunk
- IPTC `DigitalSourceType=trainedAlgorithmicMedia`
- EXIF `Software` tag in PNG and JPEG
- Stable Diffusion `parameters` blob detection
- ComfyUI workflow JSON detection
- NovelAI `Comment` payload detection
- Filename-only hint behaviour
- Clean PNG produces no signals
- Hex-window output at verbosity ≥ 2
- The classifier table including `FLUX`-requires-context disambiguation
- Cross-signal consistency: camera EXIF + AI C2PA → "contradictory provenance"

Test fixtures are built in-memory — no binary blobs in the repo. Helpers in `testhelpers_test.go` construct minimal valid PNG / JPEG / WebP / JUMBF byte sequences with the specific metadata each test needs.

---

## Roadmap

In rough priority order:

1. **C2PA signature verification.** Parse the `c2pa.signature` superbox's COSE_Sign1, validate the X.509 chain against a trust list (initially the C2PA root + major operator certs), promote "definite" to "cryptographically verified" for valid signatures.

2. **Full HEIC `meta` walking.** Replace the marker-scan fallback for EXIF/XMP in HEIC files with proper `iinf` / `iloc` traversal so we handle exotic HEIC writers correctly.

3. **JPEG APP11 multi-segment reassembly.** Use the 4-byte Z packet-sequence field instead of scan order. Necessary for very large manifests split across segments.

4. **Pixel-level perceptual hash.** A separate detector that flags re-encoded / screenshotted AI images by computing a pHash and (optionally) querying a known-AI-image database. Out of scope for the metadata-only philosophy but worth a pluggable interface.

5. **Streaming reader** for huge files. Not needed for typical use; would unblock video-frame analysis.

6. **More IPTC vocabulary.** The IPTC digital source type list has more entries (`compositeCapture`, `algorithmicallyEnhanced`, etc.) worth distinct treatment.

---

## License

Add your license file. The recommendation is MIT or Apache 2.0 for a tool of this kind — both are compatible with use in newsrooms, moderation pipelines, and downstream open-source projects.

---

## Acknowledgements

This tool would not exist without:

- The **C2PA** working group's open specifications. JUMBF, the claim/assertion model, and the IPTC `DigitalSourceType` vocabulary are all real, published, and stable.
- **ISO/IEC 19566-5** for the JUMBF box format definition.
- The **IPTC** for the `trainedAlgorithmicMedia` URI — perhaps the single most useful three-word string in the AI-provenance ecosystem.
- The **Automatic1111** and **ComfyUI** projects for, ironically, making AI image detection easy by embedding everything by default.

If you find an AI generator whose metadata `aidetect` doesn't recognize, please open an issue with a sample file (or a description of the metadata layout) and it will be added.