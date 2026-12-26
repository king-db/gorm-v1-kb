//go:build kingbase_test
// +build kingbase_test

package kingbase_test

import (
	"strings"
	"testing"

	kb "github.com/jinzhu/gorm/dialects/kingbase"
	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
)

func TestKingbaseOracleMode_QuotesTaggedIndexNames(t *testing.T) {
	type order struct {
		Label    string `gorm:"size:32;index:idx-order"`
		Code     string `gorm:"size:32;index:select"`
		Email    string `gorm:"size:32;unique_index:IdxMixed"`
		Category string `gorm:"size:32;index:\"idx.part\""`
		Note     string `gorm:"size:32;index:\"idx\"\"quote\""`
	}
	db := testutil.OpenTracked(t, kb.KbModeOracle)
	defer testutil.Close(t, db)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	schema := testutil.UniqueTable("kb_ora_indexes")
	table := schema + ".orders"
	for _, stmt := range []string{
		"CREATE SCHEMA " + schema,
		"CREATE TABLE " + table + " (label VARCHAR2(32), code VARCHAR2(32), email VARCHAR2(32), category VARCHAR2(32), note VARCHAR2(32))",
	} {
		if err := tx.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if err := kb.AutoMigrate(tx.Table(table), &order{}); err != nil {
			t.Fatalf("migration %d: %v", attempt, err)
		}
	}
	indexes := readIndexDefinitions(t, tx, schema, "orders")
	want := []struct{ tag, name string }{
		{"idx-order", "idx-order"},
		{"select", "select"},
		{"IdxMixed", "IdxMixed"},
		{`"idx.part"`, "idx.part"},
		{`"idx""quote"`, `idx"quote`},
	}
	if len(indexes) != len(want) || !strings.HasPrefix(indexes["IdxMixed"], "CREATE UNIQUE INDEX ") {
		t.Fatalf("unexpected index definitions: %v", indexes)
	}
	for _, index := range want {
		if _, ok := indexes[index.name]; !ok || !tx.Dialect().HasIndex(table, index.tag) {
			t.Fatalf("missing index %q from %v", index.name, indexes)
		}
		if err := kb.RemoveIndex(tx.Table(table), index.tag); err != nil {
			t.Fatalf("remove index %q: %v", index.name, err)
		}
	}
	if remaining := readIndexDefinitions(t, tx, schema, "orders"); len(remaining) != 0 {
		t.Fatalf("indexes remain after removal: %v", remaining)
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback isolated schema: %v", err)
	}
	var remaining int
	if err := db.Raw("SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = ?", schema).Row().Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("verify schema cleanup: remaining=%d error=%v", remaining, err)
	}
}
