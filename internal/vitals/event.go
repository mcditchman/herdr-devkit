package vitals

import "encoding/json"

// Event is the part of a Claude Code hook's stdin this package reads. One
// type covers every event; fields an event does not carry stay zero.
type Event struct {
	Name           string `json:"hook_event_name"`
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	// Cwd is where Claude Code is working: its project settings live there.
	Cwd string `json:"cwd"`
	// AgentID is set when the hook fires inside a subagent, and on
	// SubagentStart/SubagentStop, where it names the subagent.
	AgentID string `json:"agent_id"`

	// SessionStart.
	Source string `json:"source"`
	Model  string `json:"model"`
	// ContextTokens is what a resumed session holds (SessionStart, resume).
	ContextTokens *int64 `json:"context_tokens"`

	// PostToolUse.
	ToolName     string          `json:"tool_name"`
	ToolInput    json.RawMessage `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
	ToolUseID    string          `json:"tool_use_id"`

	// BackgroundTasks is the session's in-flight work (Stop, SubagentStop).
	// Nil when the hook did not carry it, empty when nothing is in flight.
	BackgroundTasks *[]Task `json:"background_tasks"`
}

// Task is one entry of a Stop hook's background_tasks.
type Task struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Status string `json:"status"`
}

// The hook events this package acts on.
const (
	SessionStart     = "SessionStart"
	SessionEnd       = "SessionEnd"
	UserPromptSubmit = "UserPromptSubmit"
	PostToolUse      = "PostToolUse"
	PostToolBatch    = "PostToolBatch"
	PostCompact      = "PostCompact"
	SubagentStart    = "SubagentStart"
	SubagentStop     = "SubagentStop"
	Stop             = "Stop"
)

// ParseEvent decodes a hook's stdin.
func ParseEvent(data []byte) (Event, error) {
	var e Event
	err := json.Unmarshal(data, &e)

	return e, err
}
