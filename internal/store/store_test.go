package store

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mcditchman/herdr-app-vitals/internal/vitals"
)

func TestUpdateRoundTrips(t *testing.T) {
	s := Store{Dir: t.TempDir()}

	err := s.Update("t7", func(st *vitals.State) error {
		st.SessionID = "abc"
		st.Subagents = map[string]vitals.Subagent{"a1": {Started: 5}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = s.Update("t7", func(st *vitals.State) error {
		if st.SessionID != "abc" || st.Subagents["a1"].Started != 5 {
			t.Errorf("loaded %+v, want what was saved", st)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTerminalsHaveSeparateFiles(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	s.Update("t1", func(st *vitals.State) error { st.SessionID = "one"; return nil })
	s.Update("vps/t1", func(st *vitals.State) error { st.SessionID = "remote"; return nil })

	s.Update("t1", func(st *vitals.State) error {
		if st.SessionID != "one" {
			t.Errorf("t1 = %q, want one", st.SessionID)
		}
		return nil
	})

	if _, err := os.Stat(filepath.Join(s.Dir, "vps_t1.json")); err != nil {
		t.Errorf("a remote address should become a safe file name: %v", err)
	}
}

func TestFailedUpdateSavesNothing(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	boom := errors.New("boom")

	err := s.Update("t1", func(st *vitals.State) error { st.SessionID = "x"; return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}

	s.Update("t1", func(st *vitals.State) error {
		if st.SessionID != "" {
			t.Error("a failed update should not be saved")
		}
		return nil
	})
}

func TestCorruptFileStartsFresh(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	os.WriteFile(filepath.Join(s.Dir, "t1.json"), []byte("{not json"), 0o600)

	err := s.Update("t1", func(st *vitals.State) error {
		if st.SessionID != "" {
			t.Errorf("state = %+v, want fresh", st)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestParallelUpdatesAreSerialized(t *testing.T) {
	s := Store{Dir: t.TempDir()}

	const n = 20
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.Update("t1", func(st *vitals.State) error {
				if st.Subagents == nil {
					st.Subagents = map[string]vitals.Subagent{}
				}
				st.Subagents[string(rune('a'+i))] = vitals.Subagent{Started: int64(i)}
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	s.Update("t1", func(st *vitals.State) error {
		if len(st.Subagents) != n {
			t.Errorf("subagents = %d, want %d: an update was lost", len(st.Subagents), n)
		}
		return nil
	})
}

func TestStaleLockIsBroken(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	lock := filepath.Join(s.Dir, "t1.lock")
	os.WriteFile(lock, nil, 0o600)
	old := time.Now().Add(-time.Minute)
	os.Chtimes(lock, old, old)

	if err := s.Update("t1", func(*vitals.State) error { return nil }); err != nil {
		t.Fatalf("a stale lock should be broken: %v", err)
	}

	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Error("the lock should be released after the update")
	}
}

func TestHeldLockTimesOut(t *testing.T) {
	now := time.Now()
	clock := now
	s := Store{Dir: t.TempDir(), Now: func() time.Time { clock = clock.Add(time.Second); return clock }}
	lock := filepath.Join(s.Dir, "t1.lock")
	os.WriteFile(lock, nil, 0o600)
	// Fresh as far as the fake clock goes: modified "in the future".
	future := now.Add(time.Hour)
	os.Chtimes(lock, future, future)

	if err := s.Update("t1", func(*vitals.State) error { return nil }); err == nil {
		t.Error("a held lock should time out")
	}
}

func TestNoTerminal(t *testing.T) {
	if err := (Store{Dir: t.TempDir()}).Update("", func(*vitals.State) error { return nil }); err == nil {
		t.Error("an empty terminal should be refused")
	}
}

func TestPrune(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	oldFile := filepath.Join(s.Dir, "t1.json")
	newFile := filepath.Join(s.Dir, "t2.json")
	os.WriteFile(oldFile, []byte("{}"), 0o600)
	os.WriteFile(newFile, []byte("{}"), 0o600)
	old := time.Now().Add(-8 * 24 * time.Hour)
	os.Chtimes(oldFile, old, old)

	s.Prune()

	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Error("a week-old state file should be pruned")
	}

	if _, err := os.Stat(newFile); err != nil {
		t.Error("a recent state file should be kept")
	}
}
