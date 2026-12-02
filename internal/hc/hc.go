// Package hc runs herdr-core's command line.
package hc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const timeout = 5 * time.Second

// Find locates the hc binary: on PATH, else where herdr-core's installers put
// it. A hook inherits the terminal's environment, which normally has it on
// PATH; the fallbacks cover a PATH changed after the core started.
func Find() (string, error) {
	if path, err := exec.LookPath("hc"); err == nil {
		return path, nil
	}

	for _, candidate := range candidates() {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}

	return "", errors.New("hc not found on PATH or in herdr-core's install folders")
}

func candidates() []string {
	home, _ := os.UserHomeDir()

	if runtime.GOOS == "windows" {
		local := os.Getenv("LOCALAPPDATA")
		return []string{
			filepath.Join(local, "Programs", "herdr-core", "hc.exe"),
			filepath.Join(local, "Programs", "herdr-core", "herdr-core.exe"),
		}
	}

	return []string{
		filepath.Join(home, ".local", "bin", "hc"),
		"/opt/homebrew/bin/hc",
		"/usr/local/bin/hc",
	}
}

// Label sets labels on terminal: each assignment is "key=value", and an empty
// value removes the label.
func Label(bin, terminal string, assignments []string) error {
	if len(assignments) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	args := append([]string{"label", terminal}, assignments...)

	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("hc label %s: %w: %s", terminal, err, strings.TrimSpace(string(out)))
	}

	return nil
}
