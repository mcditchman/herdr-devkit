// Package vitals turns Claude Code hook events into what the sidebar shows
// for one terminal: context usage, running subagents and running monitors.
//
// Each hook invocation is a separate process, so what has to outlive one is
// kept in State, which the caller loads before Apply and saves after it.
// Events can arrive out of order (async hooks run in parallel), so counts are
// kept as sets of ids, and every Stop replaces them with Claude Code's own
// list of in-flight background work.
package vitals

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mcditchman/herdr-devkit/internal/compact"
	"github.com/mcditchman/herdr-devkit/internal/transcript"
	"github.com/mcditchman/herdr-devkit/internal/window"
)

// State is what one terminal's hooks know between invocations.
type State struct {
	SessionID string `json:"session_id,omitempty"`

	// Cwd is the folder the main thread last worked in. Claude moves into a
	// worktree inside its own process, so the terminal's folder doesn't follow.
	Cwd string `json:"cwd,omitempty"`

	HasContext bool               `json:"has_context,omitempty"`
	Context    transcript.Context `json:"context"`

	// Subagents are running subagents by agent id.
	Subagents map[string]Subagent `json:"subagents,omitempty"`
	// Finished are subagents whose stop arrived before their start: async
	// hooks can run out of order. Unix ms of the stop.
	Finished map[string]int64 `json:"finished,omitempty"`

	// Monitors are running Monitor watches by the id of the call that started
	// them, or "task:<id>" for one only known from a Stop's task list.
	Monitors map[string]Monitor `json:"monitors,omitempty"`

	// Published is the labels last written to the terminal.
	Published map[string]string `json:"published,omitempty"`
}

// Subagent is a running subagent.
type Subagent struct {
	// Started is when it was first seen (unix ms).
	Started int64 `json:"started"`
	// Seen is the last sign of it (unix ms): a start, a stop, or a place in
	// a task list.
	Seen int64 `json:"seen"`
	// Woke is its latest start (unix ms). Claude Code reports a background
	// subagent done when its turn ends, then resumes it if work it started
	// finishes; only a report newer than this ends it at once.
	Woke int64 `json:"woke"`
	// Reported is when Claude Code last reported it done (unix ms), 0 for
	// never. A report that looks older than Woke (a hook that ran late) still
	// ends it at the next task list that leaves it out.
	Reported int64 `json:"reported,omitempty"`
	// Background subagents were launched to run on their own. Their
	// SubagentStop is not their end (Claude Code's completion notification
	// is), and they are dropped after staleAfter without a sign of them.
	Background bool `json:"background,omitempty"`
}

// Monitor is a running Monitor watch.
type Monitor struct {
	TaskID string `json:"task_id,omitempty"`
	// Deadline is when Claude Code kills it (unix ms), or 0 for none known.
	Deadline int64 `json:"deadline,omitempty"`
}

const (
	// defaultMonitorTimeout and maxMonitorTimeout are the Monitor tool's
	// timeout_ms default and cap.
	defaultMonitorTimeout = 5 * time.Minute
	maxMonitorTimeout     = 30 * time.Minute
	// finishedKeep is how long an early stop waits for its start.
	finishedKeep = 10 * time.Minute
	// staleAfter drops a background subagent with no sign of it this long,
	// so a missed completion notification cannot keep it counted forever.
	staleAfter = 30 * time.Minute
)

// Tail reads the complete lines at the end of a transcript; nil when it
// cannot be read.
type Tail func(path string) []byte

