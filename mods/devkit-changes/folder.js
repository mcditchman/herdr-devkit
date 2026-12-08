// Which folder's changes the panel shows. No host calls here, so it runs
// under Node's test runner too.
//
// Claude Code moves into a worktree inside its own process, so the terminal's
// folder (what Herdr knows) stays where Claude started. The herdr-devkit hooks
// label each Claude terminal with the top of the checkout Claude works in
// (vitals.folder); that wins. Otherwise the shipped order: the focused pane's
// folder, the focused terminal's, the space's.
export function changesFolder({ labels, paneCwd, focusedCwd, spaceFolder }) {
  const claude = labels?.["vitals.folder"];
  if (typeof claude === "string" && claude !== "") return claude;
  return paneCwd || focusedCwd || spaceFolder || undefined;
}
