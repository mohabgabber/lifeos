// Package assets exposes the client assets bundled into the API server.
package assets

import "embed"

// Content contains only the declarative files used by content packs.
//
//go:embed hobbies/data.json icons/*.png updates/history.json updates/notes.json
var Content embed.FS

//go:embed legal/LICENSE
var License string

//go:embed legal/NOTICE
var Notice string
