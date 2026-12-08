// Turns the Changes panel's flat list of changed files into the rows of a
// folder tree. No host calls here, so it runs under Node's test runner too.
//
// A file is { path, status, add, del, ... } with "/"-separated paths, as git
// reports them. Folders come before files, each sorted by name. A folder whose
// only content is one folder is merged with it ("internal/vitals"), as editors
// do, so deep paths don't waste a row per level.

const byName = (a, b) => {
  const x = a.name.toLowerCase(), y = b.name.toLowerCase();
  return x < y ? -1 : x > y ? 1 : a.name < b.name ? -1 : a.name > b.name ? 1 : 0;
};

// The folder tree of files: { name, path, dirs: Map, files: [] } nodes.
export function buildTree(files) {
  const root = { name: "", path: "", dirs: new Map(), files: [] };
  for (const file of files) {
    const parts = file.path.split("/").filter(Boolean);
    const name = parts.pop();
    if (name === undefined) continue;
    let node = root;
    for (const part of parts) {
      let next = node.dirs.get(part);
      if (!next) {
        next = { name: part, path: node.path ? `${node.path}/${part}` : part, dirs: new Map(), files: [] };
        node.dirs.set(part, next);
      }
      node = next;
    }
    node.files.push({ name, file });
  }
  return root;
}

// Merges a folder with its only subfolder while it holds no files.
function compact(node) {
  let name = node.name;
  while (node.files.length === 0 && node.dirs.size === 1) {
    const [only] = node.dirs.values();
    name = `${name}/${only.name}`;
    node = only;
  }
  return { name, node };
}

// Totals for a folder: how many files under it, and their added/deleted lines.
function totals(node) {
  let count = node.files.length;
  let add = node.files.reduce((n, f) => n + (f.file.add || 0), 0);
  let del = node.files.reduce((n, f) => n + (f.file.del || 0), 0);
  for (const dir of node.dirs.values()) {
    const t = totals(dir);
    count += t.count; add += t.add; del += t.del;
  }
  return { count, add, del };
}

// The rows to draw, top to bottom. collapsed holds the paths of closed
// folders (a merged folder goes by its deepest path). Rows:
//   { kind: "dir", path, name, depth, open, count, add, del }
//   { kind: "file", path, name, depth, file }
export function treeRows(files, collapsed = new Set()) {
  const rows = [];
  const walk = (node, depth) => {
    const dirs = [...node.dirs.values()].map(compact).sort((a, b) => byName(a, b));
    for (const { name, node: dir } of dirs) {
      const open = !collapsed.has(dir.path);
      rows.push({ kind: "dir", path: dir.path, name, depth, open, ...totals(dir) });
      if (open) walk(dir, depth + 1);
    }
    for (const { name, file } of [...node.files].sort(byName)) {
      rows.push({ kind: "file", path: file.path, name, depth, file });
    }
  };
  walk(buildTree(files), 0);
  return rows;
}

