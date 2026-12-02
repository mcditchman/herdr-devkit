// Package store keeps each terminal's vitals.State in a file between hook
// invocations. Hooks for one terminal run in parallel (async hooks, parallel
// tool calls), so every read-modify-write holds a lock file.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/mcditchman/herdr-app-vitals/internal/vitals"
)

const (
	// lockWait is how long an update waits for another to finish.
	lockWait = 5 * time.Second
	// lockStale is when a lock is taken to be left by a killed process.
	lockStale = 30 * time.Second
	lockPoll  = 10 * time.Millisecond
	// keep is how long an untouched state file is kept.
	keep = 7 * 24 * time.Hour
)

// Store is a directory of state files, one per terminal.
type Store struct {
	Dir string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}

	return time.Now()
}

var unsafe = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// fileName turns a terminal address ("t7", "vps/t7") into a file name.
func fileName(terminal string) string {
	return unsafe.ReplaceAllString(terminal, "_")
}

// Update loads terminal's state, passes it to fn, and saves it unless fn
// fails, all under the terminal's lock.
func (s Store) Update(terminal string, fn func(*vitals.State) error) error {
	if terminal == "" {
		return errors.New("no terminal")
	}

	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}

	base := filepath.Join(s.Dir, fileName(terminal))

	unlock, err := s.lock(base + ".lock")
	if err != nil {
		return err
	}
	defer unlock()

	state, err := load(base + ".json")
	if err != nil {
		return err
	}

	if err := fn(&state); err != nil {
		return err
	}

	return save(base+".json", state)
}

// lock takes the lock file at path, waiting for a holder to let go and
// breaking a lock left behind by a process that died holding it.
func (s Store) lock(path string) (func(), error) {
	deadline := s.now().Add(lockWait)

	for {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			file.Close()
			return func() { os.Remove(path) }, nil
		}

		// Windows answers "access denied", not "exists", while the holder's
		// delete of the lock is still in progress: that is held too.
		if !errors.Is(err, fs.ErrExist) && !errors.Is(err, fs.ErrPermission) {
			return nil, err
		}

		if info, statErr := os.Stat(path); statErr == nil && s.now().Sub(info.ModTime()) > lockStale {
			os.Remove(path)
			continue
		}

		if s.now().After(deadline) {
			return nil, fmt.Errorf("lock %s: still held after %s: %w", path, lockWait, err)
		}

		time.Sleep(lockPoll)
	}
}

// load reads a state file; a missing or unreadable one is a fresh state, so
// a corrupt file heals on the next save.
func load(path string) (vitals.State, error) {
	var state vitals.State

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}

	if err != nil {
		return state, err
	}

	if json.Unmarshal(data, &state) != nil {
		return vitals.State{}, nil
	}

	return state, nil
}

// save writes atomically, so a reader never sees half a file.
func save(path string, state vitals.State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}

	return os.Rename(tmp, path)
}

// Prune removes state files untouched for a week: their terminals are gone.
func (s Store) Prune() {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || entry.IsDir() || s.now().Sub(info.ModTime()) < keep {
			continue
		}

		os.Remove(filepath.Join(s.Dir, entry.Name()))
	}
}
