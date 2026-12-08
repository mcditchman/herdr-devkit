# herdr-devkit

Our own Herdr app setup, shipped as a Herdr *layout*: `layouts/herdr-devkit.json` plus its `mods/devkit-*`. Claude
Code hooks (Go) write each agent's context usage, running subagents and running monitors onto its herdr-core terminal
as labels; the `devkit-agents` mod draws them. See README.md for the design.

## Conventions (override the global work-repo rules)

- Personal GitHub repo: use `gh`, not `az`. Branch `main`. No ticket numbers in branches, commits or PRs.
- Commits use the GitHub noreply email (set in this repo's git config). Never commit or push with the work email.
- Don't add `preview.png` until asked: the layout's look is still changing.

## Before calling a change done

```sh
go vet ./... && go test ./...                       # hook logic
npm test                                            # mod label reading (node --test)
herdr-app check mods/devkit-agents                  # loads and renders a mod (each one)
go install ./cmd/herdr-devkit && herdr-devkit install   # put it live
```

`herdr-app check` writes `gpui-kit.d.ts` and `jsconfig.json` into the mod folder; they are gitignored, never commit
them. `herdr-app check` warns about a stranded `cx.timer.every`: the shipped `agents` mod does too, so it's expected.

## Layout

- `internal/vitals`: pure event -> state -> labels logic. Most behavior and tests live here.
- `internal/transcript`: reads the transcript's tail (context, ended tasks). `internal/compact`: the auto-compact
  point. `internal/store`: per-terminal state file with a lock. `internal/settings`: edits ~/.claude/settings.json.
- `mods/devkit-agents/main.js` is Herdr's shipped `agents` mod (herdr-app 0.1.18) with every change marked `vitals:`,
  so it can be rebased onto a newer shipped version. Keep logic in plain modules like `vitals.js` (no host calls,
  testable in Node).
- `layouts/herdr-devkit.json` is Herdr's `main` layout with our mods swapped in. Point blocks at mods by content; the
  tab bar's panel buttons open panels by block id, so keep shipped block ids (`agents`, `files`, `changes`).
- `assets.go` embeds `layouts/*.json` and `mods/*/{*.js,*.svg,mod.json}`; a new kind of mod file needs adding there.

## Adding a mod

- Name it `devkit-<what>`, and end its `mod.json` title with `(herdr-devkit)`: install and uninstall only touch mod
  folders marked that way. `assets_test.go` fails otherwise, and when the layout shows a mod that doesn't exist or a
  mod ships that the layout never shows.
- A copy of a shipped mod: copy it from `~/.config/herdr-app/mods/<name>` and mark every change with a comment, as
  `devkit-agents` does. Self-references (`mods/<name>/...` assets, `openOverlay({ mod })`) must use the new name.

## Claude Code hook facts (learned from live captures, not in the docs)

- Hooks are `async` and run in parallel and out of order (e.g. `SubagentStop` before `SubagentStart`). Counts are
  kept as id sets, and every state update holds the file lock.
- A `SubagentStop`'s `background_tasks` still lists the subagent that is stopping; ignore that entry.
- A background subagent that ends its turn while its own background work runs gets a notification with
  `<status>completed</status>` but summary "is waiting on its own background work": a pause. Its real end says
  "finished". It can also wake again (another `SubagentStart`) after a report, so compare report time to wake time.
- While paused, Claude's task lists drop the subagent and list its shell instead.
- Claude's own helper agents fire `SubagentStop` with `agent_type: ""` and no start.
- Agent launches answer `status: "async_launched"` with `agentId`; the completion notification's task id is that agent id.
- On Windows, a lock file being deleted answers "access denied" to a create, not "exists": treat it as held.
- Claude moves into a worktree (EnterWorktree, `cd`) inside its own process: the herdr-core terminal's `cwd` and its
  foreground process's `cwd` stay where Claude started. Only the hook payload's `cwd` (and the transcript) follow it,
  which is why the hooks publish `vitals.folder`.

## Debugging

Create `%LOCALAPPDATA%\herdr-devkit\capture` to record every hook input (`<event>.jsonl`) and a `trace.log` of the
state after each event; delete the folder to stop. Errors go to `errors.log` there. `hc get <terminal> --json` shows
labels. To test end to end, open a Claude tab in the app with a scripted task
(`herdr-app do tab.new --argv '["claude"]' --task "..."`) in an already-trusted folder, and close it afterwards.
