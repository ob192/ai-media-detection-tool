package main

import (
	"regexp"
	"strings"
)

// filenamePattern is one pattern in the filename heuristic table.
type filenamePattern struct {
	re        *regexp.Regexp
	generator string
	detail    string
	field     string
}

// Pre-compiled at package init so per-call cost is trivial.
var filenamePatterns []filenamePattern

func init() {
	add := func(pattern, gen, detail, field string) {
		filenamePatterns = append(filenamePatterns, filenamePattern{
			re:        regexp.MustCompile(pattern),
			generator: gen,
			detail:    detail,
			field:     field,
		})
	}

	add(`^chatgpt[ _-]image[ _-]`,
		"OpenAI (DALL-E / ChatGPT image)",
		"ChatGPT image download pattern", "filename prefix")
	add(`^dall[·.]?e[ _-]`,
		"OpenAI DALL-E",
		"DALL-E download pattern", "filename prefix")
	add(`^sora[ _-]`,
		"OpenAI Sora",
		"Sora download pattern", "filename prefix")

	add(`^firefly[ _-]`,
		"Adobe Firefly",
		"Firefly download pattern", "filename prefix")
	add(`^adobe[ _-]firefly`,
		"Adobe Firefly",
		"Firefly download pattern", "filename prefix")

	add(`^midjourney[ _\-]|_mj_|midjourney_image`,
		"Midjourney",
		"Midjourney download pattern", "filename pattern")
	add(`^niji[ _-]`,
		"Niji Journey (Midjourney)",
		"Niji Journey download pattern", "filename prefix")

	add(`^comfyui[ _-]`,
		"ComfyUI (Stable Diffusion / FLUX)",
		"ComfyUI default filename", "filename prefix")
	add(`^invokeai[ _-]`,
		"InvokeAI (Stable Diffusion)",
		"InvokeAI default filename", "filename prefix")
	add(`^fooocus[ _-]`,
		"Fooocus (Stable Diffusion)",
		"Fooocus default filename", "filename prefix")

	add(`^gemini[ _-]generated`,
		"Google Gemini",
		"Gemini image download pattern", "filename prefix")
	add(`^imagen[ _-]`,
		"Google Imagen",
		"Imagen download pattern", "filename prefix")
	add(`^bing[ _-]image|^designer[ _-]image|^_msdesigner_`,
		"Microsoft Designer / Bing Image Creator",
		"Microsoft AI image pattern", "filename pattern")
	add(`^ideogram[ _-]`,
		"Ideogram",
		"Ideogram download pattern", "filename prefix")
	add(`^leonardo[ _-]`,
		"Leonardo.AI",
		"Leonardo.AI download pattern", "filename prefix")
	add(`^recraft[ _-]`,
		"Recraft",
		"Recraft download pattern", "filename prefix")
	add(`^krea[ _-]`,
		"Krea",
		"Krea download pattern", "filename prefix")
	add(`^magnific[ _-]`,
		"Magnific AI",
		"Magnific upscale pattern", "filename prefix")
	add(`^flux[ _-]`,
		"Black Forest Labs FLUX",
		"FLUX download pattern", "filename prefix")
	add(`^pika[ _-]|_pika_`,
		"Pika Labs",
		"Pika frame pattern", "filename pattern")

	add(`^\d{5}-\d{8,12}\.(png|jpe?g)$`,
		"Stable Diffusion (likely)",
		"SD WebUI default filename (NNN-SEED.png)", "filename pattern")
	add(`^\d{4,5}_\d{1,5}_\d+\.(png|jpe?g)$`,
		"ComfyUI (likely)",
		"ComfyUI default counter filename", "filename pattern")
}

// detectFilename returns at most one Signal. Filenames are easily changed,
// so the confidence is always "hint" — never enough alone for IsAI=true.
func detectFilename(name string) []Signal {
	low := strings.ToLower(name)
	for _, p := range filenamePatterns {
		if p.re.MatchString(low) {
			return []Signal{{
				Source:     "filename",
				Confidence: Hint.String(),
				Detail:     p.detail + " (\"" + name + "\")",
				Location:   "filename",
				FileOffset: -1,
				Field:      p.field,
				Value:      name,
				Match:      name,
				Generator:  p.generator,
			}}
		}
	}
	return nil
}
