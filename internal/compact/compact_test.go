package compact

import "testing"

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestFor(t *testing.T) {
	// The shape of a real user settings file: per-model windows, Opus 5.5 on auto.
	user := []byte(`{
		"model": "opus",
		"modelSettings": {
			"claude-opus-5": {"autoCompactWindow": 1000000},
			"claude-opus-5-5": {"effortLevel": "high", "autoCompactWindow": "auto"},
			"claude-sonnet-5-5": {"autoCompactWindow": 1000000},
			"claude-sonnet-4-5": {"autoCompactWindow": 150000}
		}
	}`)

	cases := []struct {
		name     string
		model    string
		env      map[string]string
		settings [][]byte
		want     Limit
	}{
		{"auto on a 1M model compacts near 367K", "claude-opus-5-5", nil, [][]byte{user},
			Limit{Window: 1_000_000, CompactAt: 367_000}},
		{"a 1M window compacts near 967K", "claude-sonnet-5-5", nil, [][]byte{user},
			Limit{Window: 1_000_000, CompactAt: 967_000}},
		{"a family entry is not the model's", "claude-opus-5-5", nil, [][]byte{[]byte(`{"modelSettings":{"claude-opus-5":{"autoCompactWindow":1000000}}}`)},
			Limit{Window: 1_000_000, CompactAt: 367_000}},
		{"no settings means auto", "claude-haiku-5-5", nil, nil,
			Limit{Window: 1_000_000, CompactAt: 367_000}},
		{"auto on a 200K model keeps its window", "claude-opus-4-5", nil, nil,
			Limit{Window: 200_000, CompactAt: 167_000}},
		{"dated ids match the canonical entry", "claude-sonnet-4-5-20250929", nil, [][]byte{user},
			Limit{Window: 200_000, CompactAt: 117_000}},
		{"[1m] ids match the canonical entry and get 1M", "claude-sonnet-4-5[1m]", nil, [][]byte{user},
			Limit{Window: 1_000_000, CompactAt: 117_000}},
		{"the window is capped at the model's", "claude-opus-4-5", nil, [][]byte{[]byte(`{"autoCompactWindow":900000}`)},
			Limit{Window: 200_000, CompactAt: 167_000}},
		{"the top-level key applies to every model", "claude-opus-5-5", nil, [][]byte{[]byte(`{"autoCompactWindow":"600k"}`)},
			Limit{Window: 1_000_000, CompactAt: 567_000}},
		{"a model entry beats the top-level key", "claude-opus-5-5", nil, [][]byte{[]byte(`{"autoCompactWindow":600000,"modelSettings":{"claude-opus-5-5":{"autoCompactWindow":800000}}}`)},
			Limit{Window: 1_000_000, CompactAt: 767_000}},
		{"a later settings file wins", "claude-opus-5-5", nil, [][]byte{user, []byte(`{"autoCompactWindow":500000}`)},
			Limit{Window: 1_000_000, CompactAt: 467_000}},
		{"below the minimum is raised to it", "claude-opus-5-5", nil, [][]byte{[]byte(`{"autoCompactWindow":5000}`)},
			Limit{Window: 1_000_000, CompactAt: 67_000}},
		{"the env var beats every setting", "claude-opus-5-5", map[string]string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "1M"}, [][]byte{user},
			Limit{Window: 1_000_000, CompactAt: 967_000}},
		{"a bad env var is ignored", "claude-opus-5-5", map[string]string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "lots"}, [][]byte{user},
			Limit{Window: 1_000_000, CompactAt: 367_000}},
		{"a percentage override moves the trigger", "claude-opus-5-5", map[string]string{"CLAUDE_AUTOCOMPACT_PCT_OVERRIDE": "50"}, [][]byte{user},
			Limit{Window: 1_000_000, CompactAt: 200_000}},
		{"an out-of-range percentage is ignored", "claude-opus-5-5", map[string]string{"CLAUDE_AUTOCOMPACT_PCT_OVERRIDE": "250"}, nil,
			Limit{Window: 1_000_000, CompactAt: 367_000}},
		{"DISABLE_COMPACT turns it off", "claude-opus-5-5", map[string]string{"DISABLE_COMPACT": "1"}, [][]byte{user},
			Limit{Window: 1_000_000}},
		{"autoCompactEnabled false turns it off", "claude-opus-5-5", nil, [][]byte{[]byte(`{"autoCompactEnabled":false}`)},
			Limit{Window: 1_000_000}},
		{"a later file can turn it back on", "claude-opus-5-5", nil, [][]byte{[]byte(`{"autoCompactEnabled":false}`), []byte(`{"autoCompactEnabled":true}`)},
			Limit{Window: 1_000_000, CompactAt: 367_000}},
		{"broken settings are skipped", "claude-opus-5-5", nil, [][]byte{[]byte(`{broken`), []byte(`{"autoCompactWindow":{"x":1}}`)},
			Limit{Window: 1_000_000, CompactAt: 367_000}},
		{"an unknown model is treated as current", "", nil, nil,
			Limit{Window: 1_000_000, CompactAt: 367_000}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := For(c.model, Inputs{Getenv: env(c.env), Settings: c.settings})
			if got != c.want {
				t.Errorf("For(%q) = %+v, want %+v", c.model, got, c.want)
			}
		})
	}
}

func TestParseTokens(t *testing.T) {
	cases := map[string]int64{
		"400000": 400_000, "400k": 400_000, "400K": 400_000, "1M": 1_000_000, "1.5m": 1_500_000,
		" 500k ": 500_000, "": 0, "auto": 0, "-5": 0, "k": 0,
	}

	for in, want := range cases {
		if got := parseTokens(in); got != want {
			t.Errorf("parseTokens(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestCanonical(t *testing.T) {
	cases := map[string]string{
		"claude-opus-5-5":                "claude-opus-5-5",
		"claude-sonnet-4-5-20250929":     "claude-sonnet-4-5",
		"claude-sonnet-4-5-20250929[1m]": "claude-sonnet-4-5",
		"claude-opus-4-20250514":         "claude-opus-4",
	}

	for in, want := range cases {
		if got := canonical(in); got != want {
			t.Errorf("canonical(%q) = %q, want %q", in, got, want)
		}
	}
}
