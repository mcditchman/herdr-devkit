package transcript

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func assistant(model string, input, cacheRead, cacheCreate int64, sidechain bool) string {
	side := "false"
	if sidechain {
		side = "true"
	}

	return `{"type":"assistant","isSidechain":` + side + `,"message":{"model":"` + model +
		`","usage":{"input_tokens":` + itoa(input) + `,"cache_read_input_tokens":` + itoa(cacheRead) +
		`,"cache_creation_input_tokens":` + itoa(cacheCreate) + `,"output_tokens":99}}}`
}

func compact(post int64) string {
	return `{"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"auto","preTokens":900000,"postTokens":` + itoa(post) + `}}`
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}

func lines(ls ...string) []byte {
	return []byte(strings.Join(ls, "\n") + "\n")
}

func TestLatestContext(t *testing.T) {
	cases := []struct {
		name   string
		lines  []byte
		want   Context
		wantOK bool
	}{
		{
			name:  "sums input, cache read and cache creation",
			lines: lines(assistant("claude-opus-5-5", 10, 400_000, 2_000, false)),
			want:  Context{Tokens: 402_010, Model: "claude-opus-5-5"}, wantOK: true,
		},
		{
			name: "the last main-thread line wins",
			lines: lines(
				assistant("claude-opus-5-5", 1, 100, 0, false),
				assistant("claude-opus-5-5", 1, 200, 0, false),
			),
			want: Context{Tokens: 201, Model: "claude-opus-5-5"}, wantOK: true,
		},
		{
			name: "subagent lines are ignored",
			lines: lines(
				assistant("claude-opus-5-5", 1, 200, 0, false),
				assistant("claude-haiku-5-5", 1, 999_000, 0, true),
			),
			want: Context{Tokens: 201, Model: "claude-opus-5-5"}, wantOK: true,
		},
		{
			name: "synthetic lines are ignored",
			lines: lines(
				assistant("claude-opus-5-5", 1, 200, 0, false),
				assistant("<synthetic>", 0, 0, 0, false),
			),
			want: Context{Tokens: 201, Model: "claude-opus-5-5"}, wantOK: true,
		},
		{
			name: "zero usage is ignored",
			lines: lines(
				assistant("claude-opus-5-5", 1, 200, 0, false),
				assistant("claude-opus-5-5", 0, 0, 0, false),
			),
			want: Context{Tokens: 201, Model: "claude-opus-5-5"}, wantOK: true,
		},
		{
			name: "a compaction resets to its post tokens and keeps the model",
			lines: lines(
				assistant("claude-opus-5-5", 1, 800_000, 0, false),
				compact(42_000),
			),
			want: Context{Tokens: 42_000, Model: "claude-opus-5-5"}, wantOK: true,
		},
		{
			name: "a request after a compaction wins over it",
			lines: lines(
				compact(42_000),
				assistant("claude-opus-5-5", 1, 50_000, 0, false),
			),
			want: Context{Tokens: 50_001, Model: "claude-opus-5-5"}, wantOK: true,
		},
		{
			name: "a compaction without post tokens says nothing",
			lines: lines(
				assistant("claude-opus-5-5", 1, 200, 0, false),
				`{"type":"system","subtype":"compact_boundary","compactMetadata":{}}`,
			),
			want: Context{Tokens: 201, Model: "claude-opus-5-5"}, wantOK: true,
		},
		{
			name: "broken and unrelated lines are skipped",
			lines: lines(
				assistant("claude-opus-5-5", 1, 200, 0, false),
				`{"type":"assistant", broken`,
				`{"type":"user","message":{"content":"hi"}}`,
				``,
			),
			want: Context{Tokens: 201, Model: "claude-opus-5-5"}, wantOK: true,
		},
		{
			name:  "nothing to read",
			lines: lines(`{"type":"user","message":{"content":"hi"}}`),
		},
		{name: "empty"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := LatestContext(c.lines)
			if ok != c.wantOK || got != c.want {
				t.Errorf("LatestContext = %+v, %v; want %+v, %v", got, ok, c.want, c.wantOK)
			}
		})
	}
}

// notification is a task notification as Claude Code writes it into a user
// line: a JSON string, so its newlines are escaped.
func notification(taskID, toolUseID, status, event string) string {
	body := `<task-notification>\n<task-id>` + taskID + `</task-id>\n`
	if toolUseID != "" {
		body += `<tool-use-id>` + toolUseID + `</tool-use-id>\n`
	}

	if status != "" {
		body += `<status>` + status + `</status>\n`
	}

	if event != "" {
		body += `<event>` + event + `</event>\n`
	}

	return `{"type":"user","message":{"role":"user","content":"` + body + `</task-notification>"}}`
}