// Apply updates s with e, which arrived at now. tail is read at most once.
func Apply(s *State, e Event, now time.Time, tail Tail) {
	if e.Name == SessionEnd {
		s.reset("")
		return
	}

	// A different session in this terminal (a new claude, /clear) starts over.
	if e.SessionID != "" && e.SessionID != s.SessionID {
		s.reset(e.SessionID)
	}

	ms := now.UnixMilli()

	// A subagent can work elsewhere (an isolated worktree): only the main
	// thread says where the session is.
	if e.Cwd != "" && e.AgentID == "" {
		s.Cwd = e.Cwd
	}

	switch e.Name {
	case SessionStart:
		if e.Source == "startup" || e.Source == "clear" {
			s.reset(e.SessionID)
		}

		if e.Source == "resume" && e.ContextTokens != nil && *e.ContextTokens > 0 {
			s.Context, s.HasContext = transcript.Context{Tokens: *e.ContextTokens, Model: e.Model}, true
		}
	case SubagentStart:
		if e.AgentID != "" {
			if _, early := s.Finished[e.AgentID]; early {
				delete(s.Finished, e.AgentID)
			} else {
				s.startSubagent(e.AgentID, false, true, ms)
			}
		}
	case SubagentStop:
		if e.AgentID != "" {
			switch sub, running := s.Subagents[e.AgentID]; {
			case running && sub.Background:
				// A pause, or the end: its notification says which.
				sub.Seen = ms
				s.Subagents[e.AgentID] = sub
			case running:
				delete(s.Subagents, e.AgentID)
			default:
				// Before its start, or one of Claude Code's own helpers,
				// which stop without starting.
				s.Finished = put(s.Finished, e.AgentID, ms)
			}
		}
	case PostToolUse:
		switch e.ToolName {
		case "Monitor":
			s.startMonitor(e, now)
		case "TaskStop":
			if id := stoppedTask(e); id != "" {
				s.endTask(id)
			}
		case "Agent", "Task":
			if id := launchedInBackground(e); id != "" {
				delete(s.Finished, id)
				s.startSubagent(id, true, false, ms)
			}
		}
	}

	if e.TranscriptPath != "" && tail != nil {
		if lines := tail(e.TranscriptPath); lines != nil {
			s.absorb(lines, e)
		}
	}

	if e.BackgroundTasks != nil {
		// A SubagentStop's list still holds the subagent that is stopping:
		// that entry says nothing about whether it is done.
		stopping := ""
		if e.Name == SubagentStop {
			stopping = e.AgentID
		}

		s.reconcile(*e.BackgroundTasks, e.Name == Stop, stopping, ms)
	}

	s.expire(now)
}

func put[V any](m map[string]V, k string, v V) map[string]V {
	if m == nil {
		m = make(map[string]V)
	}

	m[k] = v

	return m
}

// startSubagent records a subagent as running. A known one keeps when it
// started, and once launched in the background stays so: its SubagentStart
// can land before or after the launch result, and again each time it wakes.
// woke is true for a SubagentStart, which a wake is.
func (s *State) startSubagent(id string, background, woke bool, ms int64) {
	sub, known := s.Subagents[id]
	if !known {
		sub.Started, sub.Woke = ms, ms
	}

	if woke {
		sub.Woke = max(sub.Woke, ms)
	}

	sub.Seen = ms
	sub.Background = sub.Background || background
	s.Subagents = put(s.Subagents, id, sub)
}

// launchedInBackground is the agent id an Agent call started in the
// background, or "" for one that ran in the foreground or failed.
func launchedInBackground(e Event) string {
	var resp struct {
		Status  string `json:"status"`
		AgentID string `json:"agentId"`
	}
	if json.Unmarshal(e.ToolResponse, &resp) != nil || resp.Status != "async_launched" {
		return ""
	}

	return resp.AgentID
}

// reset forgets everything but what was published, which the next labels
// are diffed against.
func (s *State) reset(sessionID string) {
	*s = State{SessionID: sessionID, Published: s.Published}
}

// absorb reads the context and ended tasks from the transcript's end. The
// context is the main thread's, so a subagent's events leave it alone.
func (s *State) absorb(lines []byte, e Event) {
	if e.AgentID == "" || e.Name == SubagentStart || e.Name == SubagentStop {
		if ctx, ok := transcript.LatestContext(lines); ok {
			if ctx.Model == "" {
				ctx.Model = s.Context.Model
			}

			s.Context, s.HasContext = ctx, true
		}
	}

	ended := transcript.EndedTasks(lines)
	for key, m := range s.Monitors {
		_, byCall := ended.ToolUseIDs[key]
		_, byTask := ended.TaskIDs[m.TaskID]

		if byCall || (m.TaskID != "" && byTask) {
			delete(s.Monitors, key)
		}
	}

	// A subagent's completion notification names it as the task.
	for id, sub := range s.Subagents {
		at, reported := ended.TaskIDs[id]
		if !reported {
			continue
		}

		// A report with no time cannot be placed, so it counts as current.
		if at.IsZero() || at.UnixMilli() >= sub.Woke {
			delete(s.Subagents, id)
			continue
		}

		sub.Reported = max(sub.Reported, at.UnixMilli())
		s.Subagents[id] = sub
	}
}

// monitorInput is the part of a Monitor call's input that is read.
type monitorInput struct {
	TimeoutMs float64 `json:"timeout_ms"`
}

