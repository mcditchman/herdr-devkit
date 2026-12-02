package hc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for hc: run with HC_FAKE_OUT set, it
// records its arguments there and exits with HC_FAKE_EXIT.
func TestMain(m *testing.M) {
	if out := os.Getenv("HC_FAKE_OUT"); out != "" {
		os.WriteFile(out, []byte(strings.Join(os.Args[1:], "\n")), 0o600)
		if os.Getenv("HC_FAKE_EXIT") == "1" {
			os.Stderr.WriteString("no such terminal")
			os.Exit(1)
		}
		os.Exit(0)
	}

	os.Exit(m.Run())
}

func self(t *testing.T) string {
	t.Helper()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	return exe
}

func TestLabelPassesAssignments(t *testing.T) {
	out := filepath.Join(t.TempDir(), "args")
	t.Setenv("HC_FAKE_OUT", out)

	if err := Label(self(t), "t7", []string{"vitals.ctx=42", "vitals.subagents="}); err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(out)
	if want := "label\nt7\nvitals.ctx=42\nvitals.subagents="; string(got) != want {
		t.Errorf("args = %q, want %q", got, want)
	}
}

func TestLabelReportsFailure(t *testing.T) {
	t.Setenv("HC_FAKE_OUT", filepath.Join(t.TempDir(), "args"))
	t.Setenv("HC_FAKE_EXIT", "1")

	err := Label(self(t), "t7", []string{"vitals.ctx=42"})
	if err == nil || !strings.Contains(err.Error(), "no such terminal") {
		t.Errorf("err = %v, want hc's output in it", err)
	}
}

func TestLabelWithNothingToWriteRunsNothing(t *testing.T) {
	if err := Label(filepath.Join(t.TempDir(), "missing"), "t7", nil); err != nil {
		t.Errorf("no assignments should not run hc: %v", err)
	}
}
