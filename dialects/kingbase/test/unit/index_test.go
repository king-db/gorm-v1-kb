//go:build kingbase_test
// +build kingbase_test

package kingbase_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
)

func TestKingbaseRemoveIndexValidatesOwnerAndReturnsErrors(t *testing.T) {
	for _, mode := range []string{"mysql", "oracle"} {
		t.Run(mode, func(t *testing.T) {
			db, mock, close := openAutoMockGorm(t, mode)
			defer close()
			dialect := db.Dialect()
			indexBind, schemaBind := "?", "?"
			if mode == "oracle" {
				indexBind, schemaBind = ":1", ":2"
			}
			lookup := "SELECT schemaname, tablename, indexname FROM pg_indexes WHERE indexname = " + indexBind + " AND schemaname = "
			current := "^" + regexp.QuoteMeta(lookup+"current_schema()") + "$"
			qualified := "^" + regexp.QuoteMeta(lookup+schemaBind) + "$"
			rows := func(schema, table, index string) *sqlmock.Rows {
				return sqlmock.NewRows([]string{"schemaname", "tablename", "indexname"}).AddRow(schema, table, index)
			}

			t.Run("preexisting error", func(t *testing.T) {
				failure := errors.New("preexisting error")
				handle := db.Table("APP.users")
				handle.Error = failure
				if err := kb.RemoveIndex(handle, "idx_name"); err != failure {
					t.Fatalf("RemoveIndex error = %v, want %v", err, failure)
				}
			})
			t.Run("different explicit schema", func(t *testing.T) {
				if err := kb.RemoveIndex(db.Table("APP.users"), "OTHER.idx_name"); err == nil || !strings.Contains(err.Error(), "differs from table schema") {
					t.Fatalf("RemoveIndex error = %v, want schema conflict", err)
				}
			})
			t.Run("index owned by another table", func(t *testing.T) {
				mock.ExpectQuery(qualified).WithArgs("idx_name", "APP").WillReturnRows(rows("APP", "members", "idx_name"))
				if err := kb.RemoveIndex(db.Table("APP.users"), "idx_name"); err == nil || !strings.Contains(err.Error(), "was not found on table") {
					t.Fatalf("RemoveIndex error = %v, want index ownership error", err)
				}
			})
			t.Run("explicit index schema differs from current schema", func(t *testing.T) {
				mock.ExpectQuery(current).WithArgs("idx_name").WillReturnRows(rows("APP", "users", "idx_name"))
				if err := kb.RemoveIndex(db.Table("users"), "OTHER.idx_name"); err == nil || !strings.Contains(err.Error(), "differs from table schema") {
					t.Fatalf("RemoveIndex error = %v, want schema conflict", err)
				}
			})
			t.Run("catalog error", func(t *testing.T) {
				failure := errors.New("catalog query failed")
				mock.ExpectQuery(current).WithArgs("idx_name").WillReturnError(failure)
				if err := kb.RemoveIndex(db.Table("users"), "idx_name"); err != failure {
					t.Fatalf("RemoveIndex error = %v, want %v", err, failure)
				}
			})
			t.Run("original DDL error", func(t *testing.T) {
				failure := errors.New("DROP INDEX permission denied")
				mock.ExpectQuery(current).WithArgs("idx_name").WillReturnRows(rows("APP", "users", "idx_name"))
				query := "DROP INDEX " + dialect.Quote("APP") + "." + dialect.Quote("idx_name")
				mock.ExpectExec("^" + regexp.QuoteMeta(query) + "$").WillReturnError(failure)
				if err := kb.RemoveIndex(db.Table("users"), "idx_name"); err != failure {
					t.Fatalf("RemoveIndex error = %v, want %v", err, failure)
				}
			})
			t.Run("qualified names with dots", func(t *testing.T) {
				quote := dialect.Quote
				mock.ExpectQuery(qualified).WithArgs("idx.name", "App.With.Dot").WillReturnRows(rows("App.With.Dot", "users", "idx.name"))
				query := "DROP INDEX " + quote("App.With.Dot") + "." + quote("idx.name")
				mock.ExpectExec("^" + regexp.QuoteMeta(query) + "$").WillReturnResult(sqlmock.NewResult(0, 0))
				if err := kb.RemoveIndex(db.Table(quote("App.With.Dot")+".users"), quote("idx.name")); err != nil {
					t.Fatal(err)
				}
			})
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
