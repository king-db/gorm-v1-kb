//go:build kingbase_test
// +build kingbase_test

package kingbase_test

import (
	"testing"

	kb "github.com/jinzhu/gorm/dialects/kingbase"
	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
)

func TestKingbaseOracleMode_Uint64AssociationKeyTypes(t *testing.T) {
	type role struct {
		ID uint64 `gorm:"primary_key"`
	}
	type manualRole struct {
		ID uint64 `gorm:"primary_key;AUTO_INCREMENT:false"`
	}
	type member struct {
		ID          uint64       `gorm:"primary_key"`
		Roles       []role       `gorm:"many2many:member_roles;jointable_foreignkey:member_id;association_jointable_foreignkey:role_id"`
		ManualRoles []manualRole `gorm:"many2many:member_manual_roles;jointable_foreignkey:member_id;association_jointable_foreignkey:role_id"`
	}
	type child struct {
		ID       int64 `gorm:"primary_key"`
		ParentID uint64
		Parent   manualRole
	}
	type typedChild struct {
		ID       int64  `gorm:"primary_key"`
		ParentID uint64 `gorm:"type:number(19)"`
		Parent   manualRole
	}

	db := testutil.OpenTracked(t, kb.KbModeOracle)
	defer testutil.Close(t, db)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	schema := testutil.UniqueTable("kb_uint64_fk")
	for _, query := range []string{
		"CREATE SCHEMA " + schema,
		"SET LOCAL search_path TO " + schema,
		"CREATE TABLE children (id BIGINT PRIMARY KEY)",
	} {
		if err := tx.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, fixture := range []struct {
		table string
		model interface{}
	}{
		{"roles", &role{}},
		{"manual_roles", &manualRole{}},
		{"children", &child{}},
		{"typed_children", &typedChild{}},
	} {
		if err := kb.AutoMigrate(tx.Table(fixture.table), fixture.model); err != nil {
			t.Fatalf("migrate %s: %v", fixture.table, err)
		}
	}
	if err := kb.NewOracleMigrator(tx.Table("members")).CreateTable(&member{}).Error; err != nil {
		t.Fatalf("create members and join tables: %v", err)
	}

	const columnType = `SELECT pg_catalog.format_type(a.atttypid, a.atttypmod), a.attidentity::text
FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = ? AND c.relname = ? AND a.attname = ?`
	for _, column := range []struct {
		table, name, typ, identity string
	}{
		{"members", "id", "bigint", "d"},
		{"roles", "id", "bigint", "d"},
		{"manual_roles", "id", "numeric(20,0)", ""},
		{"member_roles", "member_id", "bigint", ""},
		{"member_roles", "role_id", "bigint", ""},
		{"member_manual_roles", "member_id", "bigint", ""},
		{"member_manual_roles", "role_id", "numeric(20,0)", ""},
		{"children", "parent_id", "numeric(20,0)", ""},
		{"typed_children", "parent_id", "numeric(19,0)", ""},
	} {
		var typ, identity string
		if err := tx.Raw(columnType, schema, column.table, column.name).Row().Scan(&typ, &identity); err != nil {
			t.Fatal(err)
		}
		if typ != column.typ || identity != column.identity {
			t.Fatalf("%s.%s type=%s identity=%q, want %s and %q", column.table, column.name, typ, identity, column.typ, column.identity)
		}
	}
	for _, fk := range []struct{ table, column, target string }{
		{"member_roles", "member_id", "members(id)"},
		{"member_roles", "role_id", "roles(id)"},
		{"member_manual_roles", "member_id", "members(id)"},
		{"member_manual_roles", "role_id", "manual_roles(id)"},
		{"children", "parent_id", "manual_roles(id)"},
	} {
		if err := tx.Table(fk.table).AddForeignKey(fk.column, fk.target, "RESTRICT", "RESTRICT").Error; err != nil {
			t.Fatalf("add foreign key %s.%s: %v", fk.table, fk.column, err)
		}
	}
	const maxUint64 = "18446744073709551615"
	for _, query := range []string{
		"INSERT INTO members (id) VALUES (1)",
		"INSERT INTO roles (id) VALUES (2)",
		"INSERT INTO manual_roles (id) VALUES (" + maxUint64 + ")",
		"INSERT INTO member_roles (member_id, role_id) VALUES (1, 2)",
		"INSERT INTO member_manual_roles (member_id, role_id) VALUES (1, " + maxUint64 + ")",
		"INSERT INTO children (id, parent_id) VALUES (3, " + maxUint64 + ")",
	} {
		if err := tx.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		"SELECT role_id::text FROM member_manual_roles WHERE member_id = 1",
		"SELECT parent_id::text FROM children WHERE id = 3",
	} {
		var stored string
		if err := tx.Raw(query).Row().Scan(&stored); err != nil || stored != maxUint64 {
			t.Fatalf("read MaxUint64: got %q, error=%v", stored, err)
		}
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback isolated schema: %v", err)
	}
	var remaining int
	if err := db.Raw("SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = ?", schema).Row().Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("verify schema cleanup: remaining=%d error=%v", remaining, err)
	}
}
