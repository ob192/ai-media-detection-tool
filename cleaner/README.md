# aimetaclean

Strip AI-detection metadata from images. Companion to `aidetect` — removes
exactly the metadata containers that `aidetect` reads.

## Build

```
go build -o aimetaclean .
go test -v ./...
```

Pure Go standard library, no dependencies.

## Usage

```
aimetaclean [flags] <image-path>
```

Flags:

| Flag        | Default | What it does                                                              |
|-------------|---------|---------------------------------------------------------------------------|
| `-strip-all`| false   | Remove **all** ancillary metadata, not just AI-related                    |
| `-v`        | false   | Verbose: list each removed item with offset and reason                    |
| `-json`     | false   | Emit a machine-readable JSON report on stdout                             |
| `-o PATH`   | —       | Output file path. Default is `clean_<input>` next to the original         |
| `-in-place` | false   | Edit the input in place (atomic via temp file + rename)                   |
| `-backup`   | false   | With `-in-place`: keep original at `<input>.bak`                          |
| `-q`        | false   | Quiet: no stderr output (still writes the file)                           |

`-in-place` and `-o` are mutually exclusive.

Exit code: `0` on success, `1` on read/parse error, `2` on usage error.

## Supported formats

| Format | What gets stripped (default mode)                                                    |
|--------|--------------------------------------------------------------------------------------|
| PNG    | `caBX` (C2PA), `eXIf`, `tEXt`/`zTXt`/`iTXt`                                         |
| JPEG   | APP1 EXIF, APP1 XMP (main + extended), APP11 JUMBF, APP13 Photoshop/IPTC            |
| WebP   | `EXIF`, `XMP `, `JUMB`; clears advertise bits in `VP8X`                             |
| HEIC   | top-level `jumb` box, `meta` box, XMP `uuid` box — neutered to `free`               |
| AVIF   | same as HEIC                                                                         |
| HEIF   | same as HEIC                                                                         |
| TIFF   | `Make`, `Model`, `Software`, `Artist`, `HostComputer`, `Copyright`, `ExifIFD`, `GPSIFD` |
| GIF    | passes through unchanged (no AI metadata containers)                                 |

In `-strip-all` mode the cleaner also removes JFIF (APP0), ICC profiles
(APP2 / `iCCP` / `ICCP`), JPEG comments, all non-critical PNG ancillary
chunks, and all unrecognized WebP chunks.

## Design notes

**ISO BMFF cleaning preserves file size.** Removing boxes from HEIC/AVIF
files would require renumbering item indices and rewriting `iloc` offset
tables — invasive and error-prone. Instead the cleaner renames offending
boxes to `free` (the standard "ignore this" box type) and zeros the
payload. All downstream offsets stay valid; decoders skip `free` boxes
silently.

**TIFF cleaning rewrites IFD0.** Tag entries are dropped from IFD0,
remaining entries compacted, and the unused slot bytes zeroed. Value
bytes that lived in external blocks (strings > 4 bytes) are also zeroed
so even substring scanners won't find them. The orphaned ExifIFD and
GPSIFD are unreachable once their pointer tags are dropped.

**Single allocation per file.** Cleaning only shrinks, so the output
buffer is preallocated with capacity equal to input size; `append` never
grows it. No `bytes.Buffer`, no intermediate copies for PNG/JPEG/WebP.

**Symmetry with the detector.** Every container that triggers a `aidetect`
signal is handled here. The test suite verifies this structurally by
building detector-style fixtures and asserting the post-clean output
contains none of the patterns the detector scans for.

## Limitations

1. **JPEG scan data is not inspected.** The cleaner trusts that no metadata
   hides inside compressed scan data between SOS and EOI. This is true
   for every generator we've seen, but a determined adversary could
   embed something there. Detection would also miss it.

2. **HEIC/AVIF cleaning is conservative.** The whole `meta` box is
   neutered rather than surgically removing just EXIF/XMP items. Some
   non-AI metadata (image rotation, color profile chunks referenced
   from `meta`) will be lost. Use only on images where you want
   provenance-free output.

3. **No re-signing.** The cleaner doesn't generate replacement C2PA
   manifests or anything similar. The output simply lacks provenance.
   This is intentional: any synthetic manifest would be a forgery.

4. **PNG CRC values are preserved verbatim** since the cleaner only
   drops chunks (never modifies them). If you write a wrapper that
   rewrites chunk contents, you'll need to recompute CRCs.