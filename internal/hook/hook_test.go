package hook

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mcditchman/herdr-devkit/internal/compact"
	"github.com/mcditchman/herdr-devkit/internal/store"
)

const session = "11111111-2222-3333-4444-555555555555"

// fake records label writes and can be told to fail.
type fake struct {
	writes [][]string
	fail   error
}

func (f *fake) label(terminal string, assignments []string) error {
	if terminal != "t1" {
		return errors.New("wrong terminal " + terminal)
	}

	if f.fail != nil {
		return f.fail
	}

	f.writes = append(f.writes, assignments)

	return nil
}

func deps(t *testing.T, f *fake, tail string) Deps {
	t.Helper()

	return Deps{
		Store: store.Store{Dir: t.TempDir()},
		Label: f.label,
		Now:   func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) },
		Tail:  func(string) []byte { return []byte(tail) },
		Limit: func(string, string) compact.Limit { return compact.Limit{Window: 1_000_000} },
		Root:  func(dir string) string { return dir },
	}
}

func input(name, extra string) []byte {
	return []byte(`{"hook_event_name":"` + name + `","session_id":"` + session + `","transcript_path":"/x.jsonl"` + extra + `}`)
}

const usage = `{"type":"assistant","message":{"model":"claude-opus-5-5","usage":{"input_tokens":250000}}}` + "\n"

func TestRunWritesChangedLabels(t *testing.T) {
	f := &fake{}
	d := deps(t, f, usage)

	if err := Run(input("Stop", ""), "t1", d); err != nil {
		t.Fatal(err)
	}

	want := []string{"vitals.ctx=25", "vitals.tokens=250000", "vitals.window=1000000"}
	if len(f.writes) != 1 || !slices.Equal(f.writes[0], want) {
		t.Fatalf("writes = %v, want [%v]", f.writes, want)
	}

	// The same reading again changes nothing, so nothing is written.
	if err := Run(input("PostToolBatch", ""), "t1", d); err != nil {
		t.Fatal(err)
	}

	if len(f.writes) != 1 {
		t.Errorf("writes = %v, want no second write", f.writes)
	}

	// A subagent starting writes only its label.
	if err := Run(input("SubagentStart", `,"agent_id":"a1"`), "t1", d); err != nil {
		t.Fatal(err)
	}

	if got := f.writes[len(f.writes)-1]; !slices.Equal(got, []string{"vitals.subagents=1"}) {
		t.Errorf("last write = %v, want [vitals.subagents=1]", got)
	}
}

func TestRunClearsLabelsOnSessionEnd(t *testing.T) {
	f := &fake{}
	d := deps(t, f, usage)

	Run(input("Stop", ""), "t1", d)
	Run(input("SessionEnd", ""), "t1", d)

	want := []string{"vitals.ctx=", "vitals.tokens=", "vitals.window="}
	if got := f.writes[len(f.writes)-1]; !slices.Equal(got, want) {
		t.Errorf("last write = %v, want %v", got, want)
	}
}

func TestFailedWriteKeepsTheEventAndRetries(t *testing.T) {
	f := &fake{fail: errors.New("hc down")}
	d := deps(t, f, "")

	if err := Run(input("SubagentStart", `,"agent_id":"a1"`), "t1", d); err == nil {
		t.Fatal("a failed write should be reported")
	}

	// hc is back: the next event writes what the failed one could not.
	f.fail = nil
	if err := Run(input("UserPromptSubmit", ""), "t1", d); err != nil {
		t.Fatal(err)
	}

	if len(f.writes) != 1 || !slices.Equal(f.writes[0], []string{"vitals.subagents=1"}) {
		t.Errorf("writes = %v, want the subagent label retried", f.writes)
	}
}

func TestRunRejectsBadInput(t *testing.T) {
	f := &fake{}
	if err := Run([]byte("not json"), "t1", deps(t, f, "")); err == nil {
		t.Error("bad input should fail")
	}

	if len(f.writes) != 0 {
		t.Error("bad input should write nothing")
	}
}

func TestCapture(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "capture")

	Capture(dir, []byte("{\n  \"hook_event_name\": \"Stop\",\n  \"x\": 1\n}"))
	Capture(dir, []byte(`{"hook_event_name":"Stop","x":2}`))
	Capture(dir, []byte(`garbage`))

	stop, err := os.ReadFile(filepath.Join(dir, "Stop.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(string(stop)), "\n")
	if len(lines) != 2 || lines[0] != `{"hook_event_name":"Stop","x":1}` {
		t.Errorf("Stop.jsonl = %q, want two compact lines", stop)
	}

	if _, err := os.Stat(filepath.Join(dir, "unknown.jsonl")); err != nil {
		t.Errorf("unparseable input should land in unknown.jsonl: %v", err)
	}
}

func TestReadTailOfMissingFile(t *testing.T) {
	if got := ReadTail(filepath.Join(t.TempDir(), "none.jsonl")); got != nil {
		t.Errorf("ReadTail = %q, want nil", got)
	}
}

func TestRunAsksForTheLimitInClaudesFolder(t *testing.T) {
	f := &fake{}
	d := deps(t, f, usage)

	var model, cwd string
	d.Limit = func(m, c string) compact.Limit {
		model, cwd = m, c
		return compact.Limit{Window: 1_000_000, CompactAt: 500_000}
	}

	if err := Run(input("Stop", `,"cwd":"/repo"`), "t1", d); err != nil {
		t.Fatal(err)
	}

	if model != "claude-opus-5-5" || cwd != "/repo" {
		t.Errorf("Limit(%q, %q), want claude-opus-5-5 in /repo", model, cwd)
	}

	want := []string{"vitals.compact=500000", "vitals.ctx=50", "vitals.folder=/repo", "vitals.tokens=250000", "vitals.window=1000000"}
	if !slices.Equal(f.writes[0], want) {
		t.Errorf("writes = %v, want %v", f.writes[0], want)
	}
}
