# herdr-devkit

Herdr's own window (the shipped `main` layout) with an agents sidebar built for Claude Code: each agent is a two-line
card, its name row and then its vitals: a bar and percentage for how close its context is to auto-compacting, and
counts of the subagents and Monitor watches it has running. The numbers come from Claude Code hooks, not from polling.

## What you see

Everything in Herdr's `main` layout as shipped (spaces, tabs, panes, Files and Changes panels, status bar), except the
agents list (grouped or priority, pins, folding and sub-agent trees all still work). In it, each agent is a card,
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

## How it behaves

- Clicking anywhere on a card focuses the agent's pane; hover and focus cover both lines.
- A monitor stops counting at its deadline even if no hook fires: the mod rerenders every 30 seconds.
- Agent statuses (working, blocked, done, idle) look exactly as in the shipped mod.

## Built from

- Layout: `layouts/herdr-devkit.json`, Herdr's `main` (0.1.18) with the `agents` block showing `devkit-agents`.
- Mod `devkit-agents`: Herdr's `agents` mod (0.1.18) copied, its sort popup opening `devkit-agents`, each agent row
  made a card (`v_flex`) holding the name line and `vitalsLine()`, plus a `labelsOf` map from `terminals()[i].labels`.
  `vitals.js` holds the pure label reading.
- Labels, written by `herdr-devkit hook` with `hc label <terminal> k=v`:
  `vitals.ctx` (0–100, a share of `vitals.compact`, else of `vitals.window`), `vitals.tokens`, `vitals.window`,
  `vitals.compact` (tokens where auto-compaction runs; absent when it is off), `vitals.subagents` (count),
  `vitals.monitors` (comma-separated deadlines in unix ms, `0` for none).
- Herdr functions: `terminals`, plus everything the shipped `agents` mod uses.
- Programs: none from the mods. The hook binary runs `hc label`.

## Watch out

- The vitals need the Claude Code hooks: copying the layout and mods alone shows the cards without vitals lines. Run
  `herdr-devkit install` (see README.md) to add them.
- The mods are copies: Herdr's updates to its own `agents` mod and `main` layout won't reach them. Every change to the
  mod is marked `vitals:` to rebase it.
- Labels only appear for Claude Code sessions started after the hooks were installed.
- `herdr-app check` warns about a stranded `cx.timer.every`; the shipped `agents` mod gets the same warning.

## Done when

- `herdr-app check mods/devkit-agents` passes, and `layout.switch {"name":"herdr-devkit"}` shows the layout.
- In a new Claude Code session, the card's second line shows a context percentage after the first reply.
- Starting a Monitor shows the eye count; it disappears when the watched script exits.
- Launching a background subagent shows the subagent count until its "finished" notification.
