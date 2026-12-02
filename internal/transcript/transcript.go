// Package transcript reads what the hooks need from the end of a Claude Code
// session transcript (~/.claude/projects/<slug>/<session-id>.jsonl): the
// context the main thread last sent to the model, and which background tasks
// have reported that they ended.
//
// Every assistant line carries the API usage of the request that produced it;
// input + cache read + cache creation tokens is the context the model saw. A
// compaction resets that, and its boundary line says to what.
package transcript

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"time"
)

// TailBytes is how much of a transcript's end a hook reads. Hooks fire on
// every turn and tool batch, so the latest request is always near the end; a
// single tool result can be large, which is why this is not smaller.
const TailBytes = 512 << 10

// ReadTail returns the complete lines among the last limit bytes of the file at
// path. A line still being written (no trailing newline) is left out, and so
// is the fragment a tail starts in the middle of.
func ReadTail(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}

	from := max(info.Size()-limit, 0)

	// A tail that starts right after a newline starts on a whole line.
	startsWhole := from == 0
	if !startsWhole {
		var prev [1]byte
		if _, err := file.ReadAt(prev[:], from-1); err != nil {
			return nil, err
		}

		startsWhole = prev[0] == '\n'
	}

	content, err := io.ReadAll(io.NewSectionReader(file, from, info.Size()-from))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}

	end := bytes.LastIndexByte(content, '\n')
	if end < 0 {
		return nil, nil
	}

	content = content[:end+1]
	if !startsWhole {
		i := bytes.IndexByte(content, '\n')
		content = content[i+1:]
	}

	return content, nil
}

// Context is what the main thread's latest request sent to the model.
type Context struct {
	// Tokens is input + cache read + cache creation tokens.
	Tokens int64
	// Model is the latest request's model id, kept across a compaction so
	// the window can still be looked up.
	Model string
}

// syntheticModel marks lines Claude Code writes itself (errors, interrupts),
// whose zeroed usage says nothing about the context.
const syntheticModel = "<synthetic>"

type entry struct {
	Type        string `json:"type"`
	Subtype     string `json:"subtype"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		Model string `json:"model"`
		Usage *struct {
			InputTokens              int64 `json:"input_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
	CompactMetadata *struct {
		PostTokens int64 `json:"postTokens"`
	} `json:"compactMetadata"`
}

// Lines are decoded only when they could matter: tool results can be
// megabytes, and decoding each to discard it is the cost this avoids.
var (
	assistantMarker = []byte(`"type":"assistant"`)
	compactMarker   = []byte(`"compact_boundary"`)
)

// LatestContext reports the context of the last main-thread request or
// compaction in lines, and false when lines hold neither.
func LatestContext(lines []byte) (Context, bool) {
	var (
		ctx   Context
		found bool
	)

	for line := range bytes.SplitSeq(lines, []byte("\n")) {
		if !bytes.Contains(line, assistantMarker) && !bytes.Contains(line, compactMarker) {
			continue
		}

		var e entry
		if json.Unmarshal(line, &e) != nil || e.IsSidechain {
			continue
		}

		switch {
		case e.Type == "assistant":
			u := e.Message.Usage
			if u == nil || e.Message.Model == syntheticModel {
				continue
			}

			tokens := u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
			if tokens <= 0 {
				continue
			}

			ctx, found = Context{Tokens: tokens, Model: e.Message.Model}, true
		case e.Type == "system" && e.Subtype == "compact_boundary":
			if e.CompactMetadata == nil || e.CompactMetadata.PostTokens <= 0 {
				continue
			}

			ctx.Tokens, found = e.CompactMetadata.PostTokens, true
		}
	}

	return ctx, found
}

// Ended is the background tasks that lines report as over, each with when
// its latest report was written (zero when the line has no timestamp). A
// background subagent can be reported done and then resumed, so when matters.
type Ended struct {
	// TaskIDs are task ids ("b5pm789eb", or a subagent's agent id) from
	// notifications with a status, monitor expiry notices, and successful
	// TaskStop results.
	TaskIDs map[string]time.Time
	// ToolUseIDs are the ids of the tool calls that started those tasks,
	// where a notification names one.
	ToolUseIDs map[string]time.Time
}

var timestampField = regexp.MustCompile(`"timestamp":"([^"]+)"`)

// lineTime is when a transcript line was written, or zero.
func lineTime(line []byte) time.Time {
	m := timestampField.FindSubmatch(line)
	if m == nil {
		return time.Time{}
	}

	at, err := time.Parse(time.RFC3339Nano, string(m[1]))
	if err != nil {
		return time.Time{}
	}

	return at
}

// mark records id as ended at at, keeping the latest report.
func mark(m map[string]time.Time, id string, at time.Time) {
	if prev, ok := m[id]; !ok || at.After(prev) {
		m[id] = at
	}
}

// The tags inside a task notification. A notification sits inside a JSON
// string, so its angle brackets may be written as JSON unicode escapes.
var (
	notificationBlock = regexp.MustCompile(`(?:<|\\u003c)task-notification(?:>|\\u003e)(.*?)(?:(?:<|\\u003c)/task-notification|$)`)
	taskIDTag         = regexp.MustCompile(`(?:<|\\u003c)task-id(?:>|\\u003e)([A-Za-z0-9_-]+)(?:<|\\u003c)/task-id`)
	toolUseIDTag      = regexp.MustCompile(`(?:<|\\u003c)tool-use-id(?:>|\\u003e)([A-Za-z0-9_-]+)(?:<|\\u003c)/tool-use-id`)
	statusTag         = regexp.MustCompile(`(?:<|\\u003c)status(?:>|\\u003e)`)
	stoppedTask       = regexp.MustCompile(`"toolUseResult":\{"message":"Successfully stopped task: ([A-Za-z0-9_-]+)`)
)

// expiredMarker starts the event Claude Code sends when a monitor times out
// without delivering anything.
var expiredMarker = []byte("[Monitor expired after")

var notificationMarker = []byte("task-notification")

// waitingMarker is in the notification Claude Code sends when a background
// subagent ends its turn while work of its own still runs ("Agent "x" is
// waiting on its own background work"). It carries a status, but the agent
// resumes when that work finishes, and a "finished" notification follows.
var waitingMarker = []byte("waiting on its own background work")

// EndedTasks reports the background tasks that lines say ended. A
// notification without a status is an event from a task still running, and
// a subagent's waiting notice is a pause.
func EndedTasks(lines []byte) Ended {
	ended := Ended{TaskIDs: map[string]time.Time{}, ToolUseIDs: map[string]time.Time{}}

	for line := range bytes.SplitSeq(lines, []byte("\n")) {
		stopped := stoppedTask.FindSubmatch(line)
		if stopped == nil && !bytes.Contains(line, notificationMarker) {
			continue
		}

		at := lineTime(line)
		if stopped != nil {
			mark(ended.TaskIDs, string(stopped[1]), at)
		}

		for _, block := range notificationBlock.FindAllSubmatch(line, -1) {
			body := block[1]
			if !statusTag.Match(body) && !bytes.Contains(body, expiredMarker) {
				continue
			}

			if bytes.Contains(body, waitingMarker) {
				continue
			}

			if m := taskIDTag.FindSubmatch(body); m != nil {
				mark(ended.TaskIDs, string(m[1]), at)
			}

			if m := toolUseIDTag.FindSubmatch(body); m != nil {
				mark(ended.ToolUseIDs, string(m[1]), at)
			}
		}
	}

	return ended
}