// monitorStarted is a successful Monitor call's tool_response.
type monitorStarted struct {
	TaskID     string `json:"taskId"`
	TimeoutMs  int64  `json:"timeoutMs"`
	Persistent bool   `json:"persistent"`
}

// startMonitor records a Monitor call that started a watch. A failed call
// answers with an error string, which does not decode, and is not recorded.
func (s *State) startMonitor(e Event, now time.Time) {
	var started monitorStarted
	if e.ToolUseID == "" || json.Unmarshal(e.ToolResponse, &started) != nil || started.TaskID == "" {
		return
	}

	m := Monitor{TaskID: started.TaskID}
	if !started.Persistent {
		m.Deadline = now.Add(monitorTimeout(e.ToolInput, started.TimeoutMs)).UnixMilli()
	}

	s.Monitors = put(s.Monitors, e.ToolUseID, m)
}

// monitorTimeout is the timeout the result states, else the one the call
// asked for, else the default; never above the cap.
func monitorTimeout(input json.RawMessage, statedMs int64) time.Duration {
	timeout := defaultMonitorTimeout

	var in monitorInput
	switch {
	case statedMs > 0:
		timeout = time.Duration(statedMs) * time.Millisecond
	case json.Unmarshal(input, &in) == nil && in.TimeoutMs > 0:
		timeout = time.Duration(in.TimeoutMs) * time.Millisecond
	}

	return min(timeout, maxMonitorTimeout)
}

const stoppedPrefix = "Successfully stopped task"

// stoppedTask is the task a successful TaskStop ended, or "" when it failed.
// Its response is an object with a message, or an error string.
func stoppedTask(e Event) string {
	var resp struct {
		Message string `json:"message"`
		TaskID  string `json:"task_id"`
	}
	if json.Unmarshal(e.ToolResponse, &resp) != nil || !strings.HasPrefix(resp.Message, stoppedPrefix) {
		return ""
	}

	if resp.TaskID != "" {
		return resp.TaskID
	}

	var in struct {
		TaskID  string `json:"task_id"`
		ShellID string `json:"shell_id"`
	}
	if json.Unmarshal(e.ToolInput, &in) != nil {
		return ""
	}

	if in.TaskID != "" {
		return in.TaskID
	}

	return in.ShellID
}

func (s *State) endTask(taskID string) {
	for key, m := range s.Monitors {
		if m.TaskID == taskID {
			delete(s.Monitors, key)
		}
	}
}

// doneStatuses are the background task statuses that mean it is over. Any
// other status, including one Claude Code adds later, counts as running.
var doneStatuses = map[string]bool{
	"completed": true, "complete": true, "done": true, "succeeded": true,
	"failed": true, "error": true, "errored": true,
	"killed": true, "stopped": true, "cancelled": true, "canceled": true,
	"expired": true, "timed_out": true, "timeout": true,
}

// reconcile corrects the counts with Claude Code's own list of in-flight
// work. Monitors are taken from any list as they are. Subagents it lists are
// running; one it leaves out may be a background subagent paused on work of
// its own, so only a Stop's list ends any, and only foreground ones: none of
// those runs once the turn is over.
func (s *State) reconcile(tasks []Task, atStop bool, stopping string, ms int64) {
	monitors := map[string]bool{}
	subagents := map[string]bool{}

	for _, t := range tasks {
		if t.ID == "" || doneStatuses[strings.ToLower(t.Status)] {
			continue
		}

		switch strings.ToLower(t.Type) {
		case "monitor":
			monitors[t.ID] = true
		case "subagent", "workflow":
			if t.ID != stopping {
				subagents[t.ID] = true
			}
		}
	}

	known := map[string]bool{}
	for key, m := range s.Monitors {
		if m.TaskID == "" || !monitors[m.TaskID] {
			delete(s.Monitors, key)
			continue
		}

		known[m.TaskID] = true
	}

	for id := range monitors {
		if !known[id] {
			s.Monitors = put(s.Monitors, "task:"+id, Monitor{TaskID: id})
		}
	}

	for id := range subagents {
		sub, known := s.Subagents[id]
		if !known {
			sub.Started, sub.Woke = ms, ms
		}

		sub.Seen = ms
		// Running past the end of a turn is running in the background.
		sub.Background = sub.Background || atStop
		s.Subagents = put(s.Subagents, id, sub)
	}

	for id, sub := range s.Subagents {
		// Reported done and not listed: the report was its end.
		if sub.Background && sub.Reported > 0 && !subagents[id] {
			delete(s.Subagents, id)
		}
	}

	if !atStop {
		return
	}

	for id, sub := range s.Subagents {
		if !sub.Background && !subagents[id] {
			delete(s.Subagents, id)
		}
	}

	s.Finished = nil
}

