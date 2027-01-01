package workspace

import (
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"strings"
	"testing"
)

func TestRetiredPurge254(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("DELETE FROM lifeos_migration_marks WHERE name IN ('retired-254','log-254')")
	exec("CREATE TABLE hobby_matches(id text);CREATE TABLE book_passages(id text)")
	for _, app := range []string{"books", "newsroom", "notes", "chess", "audiobooks", "music", "learning"} {
		exec("INSERT INTO lifeos_item(app,owner,id,kind,payload) VALUES($1,'one','x','test','')", app)
		exec("INSERT INTO lifeos_file(app,owner,item,slot,id,total,fingerprint) VALUES($1,'one','x','original','blob',1,'fp')", app)
		exec("INSERT INTO lifeos_file_part VALUES($1,'blob',0,'x')", app)
	}
	exec(`INSERT INTO lifeos_preferences VALUES('one','{"defaultApp":"chess","favorites":["music","notes"],"appThemes":{"chess":"dark"}}')`)
	raw, err := platform.AppSeal("hobbies", "one", "item/log/practice", []byte(`[{"topic":"Chess","drill":"Fork"},{"topic":"Morse","drill":"Listen","total":1}]`), true)
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO lifeos_item(app,owner,id,kind,payload) VALUES('hobbies','one','log','practice',$1)", raw)
	for i := 0; i < 2; i++ {
		if err = backend.Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	var b []byte
	if err = db.QueryRow("SELECT payload FROM lifeos_item WHERE id='log'").Scan(&b); err != nil {
		t.Fatal(err)
	}
	raw, err = platform.AppSeal("hobbies", "one", "item/log/practice", b, false)
	if err != nil || strings.Contains(string(raw), "Chess") || !strings.Contains(string(raw), "Listen") {
		t.Fatal("mixed records", err)
	}
	var ok bool
	if err = db.QueryRow(`SELECT (SELECT count(*)=2 AND min(app)='learning' AND max(app)='music' FROM lifeos_file_part) AND to_regclass('hobby_matches') IS NULL AND to_regclass('book_passages') IS NULL AND (SELECT body->>'defaultApp'='home' AND body->'favorites'='["music"]' FROM lifeos_preferences WHERE member='one')`).Scan(&ok); err != nil || !ok {
		t.Fatal("retirement", err)
	}
}
