package model

type VersionDelta struct {
	Now  string `json:"now"`
	Then string `json:"then"`
	Part string `json:"part,omitempty"`
}
