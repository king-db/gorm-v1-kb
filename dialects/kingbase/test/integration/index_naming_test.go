//go:build kingbase_test
// +build kingbase_test

package kingbase_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jinzhu/gorm"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
	"kingbase.com/gokb"
)

func TestKingbaseChineseUniqueIndexesRemainIndependent(t *testing.T) {
	type user struct {
		Email string `gorm:"column:邮箱;size:64;unique_index"`
		Phone string `gorm:"column:手机;size:32;unique_index"`
	}
	type jointUser struct {
		Email string `gorm:"column:邮箱;size:64;unique_index:uix_named_contact"`
		Phone string `gorm:"column:手机;size:32;unique_index:uix_named_contact"`
	}
	forEachPublicKingbaseMode(t, func(t *testing.T, _ kb.KbMode, db *gorm.DB) {
		tx := db.Begin()
		if tx.Error != nil {
			t.Fatal(tx.Error)
		}
		defer tx.Rollback()
		schema := testutil.UniqueTable("kb_index_names")
		if err := tx.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatal(err)
		}
		if err := tx.Exec("SET LOCAL search_path TO " + schema).Error; err != nil {
			t.Fatal(err)
		}
		users := tx.Table("users")
		if err := kb.AutoMigrate(users, &user{}); err != nil {
			t.Fatalf("migrate anonymous unique indexes: %v", err)
		}
		if err := kb.AutoMigrate(users, &user{}); err != nil {
			t.Fatalf("repeat migration: %v", err)
		}
		indexes := readIndexDefinitions(t, tx, schema, "users")
		if len(indexes) != 2 {
			t.Fatalf("anonymous indexes = %v, want two indexes", indexes)
		}
		emailIndex := tx.Dialect().BuildKeyName("uix", "users", "邮箱")
		phoneIndex := tx.Dialect().BuildKeyName("uix", "users", "手机")
		if ddl := indexes[emailIndex]; !strings.Contains(ddl, "邮箱") || strings.Contains(ddl, "手机") {
			t.Fatalf("email index definition = %q, want only the email column", ddl)
		}
		if ddl := indexes[phoneIndex]; !strings.Contains(ddl, "手机") || strings.Contains(ddl, "邮箱") {
			t.Fatalf("phone index definition = %q, want only the phone column", ddl)
		}
		if err := users.Create(&user{Email: "a@example.com", Phone: "1001"}).Error; err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			row        user
			constraint string
		}{
			{user{Email: "a@example.com", Phone: "1002"}, emailIndex},
			{user{Email: "b@example.com", Phone: "1001"}, phoneIndex},
		} {
			if err := tx.Exec("SAVEPOINT duplicate_contact").Error; err != nil {
				t.Fatal(err)
			}
			err := users.Create(&tc.row).Error
			var driverErr *gokb.Error
			if !errors.As(err, &driverErr) || driverErr.Code != "23505" || driverErr.Constraint != tc.constraint {
				t.Fatalf("duplicate insert error = %v, want unique violation on %s", err, tc.constraint)
			}
			if err := tx.Exec("ROLLBACK TO SAVEPOINT duplicate_contact").Error; err != nil {
				t.Fatal(err)
			}
		}

		if err := kb.AutoMigrate(tx.Table("named_users"), &jointUser{}); err != nil {
			t.Fatalf("migrate explicitly named composite index: %v", err)
		}
		jointIndexes := readIndexDefinitions(t, tx, schema, "named_users")
		ddl := jointIndexes["uix_named_contact"]
		if len(jointIndexes) != 1 || !strings.Contains(ddl, "邮箱") || !strings.Contains(ddl, "手机") {
			t.Fatalf("explicit indexes = %v, want one two-column index", jointIndexes)
		}
		if err := tx.Rollback().Error; err != nil {
			t.Fatalf("rollback isolated schema: %v", err)
		}
		var remaining int
		if err := db.Raw("SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = ?", schema).Row().Scan(&remaining); err != nil || remaining != 0 {
			t.Fatalf("verify schema cleanup: remaining=%d error=%v", remaining, err)
		}
	})
}

func readIndexDefinitions(t *testing.T, db *gorm.DB, schema, table string) map[string]string {
	t.Helper()
	rows, err := db.Raw("SELECT indexname, indexdef FROM pg_indexes WHERE schemaname = ? AND tablename = ?", schema, table).Rows()
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	indexes := make(map[string]string)
	for rows.Next() {
		var name, ddl string
		if err := rows.Scan(&name, &ddl); err != nil {
			t.Fatal(err)
		}
		indexes[name] = ddl
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return indexes
}