// expire drops monitors past their deadline, background subagents with no
// sign of them for staleAfter, and early stops no start came for.
func (s *State) expire(now time.Time) {
	ms := now.UnixMilli()

	for key, m := range s.Monitors {
		if m.Deadline > 0 && m.Deadline <= ms {
			delete(s.Monitors, key)
		}
	}

	for id, sub := range s.Subagents {
		if sub.Background && now.Sub(time.UnixMilli(sub.Seen)) >= staleAfter {
			delete(s.Subagents, id)
		}
	}

	for id, at := range s.Finished {
		if now.Sub(time.UnixMilli(at)) >= finishedKeep {
			delete(s.Finished, id)
		}
	}
}

// The labels published on the terminal, read by the mod.
const (
	LabelContext = "vitals.ctx"    // percent of the window, "42"
	LabelTokens  = "vitals.tokens" // context tokens, "420000"
	LabelWindow  = "vitals.window" // the model's window in tokens, "1000000"
	// LabelCompact is roughly where auto-compaction runs, in tokens, which
	// LabelContext is a percentage of. Absent when compaction is off, and
	// then LabelContext is a percentage of the window.
	LabelCompact = "vitals.compact"
	// LabelFolder is the top of the git checkout the session works in (a
	// worktree's own root), else its folder: where its changes are.
	LabelFolder    = "vitals.folder"
	LabelSubagents = "vitals.subagents" // running subagents, "2"
	// LabelMonitors lists each running monitor's deadline in unix ms, "0"
	// for none, comma-separated: a monitor can end with no hook to say so,
	// so the mod stops counting it at its deadline.
	LabelMonitors = "vitals.monitors"
)

// Labels is what the terminal should carry for s. An absent label is cleared.
func Labels(s State, look Lookup) map[string]string {
	labels := map[string]string{}

	if s.Cwd != "" {
		if folder := look.Root(s.Cwd); folder != "" {
			labels[LabelFolder] = folder
		}
	}

	if s.HasContext && s.Context.Tokens > 0 {
		limit := look.Limit(s.Context.Model)

		full := limit.Window
		if limit.CompactAt > 0 {
			full = limit.CompactAt
			labels[LabelCompact] = strconv.FormatInt(limit.CompactAt, 10)
		}

		labels[LabelContext] = strconv.Itoa(window.Percent(s.Context.Tokens, full))
		labels[LabelTokens] = strconv.FormatInt(s.Context.Tokens, 10)
		labels[LabelWindow] = strconv.FormatInt(limit.Window, 10)
	}

	if n := len(s.Subagents); n > 0 {
		labels[LabelSubagents] = strconv.Itoa(n)
	}

	if len(s.Monitors) > 0 {
		deadlines := make([]int64, 0, len(s.Monitors))
		for _, m := range s.Monitors {
			deadlines = append(deadlines, m.Deadline)
		}

		slices.Sort(deadlines)

		parts := make([]string, len(deadlines))
		for i, d := range deadlines {
			parts[i] = strconv.FormatInt(d, 10)
		}

		labels[LabelMonitors] = strings.Join(parts, ",")
	}

	return labels
}

// Lookup is what Labels asks the outside world.
type Lookup struct {
	// Limit says where a model's context stops (see package compact).
	Limit func(model string) compact.Limit
	// Root is the top of the git checkout a folder is in (see package
	// checkout).
	Root func(dir string) string
}

// Changes is what must be written to move the terminal from published to
// want: changed and new labels with their values, removed ones as "".
func Changes(published, want map[string]string) map[string]string {
	changes := map[string]string{}

	for k, v := range want {
		if published[k] != v {
			changes[k] = v
		}
	}

	for k := range published {
		if _, ok := want[k]; !ok {
			changes[k] = ""
		}
	}

	return changes
}

// Assignments turns changes into sorted "k=v" arguments for `hc label`.
func Assignments(changes map[string]string) []string {
	keys := slices.Sorted(maps.Keys(changes))

	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = k + "=" + changes[k]
	}

	return out
}
