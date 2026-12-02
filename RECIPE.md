# Agent vitals

Herdr's agents sidebar with one more line under each Claude Code agent: a small bar and percentage for how full its
context window is, and counts of the subagents and Monitor watches it has running. The numbers come from Claude Code
hooks, not from polling.

## What you see

The shipped agents list (grouped or priority, pins, folding, sub-agent trees), unchanged. Under each agent whose
terminal carries vitals labels, an 18px line indented to the agent's name (33px), 11px text in the theme's `dim`:

- a 44×4px rounded bar on `border`, filled to how close the context is to auto-compaction, in `accent` (below 60%),
  `ansi3` (60–79%) or `blocked` (80% and up), then the percentage, colored the same from 60% up. Tooltip:
  "184k of ~367k before compacting (50%) · 1M window", or "420k of 1M tokens (42%)" when compaction is off;
- a two-squares icon and the number of running subagents, when any. Tooltip: "2 subagents running";
- an eye icon and the number of running monitors, when any. Tooltip: "1 monitor running".

The line is absent for agents without labels (other agents, or Claude sessions started before the hooks), and in the
narrow rail.

## How it behaves

- Clicking the line focuses the agent's pane, like its row.
- The line follows the agent's row: it stays when the agent's sub-agents are folded.
- A monitor stops counting at its deadline even if no hook fires: the mod rerenders every 30 seconds.
- Agent statuses (working, blocked, done, idle) look exactly as in the shipped mod.

## Built from

- Layout: `layouts/vitals.json`, a clone of `main` whose `agents` block has `content: { "mod": "vitals" }`.
- Mod `vitals`: Herdr's `agents` mod (0.1.18) copied, its sort popup opening `vitals` instead of `agents`, plus
  `vitalsRow()` and the `labelsOf` map from `terminals()[i].labels`. `vitals.js` holds the pure label reading.
- Labels, written by `herdr-app-vitals hook` with `hc label <terminal> k=v`:
  `vitals.ctx` (0–100, a share of `vitals.compact`, else of `vitals.window`), `vitals.tokens`, `vitals.window`,
  `vitals.compact` (tokens where auto-compaction runs; absent when it is off), `vitals.subagents` (count),
  `vitals.monitors` (comma-separated deadlines in unix ms, `0` for none).
- Herdr functions: `terminals`, plus everything the shipped `agents` mod uses.
- Programs: none from the mod. The hook binary runs `hc label`.

## Watch out

- The mod is a copy: Herdr's own `agents` mod updates won't reach it. Every change is marked `vitals:` to rebase it.
- Labels only appear for Claude Code sessions started after the hooks were installed.
- `herdr-app check` warns about a stranded `cx.timer.every`; the shipped `agents` mod gets the same warning.

## Done when

- `herdr-app check mods/vitals` passes.
- In a new Claude Code session, the line shows a context percentage after the first reply.
- Starting a Monitor shows the eye count; it disappears when the watched script exits.
- Launching a background subagent shows the subagent count until its "finished" notification.
