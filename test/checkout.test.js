import { test } from "node:test";
import assert from "node:assert/strict";
import { repo, checkoutLine } from "../mods/devkit-changes/checkout.js";

// Real `git rev-parse --path-format=absolute --show-toplevel --git-dir --git-common-dir` output.
const mainCheckout = "C:/repos/herdr-devkit\nC:/repos/herdr-devkit/.git\nC:/repos/herdr-devkit/.git\n";
const worktree = "C:/repos/Listing/.claude/worktrees/110397\nC:/repos/Listing/.git/worktrees/110397\nC:/repos/Listing/.git\n";

test("a main checkout is not a worktree", () => {
  assert.deepEqual(repo(mainCheckout), { root: "C:/repos/herdr-devkit", worktree: null });
});

test("a linked worktree is named by its folder", () => {
  assert.deepEqual(repo(worktree), { root: "C:/repos/Listing/.claude/worktrees/110397", worktree: "110397" });
});

test("Windows line endings and backslashes read the same", () => {
  assert.deepEqual(repo(worktree.replace(/\n/g, "\r\n").replace(/\//g, "\\")), repo(worktree));
});

test("no output, no repo", () => {
  assert.equal(repo(""), null);
  assert.equal(repo("\n"), null);
});

test("a root alone is a plain checkout", () => {
  assert.deepEqual(repo("/r\n"), { root: "/r", worktree: null });
});

test("checkoutLine", () => {
  assert.equal(checkoutLine({ branch: "main" }), "main");
  assert.equal(checkoutLine({ branch: "fix-login", worktree: "110397" }), "fix-login · worktree 110397");
  assert.equal(checkoutLine({ branch: "110397", worktree: "110397" }), "110397 · worktree");
  assert.equal(checkoutLine({ branch: "", sha: "1a2b3c4" }), "detached at 1a2b3c4");
  assert.equal(checkoutLine({ sha: "1a2b3c4", worktree: "w1" }), "detached at 1a2b3c4 · worktree w1");
  assert.equal(checkoutLine({ worktree: "w1" }), "worktree w1");
  assert.equal(checkoutLine({}), null);
});
