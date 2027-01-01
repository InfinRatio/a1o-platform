package openai

import (
	"sync"
	"testing"
)

func TestEmbeddedTokenizerOffline(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("TIKTOKEN_CACHE_DIR", t.TempDir())
	InitTokenEncoders()
	for _, name := range []string{"gpt-4o", "gpt-4", "gpt-3.5-turbo"} {
		if got := CountTokenText("hello world", name); got != 2 {
			t.Fatalf("%s: expected actual encoding, got %d", name, got)
		}
	}
	var calls sync.WaitGroup
	for i := 0; i < 12; i++ {
		calls.Go(func() {
			if got := CountTokenText("hello world", "unknown-model"); got != 2 {
				t.Errorf("unknown fallback: got %d", got)
			}
		})
	}
	calls.Wait()
}
