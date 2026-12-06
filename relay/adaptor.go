package relay

import (
	"github.com/InfinRatio/a1o-platform/relay/adaptor"
	"github.com/InfinRatio/a1o-platform/relay/adaptor/gemini"
	"github.com/InfinRatio/a1o-platform/relay/adaptor/replicate"
	"github.com/InfinRatio/a1o-platform/relay/apitype"
)

// GetAdaptor returns the per-protocol adapter for an api type. The native
// lifecycle serves the OpenAI, Anthropic, Gemini, and Responses wires
// directly — including the AWS Bedrock, VertexAI, and Cloudflare kinds whose
// transports live in the native layer — so only the providers whose upstream
// wire has no native protocol keep adapters: Replicate and the Gemini
// embeddings conversion.
func GetAdaptor(apiType int) adaptor.Adaptor {
	switch apiType {
	case apitype.Gemini:
		return &gemini.Adaptor{}
	case apitype.Replicate:
		return &replicate.Adaptor{}
	}
	return nil
}
