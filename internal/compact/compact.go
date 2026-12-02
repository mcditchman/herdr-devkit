// Package compact works out when Claude Code will auto-compact a session:
// the point the sidebar's context bar fills up to.
//
// From https://code.claude.com/docs/en/model-config ("Context window and
// auto-compaction") and /docs/en/env-vars:
//
//   - The auto-compact window is a token count (100K or more), capped at the
//     model's context window. "auto" is a window Anthropic tunes per model:
//     400K on current models with a native 1M window.
//   - It comes from, first to last: CLAUDE_CODE_AUTO_COMPACT_WINDOW; the
//     --autocompact flag (which a hook cannot see); the model's
//     modelSettings entry; the top-level autoCompactWindow setting.
//   - Compaction runs a little below the window: the docs give about 367K
//     for 400K and about 967K for 1M. CLAUDE_AUTOCOMPACT_PCT_OVERRIDE moves it
//     to a percentage of the window instead.
//   - DISABLE_COMPACT, or autoCompactEnabled false, turns it off.
package compact

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/mcditchman/herdr-app-vitals/internal/window"
)

const (
	// autoNativeMillion is what "auto" means on a model with a 1M window.
	autoNativeMillion int64 = 400_000
	// margin is how far below the window compaction runs, per the docs'
	// examples (400K -> ~367K, 1M -> ~967K).
	margin int64 = 33_000
	// minWindow is the smallest window Claude Code accepts.
	minWindow int64 = 100_000
)

// Inputs is where the settings come from.
type Inputs struct {
	Getenv func(string) string
	// Settings are settings.json contents, lowest precedence first (user,
	// then project, then local). Unreadable ones are skipped.
	Settings [][]byte
}

// Limit is where a session's context stops.
type Limit struct {
	// Window is the model's context window.
	Window int64
	// CompactAt is roughly where auto-compaction runs, or 0 when it is off.
	CompactAt int64
}

// For works out model's limit. model is a model id as the transcript has it
// ("claude-opus-5-5", "claude-sonnet-4-5-20250929", "claude-sonnet-4-5[1m]").
func For(model string, in Inputs) Limit {
	limit := Limit{Window: window.For(model)}

	s := merge(in.Settings, canonical(model))
	if truthy(in.Getenv("DISABLE_COMPACT")) || (s.enabled != nil && !*s.enabled) {
		return limit
	}

	size := autoWindow(limit.Window)
	switch {
	case parseTokens(in.Getenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW")) > 0:
		size = parseTokens(in.Getenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW"))
	case s.window > 0:
		size = s.window
	}

	size = min(max(size, minWindow), limit.Window)

	if pct, err := strconv.Atoi(strings.TrimSpace(in.Getenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"))); err == nil && pct >= 1 && pct <= 100 {
		limit.CompactAt = size * int64(pct) / 100
		return limit
	}

	limit.CompactAt = max(size-margin, size/2)

	return limit
}

// autoWindow is what "auto" resolves to: 400K on a native 1M model. The docs
// name no other value, so a smaller model keeps its own window.
func autoWindow(modelWindow int64) int64 {
	if modelWindow >= window.OneMillion {
		return autoNativeMillion
	}

	return modelWindow
}

var dateSuffix = regexp.MustCompile(`-\d{8}$`)

// canonical is the name modelSettings files a model under: no [1m] marker
// and no date suffix ("claude-sonnet-4-5-20250929[1m]" -> "claude-sonnet-4-5").
func canonical(model string) string {
	base, _, _ := strings.Cut(model, "[")
	return dateSuffix.ReplaceAllString(base, "")
}

type resolved struct {
	window  int64 // 0: auto or unset
	enabled *bool
}

// merge reads the window and the on/off switch from every settings file,
// later files winning. Within a file the model's own entry beats the
// top-level key.
func merge(files [][]byte, model string) resolved {
	var r resolved

	for _, data := range files {
		var f struct {
			AutoCompactWindow  json.RawMessage `json:"autoCompactWindow"`
			AutoCompactEnabled *bool           `json:"autoCompactEnabled"`
			ModelSettings      map[string]struct {
				AutoCompactWindow json.RawMessage `json:"autoCompactWindow"`
			} `json:"modelSettings"`
		}
		if json.Unmarshal(data, &f) != nil {
			continue
		}

		if f.AutoCompactEnabled != nil {
			r.enabled = f.AutoCompactEnabled
		}

		if size, ok := windowValue(f.AutoCompactWindow); ok {
			r.window = size
		}

		if entry, ok := f.ModelSettings[model]; ok {
			if size, ok := windowValue(entry.AutoCompactWindow); ok {
				r.window = size
			}
		}
	}

	return r
}

// windowValue reads an autoCompactWindow value: a token count, or "auto"
// (returned as 0). ok is false when the value is absent or unreadable.
func windowValue(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false
	}

	var text string
	if json.Unmarshal(raw, &text) == nil {
		if strings.EqualFold(strings.TrimSpace(text), "auto") {
			return 0, true
		}

		n := parseTokens(text)

		return n, n > 0
	}

	var n float64
	if json.Unmarshal(raw, &n) == nil && n > 0 {
		return int64(n), true
	}

	return 0, false
}

// parseTokens reads "400000", "400k", "1M" or "1.5m"; 0 when it cannot.
func parseTokens(s string) int64 {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0
	}

	scale := 1.0
	switch {
	case strings.HasSuffix(s, "k"):
		scale, s = 1_000, strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		scale, s = 1_000_000, strings.TrimSuffix(s, "m")
	}

	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 {
		return 0
	}

	return int64(n * scale)
}

func truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	}

	return false
}
