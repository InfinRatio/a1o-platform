package channeltype

// Channel kind IDs are persisted database identifiers: the numbers below
// address rows in the channels table and must never be renumbered.
const (
	Unknown = 0
	OpenAI  = 1
	Azure   = 3

	Anthropic = 14
	Gemini    = 24
	AwsClaude = 33

	Cloudflare = 37

	VertextAI = 42
	Replicate = 46

	TypeSafe = 52

	// OpenAIResponses targets upstreams that serve the Responses API
	// (/v1/responses) rather than Chat Completions; it shares the OpenAI
	// family wire but is routed to its own channel kind so admins can pick
	// the right endpoint per upstream.
	OpenAIResponses = 53

	// OpenRouter is the aggregator's unified API: one key and one
	// version-bearing base (https://openrouter.ai/api/v1) serve the OpenAI
	// chat, OpenAI Responses, Anthropic Messages, and SystemOne wires, so
	// the kind forwards all four and needs no operator-supplied base URL.
	OpenRouter = 54

	// Vercel is the Vercel AI Gateway speaking the OpenResponses protocol
	// (openresponses.org) on its /v1/responses endpoint. The base is fixed
	// by the kind (https://ai-gateway.vercel.sh/v1) and the key is the AI
	// Gateway API key; models carry the gateway's provider/model names.
	Vercel = 55

	// VolcengineArk serves Studio image and video generation.
	VolcengineArk = 56

	// GeminiCLI targets Google accounts connected the way Gemini CLI logs
	// in: the OAuth bearer credential serves the Code Assist wire at
	// https://cloudcode-pa.googleapis.com, whose path and request envelope
	// differ from the Gemini API kind, so it is routed to its own kind.
	GeminiCLI = 57

	GoogleAudio     = 58
	DashScopeAudio  = 59
	DoubaoAudio     = 60
	MiniMaxMedia    = 61
	ElevenLabsAudio = 62

	// Dummy is the exclusive upper bound of valid kind IDs, not a kind.
	Dummy = 63
)

// IsValid reports whether kind names a channel kind that actually exists.
// The ID space has gaps, so a range check alone would accept unassigned
// IDs; every validation and switch over kinds goes through this or names
// kinds explicitly.
func IsValid(kind int) bool {
	switch kind {
	case OpenAI, Azure, Anthropic, Gemini, AwsClaude,
		Cloudflare, VertextAI, Replicate,
		TypeSafe, OpenAIResponses, OpenRouter, Vercel, VolcengineArk, GeminiCLI, GoogleAudio, DashScopeAudio, DoubaoAudio, MiniMaxMedia, ElevenLabsAudio:
		return true
	}
	return false
}

func ProviderAudio(kind int) bool {
	switch kind {
	case GoogleAudio, DashScopeAudio, DoubaoAudio, MiniMaxMedia, ElevenLabsAudio:
		return true
	}
	return false
}
