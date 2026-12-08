# herdr-devkit

Herdr's own window (the shipped `main` layout) with an agents sidebar built for Claude Code and a Changes panel that
shows a folder tree. Each agent is a two-line card, its name row and then its vitals: a bar and percentage for how
close its context is to auto-compacting, and counts of the subagents and Monitor watches it has running. The numbers
come from Claude Code hooks, not from polling.

## What you see

Everything in Herdr's `main` layout as shipped (spaces, tabs, panes, Files panel, status bar), except the Changes
panel's file list (below) and the agents list (grouped or priority, pins, folding and sub-agent trees all still work). In it, each agent is a card,
`px(8)`, rounded 8, taking the `selected` background when focused and `hover` on hover:

- a 26px name line, as the shipped row draws it (program icon, name, elapsed time or pin, status mark);
- for agents whose terminal carries vitals labels, a 16px line under it, indented 25px to line up with the name, 11px
  text in `muted`, and 6px more padding below:
  - a 56×5px bar (rounded 3) on `input`, filled to the context percentage in `accent` (below 60%), `ansi3` (60–79%) or
    `blocked` (80% and up), then the percentage, colored the same from 60% up. Tooltip:
    "184k of ~367k before compacting (50%) · 1M window", or "420k of 1M tokens (42%)" when compaction is off;
  - a two-squares icon and the number of running subagents, when any. Tooltip: "2 subagents running";
  - an eye icon and the number of running monitors, when any. Tooltip: "1 monitor running".

An agent without vitals (another program, or a Claude session started before the hooks) keeps the shipped 30px row.
The narrow rail shows no vitals.

The Changes panel's header keeps the shipped title row (26px) and adds an 18px line under it, 11.5px `muted` text: a
12px branch icon (`accent` in a linked worktree, else `dim`) and the branch, or `detached at <sha>`, followed for a
linked worktree by `· worktree <folder>` (`· worktree` alone when the folder is named like the branch). Its tooltip is
the checkout's full path.

In the Changes panel, the changed files are a tree of 28px rows, each level indented 14px. A folder row: an 11px
chevron in `dim`, a 13px folder icon and the folder's name in `muted`, then its files' combined `+N` / `−N` in faded
`ansi2` / `ansi1`, and, when closed, how many files it holds. Folders come before files, each sorted by name, and a
folder whose only content is one folder shares its row (`mods/devkit-changes`). A file row is the shipped row (status
letter, name, `+N −N`) without its folder path, which is its tooltip instead. For a Claude Code agent, the panel shows
the checkout in its terminal's `vitals.folder` label (a worktree Claude moved into) instead of the pane's folder.

## How it behaves

- Clicking anywhere on a card focuses the agent's pane; hover and focus cover both lines.
- Clicking a folder in the Changes panel opens or closes it; clicking a file shows its diff, as shipped.
- A monitor stops counting at its deadline even if no hook fires: the mod rerenders every 30 seconds.
- Agent statuses (working, blocked, done, idle) look exactly as in the shipped mod.

## Built from

- Layout: `layouts/herdr-devkit.json`, Herdr's `main` (0.1.18) with the `agents` block showing `devkit-agents` and the
  `changes` block showing `devkit-changes`.
- Mod `devkit-agents`: Herdr's `agents` mod (0.1.18) copied, its sort popup opening `devkit-agents`, each agent row
  made a card (`v_flex`) holding the name line and `vitalsLine()`, plus a `labelsOf` map from `terminals()[i].labels`.
  `vitals.js` holds the pure label reading.
- Labels, written by `herdr-devkit hook` with `hc label <terminal> k=v`:
  `vitals.ctx` (0–100, a share of `vitals.compact`, else of `vitals.window`), `vitals.tokens`, `vitals.window`,
  `vitals.compact` (tokens where auto-compaction runs; absent when it is off), `vitals.subagents` (count),
  `vitals.monitors` (comma-separated deadlines in unix ms, `0` for none), `vitals.folder` (the top of the git checkout
  the session works in).
- Mod `devkit-changes`: Herdr's `changes` mod (0.1.18) copied, its list drawn from `treeRows()` (`tree.js`, pure)
  with `dirRow()` / `fileRow()` and a `collapsed` set of folder paths, and `location()` taking `changesFolder()`
  (`folder.js`, pure) so the focused terminal's `vitals.folder` label wins. Its first git call is
  `rev-parse --path-format=absolute --show-toplevel --git-dir --git-common-dir` (a linked worktree's git dir is not
  the common one), then `symbolic-ref --short -q HEAD`, or `rev-parse --short HEAD` when detached; `checkout.js`
  (pure) reads them. Needs git 2.31+ for `--path-format`. Chevron and folder icons copied from the
  shipped `files` mod. The layout's `changes` block keeps its id, which the tab bar's Changes button opens.
- Herdr functions: `terminals`, plus everything the shipped `agents` and `changes` mods use.
- Programs: none from the mods. The hook binary runs `hc label`.

## Watch out

- The vitals need the Claude Code hooks: copying the layout and mods alone shows the cards without vitals lines. Run
  `herdr-devkit install` (see README.md) to add them.
- The mods are copies: Herdr's updates to its own `agents` and `changes` mods and `main` layout won't reach them.
  Every change is marked (`vitals:` in `devkit-agents`, `devkit:` in `devkit-changes`) to rebase them.
- Labels only appear for Claude Code sessions started after the hooks were installed.
- `herdr-app check` warns about a stranded `cx.timer.every`; the shipped `agents` mod gets the same warning.

## Done when

- `herdr-app check` passes for `mods/devkit-agents` and `mods/devkit-changes`, and `layout.switch {"name":"herdr-devkit"}` shows the layout.
- In a new Claude Code session, the card's second line shows a context percentage after the first reply.
- Starting a Monitor shows the eye count; it disappears when the watched script exits.
- Launching a background subagent shows the subagent count until its "finished" notification.
- With changes under nested folders, the Changes panel shows them as a tree, and clicking a folder closes it.
