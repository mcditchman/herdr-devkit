// Package herdrdevkit carries the layout and mods, so the binary can install
// them without the source tree.
package herdrdevkit

import "embed"

// Files is the layouts/ and mods/ folders, laid out as in the Herdr app's
// home. Patterns name the file kinds a mod uses, so what `herdr-app check`
// writes into a mod folder (gpui-kit.d.ts, jsconfig.json) is never embedded.
//
//go:embed layouts/*.json mods/*/*.js mods/*/*.svg mods/*/mod.json
var Files embed.FS
