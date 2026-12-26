//go:build kingbase_test
// +build kingbase_test

// raw_rows_test.go 模拟验证 Raw Rows 查询保留驱动错误。
package kingbase_test

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
)

// TestKingbaseRawRowsPropagatesErrors 验证 Raw Rows 查询保留底层错误。
func TestKingbaseRawRowsPropagatesErrors(t *testing.T) {
	failure := errors.New("raw row failure")
	for _, mode := range []string{"mysql", "oracle"} {
		t.Run(mode, func(t *testing.T) {
			for _, phase := range []string{"query", "iteration", "close"} {
				t.Run(phase, func(t *testing.T) {
					pool, mock, err := sqlmock.New()
					if err != nil {
						t.Fatal(err)
					}
					mock.ExpectQuery("^SHOW database_mode$").
						WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow(mode))
					db, err := kb.Open(pool)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						mock.ExpectClose()
						if err := db.Close(); err != nil {
							t.Error(err)
						}
						if err := mock.ExpectationsWereMet(); err != nil {
							t.Error(err)
						}
					})
					query := mock.ExpectQuery("^SELECT id FROM users$")
					switch phase {
					case "query":
						query.WillReturnError(failure)
					case "iteration":
						query.WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).RowError(0, failure)).RowsWillBeClosed()
					case "close":
						query.WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).CloseError(failure)).RowsWillBeClosed()
					}

					rows, err := db.Raw("SELECT id FROM users").Rows()
					if phase == "query" {
						if !errors.Is(err, failure) || rows != nil {
							t.Fatalf("query error = %v, want %v and no rows", err, failure)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					defer rows.Close()
					if phase == "iteration" {
						if rows.Next() || !errors.Is(rows.Err(), failure) {
							t.Fatalf("iteration error = %v, want %v", rows.Err(), failure)
						}
					} else if err := rows.Close(); !errors.Is(err, failure) {
						t.Fatalf("close error = %v, want %v", err, failure)
					}
				})
			}
		})
	}
}
