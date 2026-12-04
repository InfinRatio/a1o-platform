package channeltype

// BaseURL returns the default upstream base URL for a channel kind, or ""
// when the admin must supply one (Azure deployment hosts, Gemini/Anthropic
// proxy targets, TypeSafe when pointed at a non-official SystemOne endpoint).
// OpenRouter's base is fixed by the kind: its unified API serves every wire
// it supports from https://openrouter.ai/api/v1.
func BaseURL(kind int) string {
	switch kind {
	case OpenAI, OpenAIResponses:
		return "https://api.openai.com"
	case Anthropic:
		return "https://api.anthropic.com"
	case Gemini:
		return "https://generativelanguage.googleapis.com"
	case Cloudflare:
		return "https://api.cloudflare.com"
	case TypeSafe:
		return "https://api.typesafe.ai"
	case OpenRouter:
		return "https://openrouter.ai/api/v1"
	case VolcengineArk:
		return "https://ark.cn-beijing.volces.com/api/v3"
	case Vercel:
		return "https://ai-gateway.vercel.sh/v1"
	case GoogleAudio:
		return "https://generativelanguage.googleapis.com"
	case DashScopeAudio:
		return "https://dashscope.aliyuncs.com"
	case DoubaoAudio:
		return "https://openspeech.bytedance.com"
	case MiniMaxMedia:
		return "https://api.minimax.io"
	case ElevenLabsAudio:
		return "https://api.elevenlabs.io"
	case GeminiCLI:
		return "https://cloudcode-pa.googleapis.com"
	}
	return ""
}
