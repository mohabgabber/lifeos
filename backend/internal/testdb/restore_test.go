package testdb

import (
	"database/sql"
	"lifeos/backend"
	"os"
	"strings"
	"testing"
)

func TestRestoreRehearsal(t *testing.T) {
	db := IsolatedSchema(t)
	db.SetMaxOpenConns(1) // Keep the session-local audit function on this connection.
	run := func(sql string) {
		t.Helper()
		if _, err := db.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		src, err := os.ReadFile("../../../deployment/ci/restore-" + name + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimPrefix(string(src), "\ufeff")
	}
	plan := backend.MigrationScript()
	run(plan)
	run(read("fixture"))
	run(read("audit"))
	fingerprint := func(q interface{ QueryRow(string, ...any) *sql.Row }) string {
		t.Helper()
		var signature string
		if err := q.QueryRow("SELECT pg_temp.lifeos_restore_fingerprint()").Scan(&signature); err != nil {
			t.Fatal(err)
		}
		if len(signature) != 64 {
			t.Fatal("invalid restore fingerprint")
		}
		return signature
	}
	first := fingerprint(db)
	run(plan + plan)
	if fingerprint(db) != first {
		t.Fatal("migration changed protected data")
	}
	if err := backend.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if fingerprint(db) != first {
		t.Fatal("server plan and restore plan diverged")
	}
	for _, stmt := range []string{
		"UPDATE lifeos_file_part SET sealed=decode('123456','hex')",
		"UPDATE lifeos_app_lock SET failures=1",
		"UPDATE lifeos_item SET payload=decode('abcd','hex') WHERE app='mind-journal'",
		"UPDATE lifeos_notice SET seen=true",
		"UPDATE research_index SET terms='new:2'",
		"UPDATE lifeos_app_policy SET enabled=true",
		"INSERT INTO finance_prices(listing,source,basis,observed_at,day,quality,close) VALUES ('TEST','manual','raw','2025-10-16T10:30:00Z','2025-10-16','manual',127)",
	} {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(stmt); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		changed := fingerprint(tx)
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		if changed == first {
			t.Fatal("audit missed changed fixture", stmt)
		}
		if fingerprint(db) != first {
			t.Fatal("rollback did not restore fixture")
		}
	}
}
