// Package app installs the vitals mod and layout into the Herdr app's home
// folder (~/.config/herdr-app, see its AGENTS.md).
package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

const (
	// ModName is the mod's folder under mods/ and the name layouts use.
	ModName = "vitals"
	// LayoutName is the layout cloned from Herdr's main with its agents
	// block showing this mod.
	LayoutName = "vitals"
	// shippedAgents is the mod the main layout's agents block shows.
	shippedAgents = "agents"
	// modTitle identifies a mods/vitals folder as this tool's.
	modTitle = "Agents (vitals)"
)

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

// WriteMod copies the mod folder src (its files at its root) into
// home/mods/vitals, replacing what an earlier install wrote. A mods/vitals
// that is not this tool's is refused rather than overwritten.
func WriteMod(home string, src fs.FS) error {
	dir := filepath.Join(home, "mods", ModName)

	if !IsOurMod(home) {
		if _, err := os.Stat(dir); err == nil {
			return fmt.Errorf("%s exists and is not herdr-app-vitals' mod; move it aside first", dir)
		}
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	return fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		data, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}

		return os.WriteFile(filepath.Join(dir, filepath.FromSlash(path.Clean(p))), data, 0o644)
	})
}

// IsOurMod reports whether home/mods/vitals is this tool's mod.
func IsOurMod(home string) bool {
	data, err := os.ReadFile(filepath.Join(home, "mods", ModName, "mod.json"))
	if err != nil {
		return false
	}

	var meta struct {
		Title string `json:"title"`
	}

	return json.Unmarshal(data, &meta) == nil && meta.Title == modTitle
}

// RemoveMod deletes home/mods/vitals if it is this tool's.
func RemoveMod(home string) error {
	if !IsOurMod(home) {
		return nil
	}

	return os.RemoveAll(filepath.Join(home, "mods", ModName))
}

// LayoutPath is the vitals layout's file.
func LayoutPath(home string) string {
	return filepath.Join(home, "layouts", LayoutName+".json")
}

// PointAtVitals returns layout with every block showing the shipped agents
// mod showing this one instead, and how many it changed.
func PointAtVitals(layout []byte) ([]byte, int, error) {
	var root any
	if err := json.Unmarshal(layout, &root); err != nil {
		return nil, 0, fmt.Errorf("layout: %w", err)
	}

	changed := repoint(root)

	var out bytes.Buffer

	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")

	if err := enc.Encode(root); err != nil {
		return nil, 0, err
	}

	return out.Bytes(), changed, nil
}

// repoint walks a layout tree: wherever a "content" object names the agents
// mod, it names this one.
func repoint(node any) int {
	changed := 0

	switch n := node.(type) {
	case map[string]any:
		if content, ok := n["content"].(map[string]any); ok && content["mod"] == shippedAgents {
			content["mod"] = ModName
			changed++
		}

		for _, child := range n {
			changed += repoint(child)
		}
	case []any:
		for _, child := range n {
			changed += repoint(child)
		}
	}

	return changed
}

// PatchLayout repoints the vitals layout file in place.
func PatchLayout(home string) error {
	p := LayoutPath(home)

	data, err := os.ReadFile(p)
	if err != nil {
		return err
	}

	out, changed, err := PointAtVitals(data)
	if err != nil {
		return err
	}

	if changed == 0 {
		if bytes.Contains(data, []byte(`"`+ModName+`"`)) {
			return nil // already done
		}

		return errors.New("the vitals layout has no agents block to show the mod in")
	}

	return os.WriteFile(p, out, 0o644)
}
