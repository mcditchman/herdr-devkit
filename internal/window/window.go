// Package window knows how many tokens a Claude model's context window holds.
package window

import "strings"

const (
	OneMillion  int64 = 1_000_000
	TwoHundredK int64 = 200_000
)

// legacy are the model id prefixes from before 1M became the default window.
// Every model not listed here (Opus/Sonnet 4.6 and later, the 5 family) has 1M.
var legacy = []string{
	"claude-3",
	"claude-haiku-4-5",
	"claude-sonnet-4-5",
	"claude-sonnet-4-2", // claude-sonnet-4-20250514
	"claude-opus-4-5",
	"claude-opus-4-1",
	"claude-opus-4-2", // claude-opus-4-20250514
}

// oneMillionSuffix is how Claude Code marks an older model run with the 1M
// window opted into, e.g. "claude-sonnet-4-5[1m]".
const oneMillionSuffix = "[1m]"

// For reports model's context window in tokens.
func For(model string) int64 {
	if strings.HasSuffix(model, oneMillionSuffix) {
		return OneMillion
	}

	for _, prefix := range legacy {
		if strings.HasPrefix(model, prefix) {
			return TwoHundredK
		}
	}

	return OneMillion
}

// Percent is tokens as a whole-number share of window, rounded half up and
// clamped to 0..100.
func Percent(tokens, window int64) int {
	if window <= 0 || tokens <= 0 {
		return 0
	}

	return int(min((tokens*100+window/2)/window, 100))
}
