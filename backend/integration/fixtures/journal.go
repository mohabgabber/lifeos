package fixtures

import (
	"database/sql"
	"lifeos/backend"
	"lifeos/backend/internal/platform"
	internaltestdb "lifeos/backend/internal/testdb"
	"testing"
)

func FinanceTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	db := internaltestdb.IsolatedSchema(t)
	if err := backend.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO household(name,currency) VALUES ('Example','EGP');
      INSERT INTO members(id,email,name,hash,role) VALUES ('one','a@example.test','One','-','owner'),('two','b@example.test','Two','-','member')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO sessions(digest,member,expires) VALUES ($1,'one',now()+interval '1 hour'),($2,'two',now()+interval '1 hour')`, platform.Digest("one"), platform.Digest("two")); err != nil {
		t.Fatal(err)
	}
	return db
}
