package vitals

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mcditchman/herdr-devkit/internal/compact"
	"github.com/mcditchman/herdr-devkit/internal/window"
)

var t0 = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

// noCompaction is a session that never compacts: the bar fills to the window.
func noCompaction(model string) compact.Limit { return compact.Limit{Window: window.For(model)} }

// plain looks things up as a session that never compacts, outside any checkout.
var plain = Lookup{Limit: noCompaction, Root: func(dir string) string { return dir }}

const (
	session  = "11111111-2222-3333-4444-555555555555"
	session2 = "99999999-2222-3333-4444-555555555555"
	path     = "/t/session.jsonl"
)

// noTail is a transcript that cannot be read.
func noTail(string) []byte { return nil }

// tailOf serves fixed transcript lines for path.
func tailOf(lines string) Tail {
	return func(p string) []byte {
		if p != path {
			return nil
		}

		return []byte(lines)
	}
}

func usageLine(model string, tokens int64) string {
	return `{"type":"assistant","message":{"model":"` + model + `","usage":{"input_tokens":` +
		strconv.FormatInt(tokens, 10) + `,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n"
}

func ev(name string) Event {
	return Event{Name: name, SessionID: session, TranscriptPath: path}
}

func subagent(name, id string) Event {
	e := ev(name)
	e.AgentID = id

	return e
}

func monitorStart(toolUseID, taskID string, timeoutMs int64, persistent bool) Event {
	e := ev(PostToolUse)
	e.ToolName, e.ToolUseID = "Monitor", toolUseID
	e.ToolInput = json.RawMessage(`{"command":"watch","timeout_ms":600000}`)
	e.ToolResponse = json.RawMessage(`{"taskId":"` + taskID + `","timeoutMs":` +
		strconv.FormatInt(timeoutMs, 10) + `,"persistent":` + strconv.FormatBool(persistent) + `}`)

	return e
}

func taskStop(taskID, response string) Event {
	e := ev(PostToolUse)
	e.ToolName, e.ToolUseID = "TaskStop", "toolu_stop"
	e.ToolInput = json.RawMessage(`{"task_id":"` + taskID + `"}`)
	e.ToolResponse = json.RawMessage(response)

	return e
}

func stopWith(tasks ...Task) Event {
	e := ev(Stop)
	e.BackgroundTasks = &tasks

	return e
}

func apply(s *State, at time.Time, tail Tail, events ...Event) {
	for _, e := range events {
		Apply(s, e, at, tail)
	}
}

func keys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

func TestContextFromTranscript(t *testing.T) {
	var s State
	apply(&s, t0, tailOf(usageLine("claude-opus-5-5", 420_000)), ev(PostToolBatch))

	got := Labels(s, plain)
	want := map[string]string{LabelContext: "42", LabelTokens: "420000", LabelWindow: "1000000"}
	if !maps.Equal(got, want) {
		t.Errorf("Labels = %v, want %v", got, want)
	}
}

func TestContextUsesTheModelsWindow(t *testing.T) {
	var s State
	apply(&s, t0, tailOf(usageLine("claude-sonnet-4-5-20250929", 100_000)), ev(Stop))

	if got := Labels(s, plain)[LabelContext]; got != "50" {
		t.Errorf("ctx = %q, want 50 (200k window)", got)
	}
}

func TestSubagentEventsLeaveTheContextAlone(t *testing.T) {
	var s State
	apply(&s, t0, tailOf(usageLine("claude-opus-5-5", 100_000)), ev(Stop))

	inside := ev(PostToolBatch)
	inside.AgentID = "a1"
	apply(&s, t0, tailOf(usageLine("claude-opus-5-5", 900_000)), inside)

	if s.Context.Tokens != 100_000 {
		t.Errorf("tokens = %d, want the main thread's 100000", s.Context.Tokens)
	}
}

func TestCompactionKeepsTheModel(t *testing.T) {
	var s State
	apply(&s, t0, tailOf(usageLine("claude-sonnet-4-5", 150_000)), ev(Stop))
	apply(&s, t0, tailOf(`{"type":"system","subtype":"compact_boundary","compactMetadata":{"postTokens":20000}}`+"\n"), ev(PostCompact))

	if s.Context.Tokens != 20_000 || s.Context.Model != "claude-sonnet-4-5" {
		t.Errorf("context = %+v, want 20000 tokens of claude-sonnet-4-5", s.Context)
	}

	if got := Labels(s, plain)[LabelContext]; got != "10" {
		t.Errorf("ctx = %q, want 10 (200k window)", got)
	}
}

func TestResumeTakesContextTokens(t *testing.T) {
	var s State
	e := ev(SessionStart)
	e.Source, e.Model = "resume", "claude-opus-5-5"
	tokens := int64(300_000)
	e.ContextTokens = &tokens

	apply(&s, t0, noTail, e)

	if got := Labels(s, plain)[LabelContext]; got != "30" {
		t.Errorf("ctx = %q, want 30", got)
	}
}

func TestUnreadableTranscriptKeepsTheLastContext(t *testing.T) {
	var s State
	apply(&s, t0, tailOf(usageLine("claude-opus-5-5", 100_000)), ev(Stop))
	apply(&s, t0, noTail, ev(PostToolBatch))

	if s.Context.Tokens != 100_000 {
		t.Errorf("tokens = %d, want 100000 kept", s.Context.Tokens)
	}
}

func TestSubagentsCountStartsAndStops(t *testing.T) {
	var s State
	apply(&s, t0, noTail, subagent(SubagentStart, "a1"), subagent(SubagentStart, "a2"))

	if got := Labels(s, plain)[LabelSubagents]; got != "2" {
		t.Errorf("subagents = %q, want 2", got)
	}

	apply(&s, t0, noTail, subagent(SubagentStop, "a1"))

	if got := Labels(s, plain)[LabelSubagents]; got != "1" {
		t.Errorf("subagents = %q, want 1", got)
	}

	apply(&s, t0, noTail, subagent(SubagentStop, "a2"))

	if _, ok := Labels(s, plain)[LabelSubagents]; ok {
		t.Error("no subagents should mean no label")
	}
}

func TestSubagentDuplicateStartCountsOnce(t *testing.T) {
	var s State
	apply(&s, t0, noTail, subagent(SubagentStart, "a1"), subagent(SubagentStart, "a1"))

	if len(s.Subagents) != 1 {
		t.Errorf("subagents = %v, want one", keys(s.Subagents))
	}
}

func TestSubagentStopBeforeStart(t *testing.T) {
	var s State
	// Async hooks can run out of order: the stop lands first.
	apply(&s, t0, noTail, subagent(SubagentStop, "a1"), subagent(SubagentStart, "a1"))

	if len(s.Subagents) != 0 || len(s.Finished) != 0 {
		t.Errorf("subagents = %v, finished = %v; want both empty", keys(s.Subagents), keys(s.Finished))
	}
}

func TestEarlyStopIsForgottenAfterAWhile(t *testing.T) {
	var s State
	apply(&s, t0, noTail, subagent(SubagentStop, "a1"))
	apply(&s, t0.Add(finishedKeep), noTail, ev(PostToolBatch))

	if len(s.Finished) != 0 {
		t.Errorf("finished = %v, want it forgotten", keys(s.Finished))
	}

	// A start that comes even later counts: the stop was not for it.
	apply(&s, t0.Add(finishedKeep), noTail, subagent(SubagentStart, "a1"))

	if len(s.Subagents) != 1 {
		t.Errorf("subagents = %v, want a1", keys(s.Subagents))
	}
}

func TestMonitorRunsUntilItsDeadline(t *testing.T) {
	var s State
	apply(&s, t0, noTail, monitorStart("toolu_m1", "bm1", 600_000, false))

	deadline := t0.Add(10 * time.Minute).UnixMilli()
	if got, want := Labels(s, plain)[LabelMonitors], strconv.FormatInt(deadline, 10); got != want {
		t.Errorf("monitors = %q, want %q", got, want)
	}

	apply(&s, t0.Add(10*time.Minute), noTail, ev(PostToolBatch))

	if len(s.Monitors) != 0 {
		t.Errorf("monitors = %v, want none after the deadline", keys(s.Monitors))
	}
}

func TestMonitorTimeouts(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		statedMs  int64
		persisent bool
		want      time.Duration // 0: no deadline
	}{
		{"the result's timeout wins", `{"timeout_ms":60000}`, 120_000, false, 2 * time.Minute},
		{"else the call's", `{"timeout_ms":60000}`, 0, false, time.Minute},
		{"else the default", `{}`, 0, false, defaultMonitorTimeout},
		{"capped", `{}`, 99 * 60_000, false, maxMonitorTimeout},
		{"persistent has none", `{}`, 600_000, true, 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := monitorStart("toolu_m", "bm", c.statedMs, c.persisent)
			e.ToolInput = json.RawMessage(c.input)

			var s State
			apply(&s, t0, noTail, e)

			var want int64
			if c.want > 0 {
				want = t0.Add(c.want).UnixMilli()
			}

			if got := s.Monitors["toolu_m"].Deadline; got != want {
				t.Errorf("deadline = %d, want %d", got, want)
			}
		})
	}
}

func TestFailedMonitorCallIsNotCounted(t *testing.T) {
	var s State
	e := ev(PostToolUse)
	e.ToolName, e.ToolUseID = "Monitor", "toolu_m1"
	e.ToolResponse = json.RawMessage(`"Error: command not allowed"`)

	apply(&s, t0, noTail, e)

	if len(s.Monitors) != 0 {
		t.Errorf("monitors = %v, want none", keys(s.Monitors))
	}
}

func TestTaskStopEndsItsMonitor(t *testing.T) {
	var s State
	apply(&s, t0, noTail,
		monitorStart("toolu_m1", "bm1", 600_000, false),
		monitorStart("toolu_m2", "bm2", 600_000, false),
		taskStop("bm1", `{"message":"Successfully stopped task: bm1 (watch)","task_id":"bm1"}`),
	)

	if got := keys(s.Monitors); !slices.Equal(got, []string{"toolu_m2"}) {
		t.Errorf("monitors = %v, want [toolu_m2]", got)
	}
}

func TestTaskStopFindsTheTaskInItsInput(t *testing.T) {
	var s State
	apply(&s, t0, noTail,
		monitorStart("toolu_m1", "bm1", 600_000, false),
		taskStop("bm1", `{"message":"Successfully stopped task: bm1 (watch)"}`),
	)

	if len(s.Monitors) != 0 {
		t.Errorf("monitors = %v, want none", keys(s.Monitors))
	}
}

func TestFailedTaskStopKeepsTheMonitor(t *testing.T) {
	var s State
	apply(&s, t0, noTail,
		monitorStart("toolu_m1", "bm1", 600_000, false),
		taskStop("bm1", `"Error: no task found with ID bm1"`),
	)

	if len(s.Monitors) != 1 {
		t.Errorf("monitors = %v, want toolu_m1 kept", keys(s.Monitors))
	}
}

func TestMonitorEndNotificationEndsIt(t *testing.T) {
	var s State
	apply(&s, t0, noTail,
		monitorStart("toolu_m1", "bm1", 600_000, false),
		monitorStart("toolu_m2", "bm2", 600_000, false),
		monitorStart("toolu_m3", "bm3", 600_000, false),
	)

	notifications := `{"type":"user","message":{"content":"<task-notification>\n<task-id>bm1</task-id>\n<tool-use-id>toolu_m1</tool-use-id>\n<status>completed</status>\n</task-notification>"}}` + "\n" +
		`{"type":"user","message":{"content":"<task-notification>\n<task-id>bm2</task-id>\n<event>[Monitor expired after 10m with no events delivered.]</event>\n</task-notification>"}}` + "\n" +
		`{"type":"user","message":{"content":"<task-notification>\n<task-id>bm3</task-id>\n<event>3 new comments</event>\n</task-notification>"}}` + "\n"

	apply(&s, t0, tailOf(notifications), ev(UserPromptSubmit))

	if got := keys(s.Monitors); !slices.Equal(got, []string{"toolu_m3"}) {
		t.Errorf("monitors = %v, want [toolu_m3] (an event does not end it)", got)
	}
}

func TestStopReplacesCountsWithItsTaskList(t *testing.T) {
	var s State
	apply(&s, t0, noTail,
		subagent(SubagentStart, "a-gone"), // its stop was missed
		subagent(SubagentStart, "a-bg"),
		monitorStart("toolu_m1", "bm1", 600_000, false),
		monitorStart("toolu_gone", "bgone", 600_000, false),
	)

	apply(&s, t0.Add(time.Minute), noTail, stopWith(
		Task{ID: "a-bg", Type: "subagent", Status: "running"},
		Task{ID: "wf1", Type: "workflow", Status: "running"},
		Task{ID: "bm1", Type: "monitor", Status: "running"},
		Task{ID: "bnew", Type: "monitor", Status: "running"},
		Task{ID: "bsh", Type: "shell", Status: "running"},
		Task{ID: "a-done", Type: "subagent", Status: "completed"},
	))

	if got := keys(s.Subagents); !slices.Equal(got, []string{"a-bg", "wf1"}) {
		t.Errorf("subagents = %v, want [a-bg wf1]", got)
	}

	if s.Subagents["a-bg"].Started != t0.UnixMilli() {
		t.Error("a known subagent should keep its start time")
	}

	if got := keys(s.Monitors); !slices.Equal(got, []string{"task:bnew", "toolu_m1"}) {
		t.Errorf("monitors = %v, want [task:bnew toolu_m1]", got)
	}

	if s.Monitors["task:bnew"].Deadline != 0 {
		t.Error("a monitor only known from the list has no deadline")
	}

	if s.Monitors["toolu_m1"].Deadline == 0 {
		t.Error("a known monitor should keep its deadline")
	}
}

func TestStopWithNothingInFlightClearsCounts(t *testing.T) {
	var s State
	apply(&s, t0, noTail,
		subagent(SubagentStart, "a1"),
		subagent(SubagentStop, "a-early"),
		monitorStart("toolu_m1", "bm1", 600_000, false),
		stopWith(),
	)

	if len(s.Subagents) != 0 || len(s.Monitors) != 0 || len(s.Finished) != 0 {
		t.Errorf("state = %+v, want no subagents, monitors or early stops", s)
	}
}

func TestStopWithoutATaskListChangesNoCounts(t *testing.T) {
	var s State
	apply(&s, t0, noTail, subagent(SubagentStart, "a1"), ev(Stop))

	if len(s.Subagents) != 1 {
		t.Errorf("subagents = %v, want a1 kept (no task list to go by)", keys(s.Subagents))
	}
}

func TestSubagentStopTaskListKeepsForegroundSubagents(t *testing.T) {
	var s State
	apply(&s, t0, noTail,
		subagent(SubagentStart, "a1"),
		subagent(SubagentStart, "a2"),
		monitorStart("toolu_m1", "bm1", 600_000, false),
	)

	stop := subagent(SubagentStop, "a1")
	tasks := []Task{{ID: "a1", Type: "subagent", Status: "running"}}
	stop.BackgroundTasks = &tasks
	apply(&s, t0, noTail, stop)

	if got := keys(s.Subagents); !slices.Equal(got, []string{"a2"}) {
		t.Errorf("subagents = %v, want [a2] (foreground a2 is not in the list)", got)
	}

	if len(s.Monitors) != 0 {
		t.Errorf("monitors = %v, want none (not in the list)", keys(s.Monitors))
	}
}

func TestUnknownTaskStatusCountsAsRunning(t *testing.T) {
	var s State
	apply(&s, t0, noTail, stopWith(Task{ID: "a1", Type: "Subagent", Status: "pending"}))

	if len(s.Subagents) != 1 {
		t.Errorf("subagents = %v, want a1", keys(s.Subagents))
	}
}

func TestNewSessionStartsOver(t *testing.T) {
	var s State
	apply(&s, t0, tailOf(usageLine("claude-opus-5-5", 100_000)), subagent(SubagentStart, "a1"), ev(Stop))
	s.Published = map[string]string{LabelSubagents: "1"}

	next := ev(PostToolBatch)
	next.SessionID = session2
	apply(&s, t0, noTail, next)

	if s.SessionID != session2 || s.HasContext || len(s.Subagents) != 0 {
		t.Errorf("state = %+v, want a fresh session2", s)
	}

	if s.Published[LabelSubagents] != "1" {
		t.Error("what was published must be kept, to clear it")
	}
}

func TestSessionStartClearStartsOver(t *testing.T) {
	for _, source := range []string{"startup", "clear"} {
		t.Run(source, func(t *testing.T) {
			var s State
			apply(&s, t0, noTail, subagent(SubagentStart, "a1"))

			start := ev(SessionStart)
			start.Source = source
			apply(&s, t0, noTail, start)

			if len(s.Subagents) != 0 {
				t.Errorf("subagents = %v, want none", keys(s.Subagents))
			}
		})
	}
}

func TestSessionStartCompactKeepsCounts(t *testing.T) {
	var s State
	apply(&s, t0, noTail, subagent(SubagentStart, "a1"))

	start := ev(SessionStart)
	start.Source = "compact"
	apply(&s, t0, noTail, start)

	if len(s.Subagents) != 1 {
		t.Errorf("subagents = %v, want a1 kept", keys(s.Subagents))
	}
}

func TestSessionEndClearsEverything(t *testing.T) {
	var s State
	apply(&s, t0, tailOf(usageLine("claude-opus-5-5", 100_000)), subagent(SubagentStart, "a1"), ev(Stop))
	s.Published = Labels(s, plain)

	apply(&s, t0, noTail, ev(SessionEnd))

	if len(Labels(s, plain)) != 0 {
		t.Errorf("labels = %v, want none", Labels(s, plain))
	}

	changes := Changes(s.Published, Labels(s, plain))
	for _, k := range []string{LabelContext, LabelTokens, LabelWindow, LabelSubagents} {
		if v, ok := changes[k]; !ok || v != "" {
			t.Errorf("change for %s = %q, %v; want cleared", k, v, ok)
		}
	}
}

func TestMonitorsLabelListsSortedDeadlines(t *testing.T) {
	s := State{Monitors: map[string]Monitor{
		"b": {TaskID: "b", Deadline: 300},
		"a": {TaskID: "a", Deadline: 0},
		"c": {TaskID: "c", Deadline: 100},
	}}

	if got := Labels(s, plain)[LabelMonitors]; got != "0,100,300" {
		t.Errorf("monitors = %q, want 0,100,300", got)
	}
}

func TestChangesAndAssignments(t *testing.T) {
	published := map[string]string{LabelContext: "41", LabelSubagents: "2", LabelWindow: "1000000"}
	want := map[string]string{LabelContext: "42", LabelWindow: "1000000", LabelMonitors: "0"}

	got := Assignments(Changes(published, want))
	expected := []string{"vitals.ctx=42", "vitals.monitors=0", "vitals.subagents="}

	if !slices.Equal(got, expected) {
		t.Errorf("Assignments = %v, want %v", got, expected)
	}

	if len(Changes(want, want)) != 0 {
		t.Error("no change should mean nothing to write")
	}
}

func TestParseEvent(t *testing.T) {
	e, err := ParseEvent([]byte(`{"hook_event_name":"Stop","session_id":"` + session + `","transcript_path":"/x.jsonl",
		"background_tasks":[{"id":"bm1","type":"monitor","status":"running","description":"watch"}],"unknown":1}`))
	if err != nil {
		t.Fatal(err)
	}

	if e.Name != Stop || e.SessionID != session || e.BackgroundTasks == nil || (*e.BackgroundTasks)[0].Type != "monitor" {
		t.Errorf("ParseEvent = %+v", e)
	}

	e, err = ParseEvent([]byte(`{"hook_event_name":"Stop"}`))
	if err != nil || e.BackgroundTasks != nil {
		t.Errorf("a Stop without background_tasks should leave it nil: %+v, %v", e, err)
	}

	if _, err := ParseEvent([]byte(`not json`)); err == nil {
		t.Error("ParseEvent should fail on bad input")
	}
}

func agentLaunch(agentID, status string) Event {
	e := ev(PostToolUse)
	e.ToolName, e.ToolUseID = "Agent", "toolu_agent_"+agentID
	e.ToolResponse = json.RawMessage(`{"isAsync":true,"status":"` + status + `","agentId":"` + agentID + `","description":"x"}`)

	return e
}

func subagentStopWith(id string, tasks ...Task) Event {
	e := subagent(SubagentStop, id)
	e.BackgroundTasks = &tasks

	return e
}

func completed(agentID string) string {
	return `{"type":"user","message":{"content":"<task-notification>\n<task-id>` + agentID +
		`</task-id>\n<tool-use-id>toolu_x</tool-use-id>\n<status>completed</status>\n</task-notification>"}}` + "\n"
}

// What the captured test session did: a background subagent starts its own
// background shell and ends its turn (SubagentStop) while that runs, wakes
// when it finishes (SubagentStart again), then really ends.
func TestBackgroundSubagentPauseIsNotItsEnd(t *testing.T) {
	var s State
	running := Task{ID: "a-bg", Type: "subagent", Status: "running"}

	apply(&s, t0, noTail,
		subagent(SubagentStart, "a-bg"),
		agentLaunch("a-bg", "async_launched"),
		subagentStopWith("a-bg", running),
	)

	if len(s.Subagents) != 1 {
		t.Fatalf("subagents = %v, want a-bg still running through its pause", keys(s.Subagents))
	}

	apply(&s, t0, noTail, subagent(SubagentStart, "a-bg"), subagentStopWith("a-bg", running))

	if len(s.Subagents) != 1 {
		t.Fatalf("subagents = %v, want a-bg once", keys(s.Subagents))
	}

	apply(&s, t0, tailOf(completed("a-bg")), ev(UserPromptSubmit))

	if len(s.Subagents) != 0 {
		t.Errorf("subagents = %v, want none after its completion notification", keys(s.Subagents))
	}
}

func TestLaunchResultBeforeStartKeepsBackground(t *testing.T) {
	var s State
	apply(&s, t0, noTail, agentLaunch("a-bg", "async_launched"), subagent(SubagentStart, "a-bg"), subagent(SubagentStop, "a-bg"))

	if !s.Subagents["a-bg"].Background {
		t.Errorf("subagents = %+v, want a-bg running in the background", s.Subagents)
	}
}

// The second captured run: while the subagent waits on its own background
// shell, Claude Code's task lists (Stop's included) hold the shell, not the
// subagent. It is still running.
func TestPausedBackgroundSubagentLeftOutOfTaskListsStillCounts(t *testing.T) {
	var s State
	shell := Task{ID: "bsh", Type: "shell", Status: "running"}
	apply(&s, t0, noTail,
		agentLaunch("a-bg", "async_launched"),
		subagent(SubagentStart, "a-bg"),
		subagentStopWith("a-bg", Task{ID: "a-bg", Type: "subagent", Status: "running"}, shell),
		subagentStopWith("a-helper", shell),
		stopWith(shell),
	)

	if got := keys(s.Subagents); !slices.Equal(got, []string{"a-bg"}) {
		t.Fatalf("subagents = %v, want a-bg through its pause", got)
	}

	apply(&s, t0.Add(time.Minute), tailOf(completed("a-bg")), ev(UserPromptSubmit))

	if len(s.Subagents) != 0 {
		t.Errorf("subagents = %v, want none after its notification", keys(s.Subagents))
	}
}

func TestBackgroundSubagentWithNoSignForAWhileIsDropped(t *testing.T) {
	var s State
	apply(&s, t0, noTail, agentLaunch("a-bg", "async_launched"))

	// Listed: a sign of it, which restarts the wait.
	apply(&s, t0.Add(20*time.Minute), noTail, stopWith(Task{ID: "a-bg", Type: "subagent", Status: "running"}))
	apply(&s, t0.Add(49*time.Minute), noTail, stopWith())

	if len(s.Subagents) != 1 {
		t.Fatalf("subagents = %v, want a-bg: seen 29 minutes ago", keys(s.Subagents))
	}

	apply(&s, t0.Add(50*time.Minute), noTail, stopWith())

	if len(s.Subagents) != 0 {
		t.Errorf("subagents = %v, want a-bg dropped after %s without a sign", keys(s.Subagents), staleAfter)
	}
}

func TestForegroundSubagentLeftOutOfAStopListHasEnded(t *testing.T) {
	var s State
	apply(&s, t0, noTail,
		subagent(SubagentStart, "a-fg"),
		agentLaunch("a-bg", "async_launched"),
		// Another subagent's list leaves both out: neither is judged by it.
		subagentStopWith("a-other"),
	)

	if got := keys(s.Subagents); !slices.Equal(got, []string{"a-bg", "a-fg"}) {
		t.Fatalf("subagents = %v, want both kept", got)
	}

	apply(&s, t0, noTail, stopWith())

	if got := keys(s.Subagents); !slices.Equal(got, []string{"a-bg"}) {
		t.Errorf("subagents = %v, want only the background one past the turn", got)
	}
}

func TestForegroundAgentResultDoesNotMarkBackground(t *testing.T) {
	for _, status := range []string{"completed", ""} {
		var s State
		apply(&s, t0, noTail, subagent(SubagentStart, "a1"), agentLaunch("a1", status), subagent(SubagentStop, "a1"))

		if len(s.Subagents) != 0 {
			t.Errorf("status %q: subagents = %v, want a1 ended by its stop", status, keys(s.Subagents))
		}
	}

	var s State
	e := ev(PostToolUse)
	e.ToolName, e.ToolResponse = "Agent", json.RawMessage(`"Error: agent type not found"`)
	apply(&s, t0, noTail, e)

	if len(s.Subagents) != 0 {
		t.Errorf("a failed launch should not count: %v", keys(s.Subagents))
	}
}

func TestHelperAgentStopsDoNotTouchCounts(t *testing.T) {
	var s State
	apply(&s, t0, noTail, subagent(SubagentStart, "a1"))

	// Claude Code's own helpers stop without starting, with no agent type.
	helper := subagent(SubagentStop, "a-helper")
	apply(&s, t0, noTail, helper, helper)

	if got := keys(s.Subagents); !slices.Equal(got, []string{"a1"}) {
		t.Errorf("subagents = %v, want [a1]", got)
	}
}

func TestStopMarksListedSubagentsBackground(t *testing.T) {
	var s State
	apply(&s, t0, noTail, subagent(SubagentStart, "a1"), stopWith(Task{ID: "a1", Type: "subagent", Status: "running"}))

	if !s.Subagents["a1"].Background {
		t.Error("a subagent running past its turn's end runs in the background")
	}

	// So its next SubagentStop is a pause, not its end.
	apply(&s, t0, noTail, subagent(SubagentStop, "a1"))

	if len(s.Subagents) != 1 {
		t.Errorf("subagents = %v, want a1 kept", keys(s.Subagents))
	}
}

func completedAt(agentID string, at time.Time) string {
	return `{"type":"user","message":{"content":"<task-notification>\n<task-id>` + agentID +
		`</task-id>\n<status>completed</status>\n</task-notification>"},"timestamp":"` +
		at.UTC().Format(time.RFC3339Nano) + `"}` + "\n"
}

// The live trace: Claude Code reports a background subagent done when its turn
// ends (it waits on a shell of its own), resumes it when the shell finishes,
// then reports it done again. The first report must not end the second run.
func TestResumedSubagentIsNotEndedByItsEarlierReport(t *testing.T) {
	var s State
	start := t0
	apply(&s, start, noTail, agentLaunch("a1", "async_launched"), subagent(SubagentStart, "a1"))

	paused := completedAt("a1", start.Add(8*time.Second))
	apply(&s, start.Add(8*time.Second), tailOf(paused), subagent(SubagentStop, "a1"), ev(UserPromptSubmit))

	if len(s.Subagents) != 0 {
		t.Fatalf("subagents = %v, want none: Claude Code reported it done", keys(s.Subagents))
	}

	wake := start.Add(44 * time.Second)
	apply(&s, wake, tailOf(paused), subagent(SubagentStart, "a1"))

	if got := keys(s.Subagents); !slices.Equal(got, []string{"a1"}) {
		t.Fatalf("subagents = %v, want a1 counted again once it wakes", got)
	}

	apply(&s, wake.Add(time.Second), tailOf(paused), ev(PostToolBatch))

	if len(s.Subagents) != 1 {
		t.Fatalf("subagents = %v, want a1 still running: the report predates its wake", keys(s.Subagents))
	}

	final := paused + completedAt("a1", wake.Add(3*time.Second))
	apply(&s, wake.Add(3*time.Second), tailOf(final), ev(UserPromptSubmit))

	if len(s.Subagents) != 0 {
		t.Errorf("subagents = %v, want none after its final report", keys(s.Subagents))
	}
}

// A hook that runs late can record a wake after the report of the run it
// started: that report still ends it at the next list that leaves it out.
func TestLateWakeIsEndedByTheNextListWithoutIt(t *testing.T) {
	var s State
	report := completedAt("a1", t0.Add(time.Second))

	apply(&s, t0, noTail, agentLaunch("a1", "async_launched"))
	apply(&s, t0.Add(2*time.Second), tailOf(report), subagent(SubagentStart, "a1"))

	if len(s.Subagents) != 1 || s.Subagents["a1"].Reported == 0 {
		t.Fatalf("subagents = %+v, want a1 kept with its report noted", s.Subagents)
	}

	listed := Task{ID: "a1", Type: "subagent", Status: "running"}
	apply(&s, t0.Add(3*time.Second), noTail, subagentStopWith("a-helper", listed))

	if len(s.Subagents) != 1 {
		t.Fatalf("subagents = %v, want a1 kept while a list holds it", keys(s.Subagents))
	}

	apply(&s, t0.Add(4*time.Second), noTail, subagentStopWith("a-helper2"))

	if len(s.Subagents) != 0 {
		t.Errorf("subagents = %v, want a1 ended: reported done and no longer listed", keys(s.Subagents))
	}
}

func TestReportWithoutATimeEndsTheSubagent(t *testing.T) {
	var s State
	apply(&s, t0, noTail, agentLaunch("a1", "async_launched"), subagent(SubagentStart, "a1"))
	apply(&s, t0, tailOf(completed("a1")), ev(UserPromptSubmit))

	if len(s.Subagents) != 0 {
		t.Errorf("subagents = %v, want none", keys(s.Subagents))
	}
}

func TestContextIsAShareOfTheCompactionPoint(t *testing.T) {
	var s State
	apply(&s, t0, tailOf(usageLine("claude-opus-5-5", 183_500)), ev(Stop))

	limit := func(string) compact.Limit { return compact.Limit{Window: 1_000_000, CompactAt: 367_000} }

	got := Labels(s, Lookup{Limit: limit, Root: plain.Root})
	want := map[string]string{LabelContext: "50", LabelTokens: "183500", LabelWindow: "1000000", LabelCompact: "367000"}
	if !maps.Equal(got, want) {
		t.Errorf("Labels = %v, want %v", got, want)
	}
}

func TestLabelsAskForTheSessionsModel(t *testing.T) {
	var s State
	apply(&s, t0, tailOf(usageLine("claude-sonnet-4-5", 1_000)), ev(Stop))

	var asked string
	Labels(s, Lookup{Limit: func(model string) compact.Limit { asked = model; return compact.Limit{Window: 200_000} }, Root: plain.Root})

	if asked != "claude-sonnet-4-5" {
		t.Errorf("asked for %q, want claude-sonnet-4-5", asked)
	}
}

func TestFolderIsTheMainThreadsCheckout(t *testing.T) {
	var s State
	start := ev(SessionStart)
	start.Cwd = "/repo/.claude/worktrees/w1/src"
	apply(&s, t0, noTail, start)

	// A subagent working elsewhere doesn't move the session.
	inside := subagent(SubagentStart, "a1")
	inside.Cwd = "/elsewhere"
	tool := ev(PostToolBatch)
	tool.AgentID, tool.Cwd = "a1", "/elsewhere/too"
	apply(&s, t0, noTail, inside, tool)

	root := func(dir string) string {
		if strings.HasPrefix(dir, "/repo/.claude/worktrees/w1") {
			return "/repo/.claude/worktrees/w1"
		}
		return dir
	}

	got := Labels(s, Lookup{Limit: noCompaction, Root: root})
	if got[LabelFolder] != "/repo/.claude/worktrees/w1" {
		t.Errorf("folder = %q, want the worktree's root", got[LabelFolder])
	}

	// The main thread moving on moves it.
	next := ev(PostToolBatch)
	next.Cwd = "/other"
	apply(&s, t0, noTail, next)

	if got := Labels(s, Lookup{Limit: noCompaction, Root: root})[LabelFolder]; got != "/other" {
		t.Errorf("folder = %q, want /other", got)
	}
}

func TestNoFolderBeforeAnEventSaysOne(t *testing.T) {
	var s State
	apply(&s, t0, noTail, ev(PostToolBatch))

	if _, ok := Labels(s, plain)[LabelFolder]; ok {
		t.Error("an event without cwd should publish no folder")
	}

	s.Cwd = "/x"
	if _, ok := Labels(s, Lookup{Limit: noCompaction, Root: func(string) string { return "" }})[LabelFolder]; ok {
		t.Error("a folder the root lookup can't place should publish nothing")
	}
}

func TestSessionEndClearsTheFolder(t *testing.T) {
	var s State
	start := ev(SessionStart)
	start.Cwd = "/repo"
	apply(&s, t0, noTail, start, ev(SessionEnd))

	if _, ok := Labels(s, plain)[LabelFolder]; ok {
		t.Error("an ended session should publish no folder")
	}
}
