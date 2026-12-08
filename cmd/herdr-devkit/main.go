// Command herdr-devkit installs the herdr-devkit layout for the Herdr app, and
// runs the Claude Code hooks behind its agent vitals: each agent's context usage,
// running subagents and running monitors in the Herdr app's agents sidebar.
//
//	herdr-devkit install     add the hooks, the layout and its mods
//	herdr-devkit uninstall   take them out again
//	herdr-devkit hook        run by Claude Code's hooks, with the event on stdin
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	herdrdevkit "github.com/mcditchman/herdr-devkit"
	"github.com/mcditchman/herdr-devkit/internal/app"
	"github.com/mcditchman/herdr-devkit/internal/checkout"
	"github.com/mcditchman/herdr-devkit/internal/compact"
	"github.com/mcditchman/herdr-devkit/internal/hc"
	"github.com/mcditchman/herdr-devkit/internal/hook"
	"github.com/mcditchman/herdr-devkit/internal/settings"
	"github.com/mcditchman/herdr-devkit/internal/store"
	"github.com/mcditchman/herdr-devkit/internal/vitals"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: herdr-devkit <command>

  install     add the Claude Code hooks and the Herdr app layout and mods
  uninstall   remove them
  hook        handle a Claude Code hook event from stdin (Claude Code runs this)
  version     print the version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	switch args[0] {
	case "hook":
		runHook(stdin)
		return 0
	case "install":
		return report(stderr, install(stdout))
	case "uninstall":
		return report(stderr, uninstall(stdout))
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}
}

func report(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}

	fmt.Fprintln(stderr, "herdr-devkit:", err)

	return 1
}

// maxInput bounds a hook's stdin; a PostToolBatch carries its tools' output.
const maxInput = 64 << 20

// runHook never fails the hook: it must not disturb Claude Code, and it
// prints nothing, since a SessionStart hook's stdout reaches the model.
// Problems go to errors.log in the state folder.
func runHook(stdin io.Reader) {
	terminal := os.Getenv("HC_TERMINAL_ID")
	if terminal == "" {
		return // not in a herdr-core terminal: nothing to label
	}

	input, err := io.ReadAll(io.LimitReader(stdin, maxInput))
	if err != nil {
		logError(err)
		return
	}

	capture := captureDir()
	if capture != "" {
		hook.Capture(capture, input)
	}

	bin, err := hc.Find()
	if err != nil {
		logError(err)
		return
	}

	deps := hook.Deps{
		Store: store.Store{Dir: filepath.Join(dataDir(), "state")},
		Label: func(terminal string, assignments []string) error { return hc.Label(bin, terminal, assignments) },
		Now:   time.Now,
		Tail:  hook.ReadTail,
		Limit: limit,
		Root:  checkout.Root,
	}
	if capture != "" {
		deps.Trace = func(e vitals.Event, s vitals.State) { hook.Trace(capture, terminal, e, s) }
	}

	err = hook.Run(input, terminal, deps)
	if err != nil {
		logError(err)
	}
}

// captureDir is where every hook input is saved, to see what Claude Code
// sends: $HERDR_DEVKIT_CAPTURE, else the data folder's capture/ when it
// exists (create it to start, delete it to stop). "" means off.
func captureDir() string {
	if dir := os.Getenv("HERDR_DEVKIT_CAPTURE"); dir != "" {
		return dir
	}

	dir := filepath.Join(dataDir(), "capture")
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return dir
	}

	return ""
}

// limit works out model's compaction point from Claude Code's settings (user,
// then the project's in cwd) and its environment, which a hook inherits.
func limit(model, cwd string) compact.Limit {
	var files [][]byte

	paths := []string{}
	if user, err := claudeSettingsPath(); err == nil {
		paths = append(paths, user)
	}

	if cwd != "" {
		paths = append(paths,
			filepath.Join(cwd, ".claude", "settings.json"),
			filepath.Join(cwd, ".claude", "settings.local.json"))
	}

	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil {
			files = append(files, data)
		}
	}

	return compact.For(model, compact.Inputs{Getenv: os.Getenv, Settings: files})
}

func dataDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}

	return filepath.Join(dir, "herdr-devkit")
}

// legacyDataDir is where the tool kept its state under its old name.
func legacyDataDir() string {
	return filepath.Join(filepath.Dir(dataDir()), "herdr-app-vitals")
}

// maxLog is where errors.log starts over, so it cannot grow without bound.
const maxLog = 256 << 10

