package herdrdevkit

import (
	"encoding/json"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/mcditchman/herdr-devkit/internal/app"
)

// shipped are the Herdr app's own mods (0.1.18) the layout may show.
var shipped = []string{"workspace-chrome", "spaces", "tabs", "pane", "files", "changes", "workspace-status"}

func TestLayoutShowsOnlyModsThatExist(t *testing.T) {
	layout, err := fs.ReadFile(Files, "layouts/"+app.LayoutName+".json")
	if err != nil {
		t.Fatal(err)
	}

	shown, err := app.ModsShown(layout)
	if err != nil {
		t.Fatal(err)
	}

	ours, err := app.Mods(Files)
	if err != nil {
		t.Fatal(err)
	}

	for _, mod := range shown {
		if !slices.Contains(ours, mod) && !slices.Contains(shipped, mod) {
			t.Errorf("the layout shows %q, which is neither ours nor one of Herdr's", mod)
		}
	}

	for _, mod := range ours {
		if !slices.Contains(shown, mod) {
			t.Errorf("mod %q ships but the layout never shows it", mod)
		}
	}
}

func TestEveryModIsMarkedOurs(t *testing.T) {
	mods, err := app.Mods(Files)
	if err != nil {
		t.Fatal(err)
	}

	if len(mods) == 0 {
		t.Fatal("no mods embedded")
	}

	for _, mod := range mods {
		if !strings.HasPrefix(mod, "devkit-") {
			t.Errorf("mod %q should be named devkit-*", mod)
		}

		data, err := fs.ReadFile(Files, "mods/"+mod+"/mod.json")
		if err != nil {
			t.Errorf("%s: %v", mod, err)
			continue
		}

		var meta struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal(data, &meta); err != nil || !strings.HasSuffix(meta.Title, "(herdr-devkit)") {
			t.Errorf("%s/mod.json title %q should end in (herdr-devkit), so installs know it is ours", mod, meta.Title)
		}

		if _, err := fs.Stat(Files, "mods/"+mod+"/main.js"); err != nil {
			t.Errorf("%s has no main.js", mod)
		}
	}
}
