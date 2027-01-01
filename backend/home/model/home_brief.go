package model

import (
	"lifeos/backend/internal/platform"
	"log"
)

type BriefPrefs struct {
	Day                 string
	Done, Hidden        map[string]bool
	Priority, Signature string
	StyleKey, Style     string
}

type BriefAction struct {
	App            string  `json:"app"`
	ID             string  `json:"id"`
	Kind           string  `json:"kind"`
	Title          string  `json:"title"`
	Reason         string  `json:"reason"`
	Archive        string  `json:"archive"`
	Key            string  `json:"key"`
	Position       float64 `json:"position"`
	Score, Minutes int     `json:"-"`
}

// A bad optional input should not poison the PostgreSQL transaction that
// stores Home preferences and the other independently authorized cards.
func BriefSource(base platform.AppRequest, name string, read func() error) bool {
	if _, err := base.Tx.ExecContext(base.Ctx, "SAVEPOINT home_source"); err != nil {
		return false
	}
	err := read()
	if err == nil {
		_, err = base.Tx.ExecContext(base.Ctx, "RELEASE SAVEPOINT home_source")
		if err == nil {
			return true
		}
	}
	log.Printf("home briefing omitted %s source (%T)", name, err)
	_, _ = base.Tx.ExecContext(base.Ctx, "ROLLBACK TO SAVEPOINT home_source")
	_, _ = base.Tx.ExecContext(base.Ctx, "RELEASE SAVEPOINT home_source")
	return false
}