func TestEndedTasks(t *testing.T) {
	got := EndedTasks(lines(
		// An event: the monitor keeps running.
		notification("bevent01", "", "", "PR has 2 new comments"),
		// The script exited.
		notification("bdone001", "toolu_done", "completed", ""),
		// A background command failed.
		notification("bfail001", "toolu_fail", "failed", ""),
		// Expired with no events delivered.
		notification("bexpir01", "", "", "[Monitor expired after 10m with no events delivered. Re-arm it.]"),
		// Unicode-escaped tags, as some writers emit them.
		`{"type":"user","message":{"content":"<task-notification>\n<task-id>buni0001</task-id>\n<tool-use-id>toolu_uni</tool-use-id>\n<status>killed</status>\n</task-notification>"}}`,
		// A stop that worked, as its tool result line.
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_stop","content":"{\"message\":\"Successfully stopped task: bstop001 (python watch.py)\",\"task_id\":\"bstop001\"}"}]},"toolUseResult":{"message":"Successfully stopped task: bstop001 (python watch.py)","task_id":"bstop001"}}`,
		// Text that merely mentions the words is not a notification.
		`{"type":"assistant","message":{"content":[{"type":"text","text":"I will check task-id bnotreal later"}]}}`,
	))

	wantTasks := []string{"bdone001", "bfail001", "bexpir01", "buni0001", "bstop001"}
	for _, id := range wantTasks {
		if _, ok := got.TaskIDs[id]; !ok {
			t.Errorf("task %s should have ended", id)
		}
	}

	for _, id := range []string{"bevent01", "bnotreal"} {
		if _, ok := got.TaskIDs[id]; ok {
			t.Errorf("task %s should still be running", id)
		}
	}

	for _, id := range []string{"toolu_done", "toolu_fail", "toolu_uni"} {
		if _, ok := got.ToolUseIDs[id]; !ok {
			t.Errorf("tool use %s should have ended", id)
		}
	}

	if len(got.TaskIDs) != len(wantTasks) {
		t.Errorf("ended tasks = %v, want exactly %v", got.TaskIDs, wantTasks)
	}
}

func TestEndedTasksEmpty(t *testing.T) {
	got := EndedTasks(nil)
	if len(got.TaskIDs) != 0 || len(got.ToolUseIDs) != 0 {
		t.Errorf("EndedTasks(nil) = %+v, want nothing", got)
	}
}

func write(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestReadTail(t *testing.T) {
	cases := []struct {
		name    string
		content string
		max     int64
		want    string
	}{
		{"whole small file", "a\nb\nc\n", 100, "a\nb\nc\n"},
		{"drops a line still being written", "a\nb\npart", 100, "a\nb\n"},
		{"drops the partial first line of a tail", "first-line\nsecond\nthird\n", 12, "third\n"},
		{"a tail starting on the newline keeps the next line", "first-line\nsecond\nthird\n", 15, "second\nthird\n"},
		{"a tail starting on a line boundary keeps it", "aaaa\nbbbb\ncccc\n", 10, "bbbb\ncccc\n"},
		{"no complete line", "partial", 100, ""},
		{"empty", "", 100, ""},
		{"tail with one fragment only", "aaaaaaaaaaaaaaaa\n", 5, ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ReadTail(write(t, c.content), c.max)
			if err != nil {
				t.Fatal(err)
			}

			if string(got) != c.want {
				t.Errorf("ReadTail = %q, want %q", got, c.want)
			}
		})
	}
}

func TestReadTailMissing(t *testing.T) {
	if _, err := ReadTail(filepath.Join(t.TempDir(), "nope.jsonl"), 100); err == nil {
		t.Error("ReadTail of a missing file should fail")
	}
}

func TestEndedTasksKeepTheLatestReportTime(t *testing.T) {
	report := func(at string) string {
		return `{"type":"user","message":{"content":"<task-notification>\n<task-id>a1</task-id>\n<status>completed</status>\n</task-notification>"},"timestamp":"` + at + `"}`
	}

	got := EndedTasks(lines(report("2026-12-02T18:27:46.129Z"), report("2026-12-02T18:27:10.366Z")))

	want := time.Date(2026, 12, 2, 18, 27, 46, 129_000_000, time.UTC)
	if at := got.TaskIDs["a1"]; !at.Equal(want) {
		t.Errorf("a1 ended at %v, want the latest report %v", at, want)
	}

	if at, ok := EndedTasks(lines(notification("b1", "", "completed", ""))).TaskIDs["b1"]; !ok || !at.IsZero() {
		t.Errorf("a report without a timestamp should end it at zero time, got %v, %v", at, ok)
	}
}

// Claude Code's notice for a background subagent that ended its turn while a
// shell of its own runs: a status, but a pause. The later "finished" ends it.
func TestWaitingSubagentNoticeIsNotAnEnd(t *testing.T) {
	waiting := `{"type":"user","message":{"content":"<task-notification>\n<task-id>ac6c</task-id>\n<tool-use-id>toolu_ac6c</tool-use-id>\n\n<status>completed</status>\n<summary>Agent \"Sleep 30s\" is waiting on its own background work</summary>\n<note>This agent stopped with background work of its own still running.</note>\n</task-notification>"},"timestamp":"2026-12-02T18:31:02.225Z"}`
	finished := `{"type":"user","message":{"content":"<task-notification>\n<task-id>ac6c</task-id>\n\n<status>completed</status>\n<summary>Agent \"Sleep 30s\" finished</summary>\n</task-notification>"},"timestamp":"2026-12-02T18:31:31.777Z"}`

	if got := EndedTasks(lines(waiting)); len(got.TaskIDs) != 0 || len(got.ToolUseIDs) != 0 {
		t.Errorf("a waiting notice ended %v / %v, want nothing", got.TaskIDs, got.ToolUseIDs)
	}

	got := EndedTasks(lines(waiting, finished))
	if at := got.TaskIDs["ac6c"]; !at.Equal(time.Date(2026, 12, 2, 18, 31, 31, 777_000_000, time.UTC)) {
		t.Errorf("ac6c ended at %v, want the finished notice's time", at)
	}
}
