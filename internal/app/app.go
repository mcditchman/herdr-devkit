// Package app installs herdr-devkit's layout and mods into the Herdr app's
// home folder (~/.config/herdr-app, see its AGENTS.md), and takes them out.
package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// LayoutName is the shipped layout: layouts/herdr-devkit.json.
	LayoutName = "herdr-devkit"
	// ownerSuffix ends the title in every herdr-devkit mod's mod.json; it is
	// how a mods/<name> folder is known to be this tool's.
	ownerSuffix = "(herdr-devkit)"
)

// legacy is what installs under the old name (herdr-app-vitals) left behind.
var legacy = struct {
	mod, modTitle, layout string
}{mod: "vitals", modTitle: "Agents (vitals)", layout: "vitals"}

// Home is the Herdr app's home folder: $HERDR_APP_HOME, else
// $XDG_CONFIG_HOME/herdr-app, else ~/.config/herdr-app, on every OS.
func Home(getenv func(string) string) (string, error) {
	if dir := getenv("HERDR_APP_HOME"); dir != "" {
		return dir, nil
	}

	if dir := getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "herdr-app"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, ".config", "herdr-app"), nil
}

// LayoutPath is the shipped layout's file in home.
func LayoutPath(home string) string {
	return filepath.Join(home, "layouts", LayoutName+".json")
}

// Mods lists the mods in files (a tree with mods/<name>/ at its root).
func Mods(files fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(files, "mods")
	if err != nil {
		return nil, err
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}

	return names, nil
}

// Install copies every file under layouts/ and mods/ in files into home,
// replacing what an earlier install wrote. Before writing anything it refuses
// when a mod folder of the same name exists and is not this tool's.
func Install(home string, files fs.FS) error {
	mods, err := Mods(files)
	if err != nil {
		return err
	}

	for _, name := range mods {
		dir := filepath.Join(home, "mods", name)
		if _, err := os.Stat(dir); err == nil && !IsOurMod(home, name) {
			return fmt.Errorf("%s exists and is not herdr-devkit's; move it aside first", dir)
		}
	}

	for _, root := range []string{"layouts", "mods"} {
		err := fs.WalkDir(files, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}

			data, err := fs.ReadFile(files, p)
			if err != nil {
				return err
			}

			dest := filepath.Join(home, filepath.FromSlash(path.Clean(p)))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}

			return os.WriteFile(dest, data, 0o644)
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// IsOurMod reports whether home/mods/name is one of this tool's mods.
func IsOurMod(home, name string) bool {
	return strings.HasSuffix(modTitle(home, name), ownerSuffix)
}

func modTitle(home, name string) string {
	data, err := os.ReadFile(filepath.Join(home, "mods", name, "mod.json"))
	if err != nil {
		return ""
	}

	var meta struct {
		Title string `json:"title"`
	}
	if json.Unmarshal(data, &meta) != nil {
		return ""
	}

	return meta.Title
}

// Remove deletes the layout and every mod in files from home, leaving any
// mod folder that is not this tool's.
func Remove(home string, files fs.FS) error {
	mods, err := Mods(files)
	if err != nil {
		return err
	}

	for _, name := range mods {
		if IsOurMod(home, name) {
			if err := os.RemoveAll(filepath.Join(home, "mods", name)); err != nil {
				return err
			}
		}
	}

	if err := os.Remove(LayoutPath(home)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
}

// RemoveLegacy deletes what an install under the old name left: the vitals
// mod (known by its title) and the vitals layout (known by showing that mod).
// It reports what it removed.
func RemoveLegacy(home string) ([]string, error) {
	var removed []string

	if modTitle(home, legacy.mod) == legacy.modTitle {
		dir := filepath.Join(home, "mods", legacy.mod)
		if err := os.RemoveAll(dir); err != nil {
			return removed, err
		}

		removed = append(removed, dir)
	}

	layout := filepath.Join(home, "layouts", legacy.layout+".json")
	if data, err := os.ReadFile(layout); err == nil {
		if shown, err := ModsShown(data); err == nil && slices.Contains(shown, legacy.mod) {
			if err := os.Remove(layout); err != nil {
				return removed, err
			}

			removed = append(removed, layout)
		}
	}

	return removed, nil
}

// ModsShown lists, sorted, every mod a layout's blocks show.
func ModsShown(layout []byte) ([]string, error) {
	var root any
	if err := json.Unmarshal(layout, &root); err != nil {
		return nil, err
	}

	seen := map[string]bool{}

	var walk func(any)
	walk = func(node any) {
		switch n := node.(type) {
		case map[string]any:
			if content, ok := n["content"].(map[string]any); ok {
				if mod, ok := content["mod"].(string); ok {
					seen[mod] = true
				}
			}

			for _, child := range n {
				walk(child)
			}
		case []any:
			for _, child := range n {
				walk(child)
			}
		}
	}

	walk(root)

	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}

	slices.Sort(names)

	return names, nil
}
