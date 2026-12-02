package window

import "testing"

func TestFor(t *testing.T) {
	cases := []struct {
		model string
		want  int64
	}{
		// Current models default to 1M.
		{"claude-opus-5-5", OneMillion},
		{"claude-sonnet-5-5", OneMillion},
		{"claude-haiku-5-5", OneMillion},
		{"claude-fable-5-2", OneMillion},
		{"claude-opus-4-6", OneMillion},
		{"claude-sonnet-4-6", OneMillion},
		// Models that predate 1M as the default.
		{"claude-opus-4-5", TwoHundredK},
		{"claude-opus-4-5-20251101", TwoHundredK},
		{"claude-sonnet-4-5-20250929", TwoHundredK},
		{"claude-haiku-4-5-20251001", TwoHundredK},
		{"claude-opus-4-1-20250805", TwoHundredK},
		{"claude-opus-4-20250514", TwoHundredK},
		{"claude-sonnet-4-20250514", TwoHundredK},
		{"claude-3-7-sonnet-20250219", TwoHundredK},
		{"claude-3-5-haiku-20241022", TwoHundredK},
		// The [1m] suffix opts an older model into 1M.
		{"claude-sonnet-4-5[1m]", OneMillion},
		{"claude-sonnet-4-20250514[1m]", OneMillion},
		// Anything unknown gets the current default.
		{"", OneMillion},
		{"some-future-model", OneMillion},
	}

	for _, c := range cases {
		if got := For(c.model); got != c.want {
			t.Errorf("For(%q) = %d, want %d", c.model, got, c.want)
		}
	}
}

func TestPercent(t *testing.T) {
	cases := []struct {
		tokens, window int64
		want           int
	}{
		{0, OneMillion, 0},
		{-5, OneMillion, 0},
		{420_000, OneMillion, 42},
		{4_999, OneMillion, 0},
		{5_000, OneMillion, 1}, // half rounds up
		{100_000, TwoHundredK, 50},
		{250_000, TwoHundredK, 100}, // clamped
		{1, 0, 0},                   // no window
	}

	for _, c := range cases {
		if got := Percent(c.tokens, c.window); got != c.want {
			t.Errorf("Percent(%d, %d) = %d, want %d", c.tokens, c.window, got, c.want)
		}
	}
}
