// Package foods holds the compressed nutrition tables used by Health.
package foods

import _ "embed"

//go:embed sr2018.json.gz
var SR2018 []byte

//go:embed products.json.gz
var Products []byte