func logError(err error) {
	dir := dataDir()
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}

	path := filepath.Join(dir, "errors.log")
	flags := os.O_CREATE | os.O_APPEND | os.O_WRONLY

	if info, statErr := os.Stat(path); statErr == nil && info.Size() > maxLog {
		flags |= os.O_TRUNC
	}

	file, openErr := os.OpenFile(path, flags, 0o600)
	if openErr != nil {
		return
	}
	defer file.Close()

	fmt.Fprintf(file, "%s %s\n", time.Now().Format(time.RFC3339), err)
}

func claudeSettingsPath() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, ".claude", "settings.json"), nil
}

// executable is this binary's path, which the hooks will run.
func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}

	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	if !strings.Contains(filepath.Base(exe), settings.Marker) {
		return "", fmt.Errorf("this binary is named %s; install it as %s so its hooks can be found again", filepath.Base(exe), settings.Marker)
	}

	return exe, nil
}

// editSettings rewrites Claude Code's settings.json with edit, after copying
// it aside. The new file replaces the old in one rename.
func editSettings(edit func([]byte) ([]byte, error)) (string, error) {
	path, err := claudeSettingsPath()
	if err != nil {
		return "", err
	}

	content, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}

	out, err := edit(content)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}

	if string(out) == string(content) {
		return path, nil
	}

	// One backup per change, so a later run never overwrites the original.
	if content != nil {
		backup := path + ".herdr-devkit-" + time.Now().Format("20060102-150405") + ".bak"
		if err := os.WriteFile(backup, content, 0o600); err != nil {
			return "", err
		}
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}

	tmp := path + ".herdr-devkit.tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return "", err
	}

	return path, os.Rename(tmp, path)
}

func install(stdout io.Writer) error {
	exe, err := executable()
	if err != nil {
		return err
	}

	path, err := editSettings(func(content []byte) ([]byte, error) {
		return settings.Install(content, settings.Command(exe))
	})
	if err != nil {
		return err
	}

	fmt.Fprintf(stdout, "Claude Code hooks: added to %s (running %s)\n", path, exe)

	home, err := app.Home(os.Getenv)
	if err != nil {
		return err
	}

	if err := app.Install(home, herdrdevkit.Files); err != nil {
		return err
	}

	mods, err := app.Mods(herdrdevkit.Files)
	if err != nil {
		return err
	}

	fmt.Fprintf(stdout, "Herdr layout: %s\n", app.LayoutPath(home))
	fmt.Fprintf(stdout, "Herdr mods: %s in %s\n", strings.Join(mods, ", "), filepath.Join(home, "mods"))

	switched := false
	if bin, err := herdrApp(); err == nil {
		switched = do(bin, "layout.switch", "--name", app.LayoutName) == nil
	}

	// After the switch, so the window never shows a layout that just went away.
	removed, err := app.RemoveLegacy(home)
	if err != nil {
		return err
	}

	if len(removed) > 0 {
		fmt.Fprintf(stdout, "Removed the old herdr-app-vitals install: %s\n", strings.Join(removed, ", "))
	}

	os.RemoveAll(legacyDataDir())

	if switched {
		fmt.Fprintf(stdout, "Now showing the %s layout (ctrl-shift-l switches layouts).\n", app.LayoutName)
	} else {
		fmt.Fprintf(stdout, "Open Herdr and pick the %s layout in Settings, or run `herdr-app do layout.switch --name %s`.\n", app.LayoutName, app.LayoutName)
	}

	fmt.Fprintln(stdout, "Restart Claude Code sessions in Herdr to pick up the hooks.")

	return nil
}

func uninstall(stdout io.Writer) error {
	path, err := editSettings(settings.Uninstall)
	if err != nil {
		return err
	}

	fmt.Fprintf(stdout, "Claude Code hooks: removed from %s\n", path)

	home, err := app.Home(os.Getenv)
	if err != nil {
		return err
	}

	// Best effort: once the layout is gone, the app shows another anyway.
	if bin, err := herdrApp(); err == nil {
		_ = do(bin, "layout.switch", "--name", "main")
	}

	if err := app.Remove(home, herdrdevkit.Files); err != nil {
		return err
	}

	fmt.Fprintln(stdout, "Herdr layout and mods: removed")

	return nil
}

// herdrApp finds the herdr-app command line.
func herdrApp() (string, error) {
	if p, err := exec.LookPath("herdr-app"); err == nil {
		return p, nil
	}

	home, _ := os.UserHomeDir()
	candidates := []string{filepath.Join(home, ".local", "bin", "herdr-app")}

	if runtime.GOOS == "windows" {
		candidates = []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "herdr-app", "herdr-app.exe")}
	}

	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}

	return "", errors.New("herdr-app not found")
}

// do runs an app command in the open Herdr window.
func do(bin string, command string, args ...string) error {
	out, err := exec.Command(bin, append([]string{"do", command}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("herdr-app do %s: %s", command, strings.TrimSpace(string(out)))
	}

	return nil
}
