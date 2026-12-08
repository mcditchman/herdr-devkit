// Package hook handles one Claude Code hook invocation: apply the event to
// the terminal's state, then write the labels that changed.
package hook

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/mcditchman/herdr-devkit/internal/compact"
	"github.com/mcditchman/herdr-devkit/internal/store"
	"github.com/mcditchman/herdr-devkit/internal/transcript"
	"github.com/mcditchman/herdr-devkit/internal/vitals"
)

// Deps is what a hook run touches outside itself.
type Deps struct {
	Store store.Store
	// Label writes "key=value" assignments to a terminal's labels.
	Label func(terminal string, assignments []string) error
	Now   func() time.Time
	Tail  vitals.Tail
	// Limit says where a model's context stops, given the folder Claude Code
	// works in (its project settings).
	Limit func(model, cwd string) compact.Limit
	// Root is the top of the git checkout a folder is in.
	Root func(dir string) string
	// Trace, when set, sees each event and the state it left.
	Trace func(e vitals.Event, s vitals.State)
}

// ReadTail is the real transcript reader for Deps.Tail.
func ReadTail(path string) []byte {
	lines, err := transcript.ReadTail(path, transcript.TailBytes)
	if err != nil {
		return nil
	}

	return lines
}

// Run applies the hook input to terminal. The state is saved even when the
// labels fail to write, so the event is not lost; they are recorded as
// published only once written, so the next event retries them.
func Run(input []byte, terminal string, d Deps) error {
	event, err := vitals.ParseEvent(input)
	if err != nil {
		return err
	}

	if event.Name == vitals.SessionStart {
		d.Store.Prune()
	}

	var labelErr error

	err = d.Store.Update(terminal, func(s *vitals.State) error {
		vitals.Apply(s, event, d.Now(), d.Tail)

		if d.Trace != nil {
			d.Trace(event, *s)
		}

		want := vitals.Labels(*s, vitals.Lookup{
			Limit: func(model string) compact.Limit { return d.Limit(model, s.Cwd) },
			Root:  d.Root,
		})

		changes := vitals.Changes(s.Published, want)
		if len(changes) == 0 {
			return nil
		}

		if labelErr = d.Label(terminal, vitals.Assignments(changes)); labelErr == nil {
			s.Published = maps.Clone(want)
		}

		return nil
	})
	if err != nil {
		return err
	}

	return labelErr
}

// Capture appends the raw input to dir/<event>.jsonl, to see what Claude Code
// sends. Best effort: a failure here never stops the hook.
func Capture(dir string, input []byte) {
	event, err := vitals.ParseEvent(input)
	name := event.Name
	if err != nil || name == "" {
		name = "unknown"
	}

	if os.MkdirAll(dir, 0o700) != nil {
		return
	}

	file, err := os.OpenFile(filepath.Join(dir, name+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()

	// One event per line, whatever the input's formatting.
	var line bytes.Buffer
	if json.Compact(&line, input) != nil {
		line.Reset()
		line.Write(bytes.ReplaceAll(input, []byte("\n"), []byte(" ")))
	}

	line.WriteByte('\n')
	file.Write(line.Bytes())
}

// Trace appends one line per event to dir/trace.log: when, which terminal,
// the event, and the subagents and monitors it left. For debugging.
func Trace(dir, terminal string, e vitals.Event, s vitals.State) {
	file, err := os.OpenFile(filepath.Join(dir, "trace.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()

	subagents, _ := json.Marshal(s.Subagents)
	monitors, _ := json.Marshal(s.Monitors)
	fmt.Fprintf(file, "%s %s %-16s %-18s %-10s subagents=%s monitors=%s\n",
		time.Now().Format("15:04:05.000"), terminal, e.Name, e.AgentID, e.ToolName, subagents, monitors)
}
