package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestHome(t *testing.T) {
	if got, _ := Home(env(map[string]string{"HERDR_APP_HOME": "/h", "XDG_CONFIG_HOME": "/x"})); got != "/h" {
		t.Errorf("HERDR_APP_HOME should win, got %s", got)
	}

	if got, _ := Home(env(map[string]string{"XDG_CONFIG_HOME": "/x"})); got != filepath.Join("/x", "herdr-app") {
		t.Errorf("XDG_CONFIG_HOME: got %s", got)
	}

	home, _ := os.UserHomeDir()
	if got, _ := Home(env(nil)); got != filepath.Join(home, ".config", "herdr-app") {
		t.Errorf("default: got %s", got)
	}
}

var files = fstest.MapFS{
	"layouts/herdr-devkit.json":    {Data: []byte(`{"id":"root","type":"block","content":{"mod":"devkit-agents"}}`)},
	"mods/devkit-agents/main.js":   {Data: []byte("export default 1")},
	"mods/devkit-agents/mod.json":  {Data: []byte(`{ "place": "none", "title": "Agents (herdr-devkit)" }`)},
	"mods/devkit-agents/icon.svg":  {Data: []byte("<svg/>")},
	"mods/devkit-changes/main.js":  {Data: []byte("export default 2")},
	"mods/devkit-changes/mod.json": {Data: []byte(`{ "place": "none", "title": "Changes (herdr-devkit)" }`)},
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestInstallAndRemove(t *testing.T) {
	home := t.TempDir()

	if err := Install(home, files); err != nil {
		t.Fatal(err)
	}

	for name := range files {
		if !exists(filepath.Join(home, filepath.FromSlash(name))) {
			t.Errorf("%s not written", name)
		}
	}

	for _, mod := range []string{"devkit-agents", "devkit-changes"} {
		if !IsOurMod(home, mod) {
			t.Errorf("%s should be recognized as ours", mod)
		}
	}

	if err := Install(home, files); err != nil {
		t.Errorf("reinstall: %v", err)
	}

	if err := Remove(home, files); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{"mods/devkit-agents", "mods/devkit-changes", "layouts/herdr-devkit.json"} {
		if exists(filepath.Join(home, p)) {
			t.Errorf("%s should be removed", p)
		}
	}

	if err := Remove(home, files); err != nil {
		t.Errorf("removing twice: %v", err)
	}
}

func TestSomeoneElsesModIsLeftAlone(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "mods", "devkit-agents")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "mod.json"), []byte(`{"title":"Someone's agents"}`), 0o644)

	if err := Install(home, files); err == nil {
		t.Error("another mod with the same name should not be overwritten")
	}

	if exists(LayoutPath(home)) {
		t.Error("a refused install should write nothing")
	}

	if err := Remove(home, files); err != nil {
		t.Fatal(err)
	}

	if !exists(filepath.Join(dir, "mod.json")) {
		t.Error("another mod with the same name should not be removed")
	}
}

func TestRemoveLegacy(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "mods", "vitals"), 0o755)
	os.WriteFile(filepath.Join(home, "mods", "vitals", "mod.json"), []byte(`{ "place": "none", "title": "Agents (vitals)" }`), 0o644)
	os.MkdirAll(filepath.Join(home, "layouts"), 0o755)
	os.WriteFile(filepath.Join(home, "layouts", "vitals.json"), []byte(`{"children":[{"content":{"mod":"vitals"}}]}`), 0o644)

	removed, err := RemoveLegacy(home)
	if err != nil {
		t.Fatal(err)
	}

	if len(removed) != 2 || exists(filepath.Join(home, "mods", "vitals")) || exists(filepath.Join(home, "layouts", "vitals.json")) {
		t.Errorf("removed %v, want the old mod and layout gone", removed)
	}
}

func TestRemoveLegacyLeavesLookalikes(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "mods", "vitals"), 0o755)
	os.WriteFile(filepath.Join(home, "mods", "vitals", "mod.json"), []byte(`{"title":"Someone's vitals"}`), 0o644)
	os.MkdirAll(filepath.Join(home, "layouts"), 0o755)
	os.WriteFile(filepath.Join(home, "layouts", "vitals.json"), []byte(`{"content":{"mod":"agents"}}`), 0o644)

	removed, err := RemoveLegacy(home)
	if err != nil {
		t.Fatal(err)
	}

	if len(removed) != 0 {
		t.Errorf("removed %v, want nothing that isn't ours", removed)
	}
}

func TestModsShown(t *testing.T) {
	got, err := ModsShown([]byte(`{"content":{"mod":"tabs"},"children":[{"content":{"mod":"devkit-agents","props":{"x":1}}},
		{"children":[{"content":{"tab":"active"}},{"content":{"mod":"tabs"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"devkit-agents", "tabs"}; !slices.Equal(got, want) {
		t.Errorf("ModsShown = %v, want %v", got, want)
	}

	if _, err := ModsShown([]byte("{")); err == nil {
		t.Error("bad JSON should fail")
	}
}
