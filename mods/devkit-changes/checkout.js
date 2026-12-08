// What the Changes panel's header says about the checkout: its branch, and
// whether it is a linked worktree. No host calls here, so it runs under Node's
// test runner too.

// The command repo() reads: one path per line, absolute.
export const REPO_ARGS = ["rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir"];

const clean = (p) => p.trim().replace(/\\/g, "/").replace(/\/+$/, "");
const baseName = (p) => p.split("/").pop();

// Reads REPO_ARGS output: { root, worktree }, worktree being a linked
// worktree's folder name (its git dir is not the shared one), else null.
// null when there is no root.
export function repo(stdout) {
  const [root = "", gitDir = "", commonDir = ""] = stdout.split(/\r?\n/).map(clean);
  if (!root) return null;
  const linked = gitDir !== "" && commonDir !== "" && gitDir !== commonDir;
  return { root, worktree: linked ? baseName(root) : null };
}

// The header's line: "main", "fix-login · worktree 110397", "110397 · worktree"
// when the worktree is named after its branch, "detached at 1a2b3c4". null
// when nothing is known.
export function checkoutLine({ branch, sha, worktree }) {
  const head = branch || (sha ? `detached at ${sha}` : null);
  if (!head) return worktree ? `worktree ${worktree}` : null;
  if (!worktree) return head;
  return worktree === branch ? `${head} · worktree` : `${head} · worktree ${worktree}`;
}
