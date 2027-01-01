// Package careerdata provides the Work Lab curriculum and its reference series.
package careerdata

import (
	_ "embed"
	"encoding/json"
)

//go:embed missions.json
var Missions json.RawMessage

//go:embed ecb.json
var ECBRates json.RawMessage
