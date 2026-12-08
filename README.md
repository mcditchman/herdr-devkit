# herdr-devkit

A [Herdr app](https://herdr.dev) layout for working with Claude Code: Herdr's own window, with these changes:

- **Agents sidebar** (`devkit-agents`): each agent is a two-line card. Under a Claude Code agent's name: how close its
  context is to auto-compacting, how many subagents it has running, and how many Monitor watches.

  ```
  herdr-vitals · fix login          <1m ◌
     ▰▰▰▱▱▱▱▱ 42%   ⧉ 2   ◉ 1
  ```

- **Changes panel** (`devkit-changes`): changed files as a folder tree. Folders come first and collapse, show their
  files' combined `+/−`, and chains of single folders merge into one row (`internal/vitals/`). For a Claude Code
  agent it shows the checkout Claude is actually working in: Claude moves into a worktree inside its own process, so
  the terminal (and Herdr's own panel) stays on the main checkout. Under the title, the branch, and the worktree's
  name when it is a linked worktree (`110397 · worktree`, `fix-login · worktree 110397`, `detached at 1a2b3c4`). The
  diff and the commit box are Herdr's.

For the terminal version of Herdr (Herdr TUI), see [herdr-vitals](https://github.com/mcditchman/herdr-vitals).

It ships as a Herdr layout (`layouts/herdr-devkit.json` and its `devkit-*` mods) plus a small Go command that installs
it and runs the Claude Code hooks the vitals come from.

## How the vitals work

Nothing runs in the background. Claude Code's own hooks report what happens, and the Herdr app redraws when they do:

1. Claude Code runs `herdr-devkit hook` on its hook events, with the event on stdin. The hooks are `async`, so
   Claude never waits on them.
2. The hook updates a small state file for its terminal (`$HC_TERMINAL_ID`), then writes the result to that terminal
   as herdr-core labels with `hc label`. It only writes labels that changed.
3. The `devkit-agents` mod (Herdr's `agents` mod as two-line cards with a vitals line) reads the labels from `terminals()`. Herdr redraws mods
   when labels change, so the mod never polls or reads files.

| Value | Label | Where it comes from |
|---|---|---|
| Context | `vitals.ctx`, `vitals.tokens`, `vitals.window`, `vitals.compact` | The last ~512 KB of the transcript (never the whole file): the latest main-thread request's input + cache read + cache creation tokens, or a compaction's post-compaction size. Read on every turn, tool batch and compaction. The percentage is of where auto-compaction runs (below). |
| Subagents | `vitals.subagents` | `SubagentStart` / `SubagentStop`. A background subagent counts until its "finished" notification: when it ends its turn while its own background work runs, Claude Code says it is "waiting", and it resumes later. |
| Checkout | `vitals.folder` | Every main-thread hook event's `cwd`, walked up to the nearest `.git` (a worktree's `.git` file stops it there): the top of the checkout Claude works in. Stays put while Claude `cd`s around inside it. |
| Monitors | `vitals.monitors` | `PostToolUse` on `Monitor`, until its script exits (a notification with a status), it expires, or a `TaskStop` ends it. The label lists each monitor's deadline, so the mod stops counting one at its timeout even if no hook says so. |

Every `Stop` hook also carries Claude Code's own list of in-flight background work, which corrects the counts if an
event was missed. Hooks that run in a terminal Herdr didn't start (no `$HC_TERMINAL_ID`) exit at once, so the hooks are
harmless in Herdr TUI or a plain terminal.

### When the bar is full

The bar fills up to where Claude Code auto-compacts, not to the model's window: on Opus 5.5 with the default `auto`,
that is about 367k of a 1M window, so 100% means "about to compact". The hover shows both
("184k of ~367k before compacting (50%) · 1M window"). Following
[Claude Code's docs](https://code.claude.com/docs/en/model-config):

- The auto-compact window comes from `CLAUDE_CODE_AUTO_COMPACT_WINDOW`, else the model's `modelSettings` entry, else
  the top-level `autoCompactWindow`, read from your user settings and the project's `.claude/settings.json` and
  `.claude/settings.local.json`. `auto` is 400k on 1M-window models; the window is capped at the model's.
- Compaction runs about 33k below the window (the docs' examples: ~367k for 400k, ~967k for 1M), or at
  `CLAUDE_AUTOCOMPACT_PCT_OVERRIDE` percent of it.
- With `DISABLE_COMPACT` or `autoCompactEnabled: false`, the bar fills to the full window.
- A window set only for one run with `claude --autocompact` is invisible to hooks, so the bar ignores it.

Context windows: 1M for current models; 200k for Haiku 4.5, Sonnet/Opus 4.5 and older; a `[1m]` suffix means 1M.

## Install

Requires Go, the Herdr app 0.1.18+ and herdr-core.

```sh
go install github.com/mcditchman/herdr-devkit/cmd/herdr-devkit@latest
herdr-devkit install
```

With the Herdr app open, `install`:

- adds the hooks to `~/.claude/settings.json` (or `$CLAUDE_CONFIG_DIR`), after saving a timestamped backup beside it.
  Other settings and hooks are left exactly as they were, and running it again replaces its own hooks rather than
  adding more;
- writes the layout to `~/.config/herdr-app/layouts/herdr-devkit.json` and its mods to
  `~/.config/herdr-app/mods/devkit-*`, then shows it. `ctrl-shift-l` switches layouts. It never overwrites a mod folder
  of the same name that isn't its own;
- removes what an install under the old name (`herdr-app-vitals`) left: its hooks, mod, layout and state.

Restart Claude Code sessions to pick up the hooks. To keep your own layout instead, set its agents block's content to
`{ "mod": "devkit-agents" }`.

`herdr-devkit uninstall` removes the hooks, the layout and its mods; your settings come back byte for byte.

## Debugging

- Hook errors go to `errors.log` in the user cache folder (`%LOCALAPPDATA%\herdr-devkit` on Windows,
  `~/Library/Caches/herdr-devkit` on macOS, `~/.cache/herdr-devkit` on Linux).
- Create a `capture` folder there to save every hook input (`<event>.jsonl`) and a `trace.log` of the state after
  each event. Delete it to stop.
- `hc get <terminal> --json` shows a terminal's labels.

## Development

```sh
go test ./...                          # the hook: events, transcript, state, settings, install
npm test                               # the mod's label reading (node --test)
herdr-app check mods/devkit-agents     # loads and renders a mod
```

`mods/devkit-agents/main.js` is Herdr's shipped `agents` mod (herdr-app 0.1.18) with every change marked `vitals:`, so it can
be rebased on a newer one.
