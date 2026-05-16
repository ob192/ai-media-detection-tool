package main

import "bytes"

// File-format magic bytes.
var (
	magicPNG   = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	magicJPEG  = []byte{0xFF, 0xD8, 0xFF}
	magicGIF   = []byte("GIF8")
	magicRIFF  = []byte("RIFF")
	magicWebP  = []byte("WEBP")                 // at offset 8 in RIFF container
	magicTIFF1 = []byte{0x49, 0x49, 0x2A, 0x00} // little-endian TIFF
	magicTIFF2 = []byte{0x4D, 0x4D, 0x00, 0x2A} // big-endian TIFF
)

// ISO BMFF brand identifiers found in the ftyp box (offset 4..8).
var isobmffBrands = map[string]string{
	"heic": "heic", "heix": "heic", "hevc": "heic", "hevx": "heic",
	"heim": "heic", "heis": "heic", "hevm": "heic", "hevs": "heic",
	"mif1": "heif", "msf1": "heif",
	"avif": "avif", "avis": "avif",
}

// detectFileType identifies the container format from leading bytes.
func detectFileType(data []byte) string {
	switch {
	case bytes.HasPrefix(data, magicPNG):
		return "png"
	case bytes.HasPrefix(data, magicJPEG):
		return "jpeg"
	case bytes.HasPrefix(data, magicGIF):
		return "gif"
	case len(data) >= 12 && bytes.HasPrefix(data, magicRIFF) && bytes.Equal(data[8:12], magicWebP):
		return "webp"
	case bytes.HasPrefix(data, magicTIFF1) || bytes.HasPrefix(data, magicTIFF2):
		return "tiff"
	}
	// ISO BMFF: bytes 4..8 contain "ftyp", bytes 8..12 contain the brand.
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		brand := string(data[8:12])
		if kind, ok := isobmffBrands[brand]; ok {
			return kind
		}
		// Compatible brands list starts at offset 16; scan a few entries.
		if len(data) >= 32 {
			for off := 16; off+4 <= 32 && off+4 <= len(data); off += 4 {
				if kind, ok := isobmffBrands[string(data[off:off+4])]; ok {
					return kind
				}
			}
		}
	}
	return "unknown"
}

// isISOBMFF reports whether a file type is an ISO Base Media File Format
// derivative we know how to parse for embedded metadata.
func isISOBMFF(fileType string) bool {
	switch fileType {
	case "heic", "heif", "avif":
		return true
	}
	return false
}
