package backend

import (
	_ "embed"
)

//go:embed sql/snapshots.sql
var snapshotsSchema string
