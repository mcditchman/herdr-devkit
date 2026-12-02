// Package herdrappvitals carries the Herdr app mod, so the binary can install
// it without the source tree.
package herdrappvitals

import "embed"

// Mod is the mods/vitals folder.
//
//go:embed mods/vitals/*.js mods/vitals/mod.json mods/vitals/*.svg
var Mod embed.FS

// ModDir is Mod's folder.
const ModDir = "mods/vitals"
