// Package extension provides the browser companion distribution.
package extension

import "embed"

// Include only distributable files, never a developer profile.
//
//go:embed daily/manifest.json daily/daily.js daily/picker.html daily/picker.js daily/lifeos.png
var Companion embed.FS
