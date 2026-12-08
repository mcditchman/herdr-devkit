package checkout

import (
	"os"
	"path/filepath"
	"testing"
)

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()

	dir := filepath.Join(parts...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	return dir
}

func TestRoot(t *testing.T) {
	base := t.TempDir()

	repo := mkdir(t, base, "repo")
	mkdir(t, repo, ".git")
	deep := mkdir(t, repo, "src", "pkg")

	// A worktree inside the repository: its .git is a file.
	worktree := mkdir(t, repo, ".claude", "worktrees", "110397")
	os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: ../../../.git/worktrees/110397\n"), 0o644)
	inWorktree := mkdir(t, worktree, "Sources", "Tests")

	plain := mkdir(t, base, "plain", "sub")

	cases := []struct {
		name, dir, want string
	}{
		{"the repository's own folder", repo, repo},
		{"a folder deep in the repository", deep, repo},
		{"a worktree is its own checkout", worktree, worktree},
		{"a folder deep in a worktree", inWorktree, worktree},
		{"outside any checkout, the folder itself", plain, plain},
		{"a trailing separator", deep + string(filepath.Separator), repo},
		{"empty", "", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Root(c.dir); got != c.want {
				t.Errorf("Root(%q) = %q, want %q", c.dir, got, c.want)
			}
		})
	}
}

func TestRootOfAMissingFolderIsTheFolder(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone", "away")
	if got := Root(missing); got != missing {
		t.Errorf("Root(%q) = %q, want it back", missing, got)
	}
}
