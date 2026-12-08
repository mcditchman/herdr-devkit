import { test } from "node:test";
import assert from "node:assert/strict";
import { changesFolder } from "../mods/devkit-changes/folder.js";

const worktree = "C:\\repos\\Listing\\.claude\\worktrees\\110397";

test("Claude's checkout wins over where its terminal is", () => {
  assert.equal(changesFolder({
    labels: { "vitals.folder": worktree, "herdr.space": "sp1" },
    paneCwd: "C:\\repos\\Listing",
    focusedCwd: "C:\\repos\\Listing",
    spaceFolder: "C:\\repos",
  }), worktree);
});

test("without the label, the shipped order: pane, focused terminal, space", () => {
  assert.equal(changesFolder({ labels: {}, paneCwd: "/p", focusedCwd: "/f", spaceFolder: "/s" }), "/p");
  assert.equal(changesFolder({ labels: undefined, paneCwd: null, focusedCwd: "/f", spaceFolder: "/s" }), "/f");
  assert.equal(changesFolder({ paneCwd: "", focusedCwd: undefined, spaceFolder: "/s" }), "/s");
});

test("an empty or odd label is ignored", () => {
  assert.equal(changesFolder({ labels: { "vitals.folder": "" }, paneCwd: "/p" }), "/p");
  assert.equal(changesFolder({ labels: { "vitals.folder": 42 }, paneCwd: "/p" }), "/p");
});

test("nothing known, no folder", () => {
  assert.equal(changesFolder({}), undefined);
});
