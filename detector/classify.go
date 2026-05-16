package main

import (
	"strings"
)

// toolMatch is one entry in the classifier table. The first keyword that
// matches case-insensitively in the input wins; canonicalName is what we
// report; if requireAll is set, every keyword must appear (used for tools
// whose name overlaps with non-AI software, e.g. "FLUX" only counts if
// "Black Forest Labs" or "BFL" also appears).
type toolMatch struct {
	keywords      []string
	requireAll    bool
	canonicalName string
}

// toolPatterns is consulted by both classifyToolString and the C2PA
// generator normaliser. Order matters: more specific entries first.
var toolPatterns = []toolMatch{
	{[]string{"dall-e"}, false, "OpenAI (DALL-E / ChatGPT image)"},
	{[]string{"dall·e"}, false, "OpenAI (DALL-E / ChatGPT image)"},
	{[]string{"dalle"}, false, "OpenAI (DALL-E / ChatGPT image)"},
	{[]string{"gpt-image"}, false, "OpenAI (DALL-E / ChatGPT image)"},
	{[]string{"chatgpt"}, false, "OpenAI (DALL-E / ChatGPT image)"},
	{[]string{"openai"}, false, "OpenAI (DALL-E / ChatGPT image)"},
	{[]string{"sora"}, false, "OpenAI Sora (video frame)"},

	{[]string{"firefly"}, false, "Adobe Firefly"},
	{[]string{"adobe express"}, false, "Adobe Express"},

	{[]string{"midjourney"}, false, "Midjourney"},
	{[]string{"niji journey"}, false, "Niji Journey (Midjourney)"},

	{[]string{"stable diffusion"}, false, "Stable Diffusion"},
	{[]string{"stablediffusion"}, false, "Stable Diffusion"},
	{[]string{"comfyui"}, false, "ComfyUI (Stable Diffusion / FLUX)"},
	{[]string{"automatic1111"}, false, "Automatic1111 (Stable Diffusion WebUI)"},
	{[]string{"a1111"}, false, "Automatic1111 (Stable Diffusion WebUI)"},
	{[]string{"invokeai"}, false, "InvokeAI (Stable Diffusion)"},
	{[]string{"fooocus"}, false, "Fooocus (Stable Diffusion)"},
	{[]string{"forge ui"}, false, "Forge (Stable Diffusion WebUI fork)"},
	{[]string{"sd-webui"}, false, "Stable Diffusion WebUI"},
	{[]string{"novelai"}, false, "NovelAI"},

	{[]string{"flux", "black forest"}, true, "Black Forest Labs FLUX"},
	{[]string{"flux", "bfl"}, true, "Black Forest Labs FLUX"},
	{[]string{"flux.1"}, false, "Black Forest Labs FLUX"},

	{[]string{"imagen"}, false, "Google Imagen"},
	{[]string{"gemini"}, false, "Google Gemini"},
	{[]string{"google pixel"}, false, "Google Pixel Camera (AI photo features)"},

	{[]string{"microsoft designer"}, false, "Microsoft Designer"},
	{[]string{"bing image"}, false, "Bing Image Creator"},
	{[]string{"copilot designer"}, false, "Microsoft Copilot Designer"},

	{[]string{"leonardo.ai"}, false, "Leonardo.AI"},
	{[]string{"leonardo ai"}, false, "Leonardo.AI"},
	{[]string{"ideogram"}, false, "Ideogram"},
	{[]string{"recraft"}, false, "Recraft"},
	{[]string{"krea"}, false, "Krea"},
	{[]string{"magnific"}, false, "Magnific AI"},
	{[]string{"runway"}, false, "Runway"},
	{[]string{"pika labs"}, false, "Pika Labs"},
	{[]string{"playground ai"}, false, "Playground AI"},
	{[]string{"playgroundai"}, false, "Playground AI"},

	// Camera makers with C2PA-emitting firmware (real cameras, not AI).
	// These return a non-empty name but isAI=false; surfaced for context only.
}

// classifyToolString reports the canonical tool name and whether it
// indicates AI-generated content. Returns ("", false) when no match.
func classifyToolString(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	low := strings.ToLower(s)
	for _, p := range toolPatterns {
		if p.requireAll {
			all := true
			for _, kw := range p.keywords {
				if !strings.Contains(low, kw) {
					all = false
					break
				}
			}
			if all {
				return p.canonicalName, true
			}
		} else {
			for _, kw := range p.keywords {
				if strings.Contains(low, kw) {
					return p.canonicalName, true
				}
			}
		}
	}
	return "", false
}

// triggerKeyword returns the first keyword that fired in s, for use in
// context-window match excerpts. Falls back to s itself.
func triggerKeyword(s string) string {
	low := strings.ToLower(s)
	for _, p := range toolPatterns {
		for _, kw := range p.keywords {
			if strings.Contains(low, kw) {
				return kw
			}
		}
	}
	return s
}

// normalizeGenerator is used by the C2PA detector to map a raw
// claim_generator string to a canonical tool name.
func normalizeGenerator(raw string) string {
	if name, ok := classifyToolString(raw); ok {
		return name
	}
	// Camera makers — not AI but worth labelling clearly.
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(low, "leica"):
		return "Leica Camera"
	case strings.Contains(low, "sony"):
		return "Sony Camera"
	case strings.Contains(low, "nikon"):
		return "Nikon Camera"
	case strings.Contains(low, "canon"):
		return "Canon Camera"
	case strings.Contains(low, "fujifilm"):
		return "Fujifilm Camera"
	}
	return raw
}

// isCameraGenerator returns true if a normalised name represents a
// hardware camera (used by the consistency checker).
func isCameraGenerator(name string) bool {
	low := strings.ToLower(name)
	for _, c := range []string{"leica", "sony", "nikon", "canon", "fujifilm", "olympus", "panasonic", "iphone", "pixel camera"} {
		if strings.Contains(low, c) {
			return true
		}
	}
	return false
}
