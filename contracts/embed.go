// Package contracts contains the schemas included in the Academy authoring prompt.
package contracts

import "embed"

//go:embed research/*.schema.json course/*.schema.json
var Schemas embed.FS
