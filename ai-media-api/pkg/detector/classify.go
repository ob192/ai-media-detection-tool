package detector

import "strings"

type toolMatch struct {
	keywords      []string
	requireAll    bool
	canonicalName string
}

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
}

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

func normalizeGenerator(raw string) string {
	if name, ok := classifyToolString(raw); ok {
		return name
	}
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

func isCameraGenerator(name string) bool {
	low := strings.ToLower(name)
	for _, c := range []string{"leica", "sony", "nikon", "canon", "fujifilm", "olympus", "panasonic", "iphone", "pixel camera"} {
		if strings.Contains(low, c) {
			return true
		}
	}
	return false
}
