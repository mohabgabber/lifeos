package backend

import (
	_ "embed"
)

//go:embed sql/journal.sql
var journalSchema string
