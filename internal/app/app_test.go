package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

var mod = fstest.MapFS{
	"main.js":  {Data: []byte("export default 1")},
	"mod.json": {Data: []byte(`{ "place": "none", "title": "Agents (vitals)" }`)},
	"icon.svg": {Data: []byte("<svg/>")},
}

func TestWriteModAndRemoveIt(t *testing.T) {
	home := t.TempDir()

	if err := WriteMod(home, mod); err != nil {
		t.Fatal(err)
	}

	for name := range mod {
		if _, err := os.Stat(filepath.Join(home, "mods", "vitals", name)); err != nil {
			t.Errorf("%s not written: %v", name, err)
		}
	}

	if !IsOurMod(home) {
		t.Error("the written mod should be recognized as ours")
	}

	// A second install replaces the files.
	if err := WriteMod(home, mod); err != nil {
		t.Errorf("reinstall: %v", err)
	}

	if err := RemoveMod(home); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(home, "mods", "vitals")); !os.IsNotExist(err) {
		t.Error("the mod should be removed")
	}
}

func TestSomeoneElsesModIsLeftAlone(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "mods", "vitals")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "mod.json"), []byte(`{"title":"My vitals"}`), 0o644)

	if err := WriteMod(home, mod); err == nil {
		t.Error("another mod named vitals should not be overwritten")
	}

	if err := RemoveMod(home); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "mod.json")); err != nil {
		t.Error("another mod named vitals should not be removed")
	}
}

const mainLayout = `{
  "id": "root", "type": "row",
  "children": [
    { "id": "sidebar", "type": "column", "size": { "px": 240 },
      "children": [
        { "id": "spaces", "type": "block", "content": { "mod": "spaces" } },
        { "id": "agents", "type": "block", "content": { "mod": "agents", "props": { "x": "<&>" } } } ] },
    { "id": "main", "type": "block", "content": { "tab": "active" } }
  ]
}`

func TestPointAtVitals(t *testing.T) {
	out, changed, err := PointAtVitals([]byte(mainLayout))
	if err != nil {
		t.Fatal(err)
	}

	if changed != 1 {
		t.Errorf("changed = %d, want 1", changed)
	}

	var layout struct {
		Children []struct {
			Children []struct {
				Content map[string]any `json:"content"`
			} `json:"children"`
		} `json:"children"`
	}
	if err := json.Unmarshal(out, &layout); err != nil {
		t.Fatal(err)
	}

	sidebar := layout.Children[0].Children
	if sidebar[0].Content["mod"] != "spaces" || sidebar[1].Content["mod"] != "vitals" {
		t.Errorf("sidebar = %v, want spaces then vitals", sidebar)
	}

	if !strings.Contains(string(out), `"<&>"`) {
		t.Error("props should be written back unescaped")
	}
}

func TestPatchLayout(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "layouts"), 0o755)
	os.WriteFile(LayoutPath(home), []byte(mainLayout), 0o644)

	if err := PatchLayout(home); err != nil {
		t.Fatal(err)
	}

	// A second patch finds it done.
	if err := PatchLayout(home); err != nil {
		t.Errorf("second patch: %v", err)
	}

	data, _ := os.ReadFile(LayoutPath(home))
	if strings.Contains(string(data), `"agents"`+"\n") || !strings.Contains(string(data), `"mod": "vitals"`) {
		t.Errorf("layout not repointed:\n%s", data)
	}
}

func TestPatchLayoutWithoutAgentsBlock(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "layouts"), 0o755)
	os.WriteFile(LayoutPath(home), []byte(`{"id":"root","type":"block","content":{"tab":"active"}}`), 0o644)

	if err := PatchLayout(home); err == nil {
		t.Error("a layout with no agents block should be reported")
	}
}

func TestPatchLayoutMissing(t *testing.T) {
	if err := PatchLayout(t.TempDir()); err == nil {
		t.Error("a missing layout should fail")
	}
}

func TestPointAtVitalsRejectsBadJSON(t *testing.T) {
	if _, _, err := PointAtVitals([]byte("{")); err == nil {
		t.Error("bad JSON should fail")
	}
}
