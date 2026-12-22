package llm

import (
	"encoding/json"
	"testing"

	sdkllm "github.com/xbin-dev/xbin/sdk/llm"
)

// What a provider's model object says of images reaches a session's offer:
// OpenRouter's shape under architecture, or the member itself; silence and
// a text-only list are no.
func TestTakesImages(t *testing.T) {
	for body, want := range map[string]bool{
		`{"input_modalities":["text","image"]}`:                  true,
		`{"architecture":{"input_modalities":["image","text"]}}`: true,
		`{"architecture":{"input_modalities":["text"]}}`:         false,
		`{"architecture":"moe","input_modalities":"image"}`:      false,
		`{}`: false,
	} {
		var extra map[string]json.RawMessage
		if err := json.Unmarshal([]byte(body), &extra); err != nil {
			t.Fatal(err)
		}
		if got := takesImages(sdkllm.Model{Extra: extra}); got != want {
			t.Errorf("%s: %v", body, got)
		}
	}
}
