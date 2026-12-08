// Package checkout finds the git checkout a folder is in, from the files on
// disk alone: no git process, since a hook runs on every tool batch.
package checkout

import (
	"os"
	"path/filepath"
)

// Root is the top folder of the git checkout dir is in: the nearest folder,
// from dir up, holding a .git directory (a repository) or .git file (a
// worktree or submodule, which is a checkout of its own). It is dir itself
// when no folder above it is a checkout, and "" for an empty dir.
func Root(dir string) string {
	if dir == "" {
		return ""
	}

	dir = filepath.Clean(dir)

	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}

		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}

		d = parent
	}
}
