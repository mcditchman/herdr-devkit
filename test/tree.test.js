import { test } from "node:test";
import assert from "node:assert/strict";
import { treeRows } from "../mods/devkit-changes/tree.js";

const f = (path, add = 0, del = 0, status = "M") => ({ path, status, add, del });

// What each row says, compactly: "  dir internal/vitals/ (2 +5 -1)" or "    file vitals.go".
const show = (rows) => rows.map((r) => "  ".repeat(r.depth) + (r.kind === "dir"
  ? `${r.open ? "v" : ">"} ${r.name}/ (${r.count} +${r.add} -${r.del})`
  : r.name));

test("files at the root are listed by name", () => {
  assert.deepEqual(show(treeRows([f("b.go"), f("A.md"), f("a.go")])), ["a.go", "A.md", "b.go"]);
});

test("folders come before files, each sorted by name", () => {
  const rows = treeRows([f("z.go"), f("lib/x.go"), f("cmd/main.go"), f("a.go")]);
  assert.deepEqual(show(rows), [
    "v cmd/ (1 +0 -0)",
    "  main.go",
    "v lib/ (1 +0 -0)",
    "  x.go",
    "a.go",
    "z.go",
  ]);
});

test("a folder holding only one folder is merged with it", () => {
  const rows = treeRows([f("internal/vitals/vitals.go", 5, 1), f("internal/vitals/event.go", 2)]);
  assert.deepEqual(show(rows), [
    "v internal/vitals/ (2 +7 -1)",
    "  event.go",
    "  vitals.go",
  ]);
  assert.equal(rows[0].path, "internal/vitals");
});

test("merging stops at a folder that also holds files", () => {
  const rows = treeRows([f("internal/app/app.go"), f("internal/doc.go"), f("internal/vitals/v.go")]);
  assert.deepEqual(show(rows), [
    "v internal/ (3 +0 -0)",
    "  v app/ (1 +0 -0)",
    "    app.go",
    "  v vitals/ (1 +0 -0)",
    "    v.go",
    "  doc.go",
  ]);
});

test("folders total their files' counts and lines, all the way down", () => {
  const rows = treeRows([f("src/a.go", 3, 1), f("src/deep/b.go", 10, 0), f("src/deep/c.go", 0, 4)]);
  assert.deepEqual(rows.filter((r) => r.kind === "dir").map((r) => [r.path, r.count, r.add, r.del]), [
    ["src", 3, 13, 5],
    ["src/deep", 2, 10, 4],
  ]);
});

test("a collapsed folder hides what is under it", () => {
  const files = [f("src/a.go"), f("src/deep/b.go"), f("top.go")];
  assert.deepEqual(show(treeRows(files, new Set(["src"]))), ["> src/ (2 +0 -0)", "top.go"]);
  assert.deepEqual(show(treeRows(files, new Set(["src/deep"]))), [
    "v src/ (2 +0 -0)",
    "  > deep/ (1 +0 -0)",
    "  a.go",
    "top.go",
  ]);
});

test("a merged folder collapses by its deepest path", () => {
  const files = [f("a/b/c/file.go")];
  assert.deepEqual(show(treeRows(files, new Set(["a/b/c"]))), ["> a/b/c/ (1 +0 -0)"]);
  assert.deepEqual(show(treeRows(files, new Set(["a"]))), ["v a/b/c/ (1 +0 -0)", "  file.go"]);
});

test("file rows carry their file", () => {
  const file = f("src/a.go", 1, 2, "A");
  const row = treeRows([file]).find((r) => r.kind === "file");
  assert.equal(row.file, file);
  assert.equal(row.path, "src/a.go");
});

test("missing line counts count as zero, and empty paths are skipped", () => {
  const rows = treeRows([{ path: "src/a.bin", status: "M" }, { path: "", status: "M" }]);
  assert.deepEqual(show(rows), ["v src/ (1 +0 -0)", "  a.bin"]);
});

test("no files, no rows", () => {
  assert.deepEqual(treeRows([]), []);
});
