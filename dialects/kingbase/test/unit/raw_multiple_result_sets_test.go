//go:build kingbase_test
// +build kingbase_test

// raw_multiple_result_sets_test.go 模拟验证 Raw 多结果集的读取、切换、列信息及错误传递。
package kingbase_test

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
)

// TestKingbaseRawMultipleResultSets 验证 Raw 查询的多结果集读取、切换及错误处理。
func TestKingbaseRawMultipleResultSets(t *testing.T) {
	for _, mode := range []string{"mysql", "oracle"} {
		t.Run(mode, func(t *testing.T) {
			t.Run("empty middle set and changed columns", func(t *testing.T) {
				rows := mockMultipleResultSets(t, mode,
					sqlmock.NewRows([]string{"id"}).AddRow(1),
					sqlmock.NewRows([]string{"empty_id"}),
					sqlmock.NewRows([]string{"label", "rank"}).AddRow("last", 3),
				)
				readFirstResultSet(t, rows)
				advanceResultSet(t, rows, "empty_id")
				if rows.Next() || rows.Err() != nil {
					t.Fatalf("middle result set should be empty: %v", rows.Err())
				}
				advanceResultSet(t, rows, "label", "rank")
				if !rows.Next() {
					t.Fatalf("last result set has no row: %v", rows.Err())
				}
				var bad int
				var rank int
				if err := rows.Scan(&bad, &rank); err == nil {
					t.Fatal("scanning a text column into int should fail")
				}
				var label string
				if err := rows.Scan(&label, &rank); err != nil || label != "last" || rank != 3 {
					t.Fatalf("last row = %q, %d, err=%v", label, rank, err)
				}
				if rows.Next() || rows.NextResultSet() || rows.Err() != nil {
					t.Fatalf("unexpected row, extra result set, or terminal error: %v", rows.Err())
				}
			})
			t.Run("later result read error", func(t *testing.T) {
				failure := errors.New("second result set read failed")
				rows := mockMultipleResultSets(t, mode,
					sqlmock.NewRows([]string{"id"}).AddRow(1),
					sqlmock.NewRows([]string{"id"}).AddRow(2).RowError(0, failure),
				)
				readFirstResultSet(t, rows)
				advanceResultSet(t, rows, "id")
				if rows.Next() || !errors.Is(rows.Err(), failure) {
					t.Fatalf("second set read error = %v, want %v", rows.Err(), failure)
				}
				if rows.NextResultSet() {
					t.Fatal("result set advanced after a read error")
				}
			})
			t.Run("close before advancing", func(t *testing.T) {
				rows := mockMultipleResultSets(t, mode,
					sqlmock.NewRows([]string{"id"}).AddRow(1),
					sqlmock.NewRows([]string{"id"}).AddRow(2),
				)
				readFirstResultSet(t, rows)
				if err := rows.Close(); err != nil {
					t.Fatalf("close before advancing: %v", err)
				}
				if rows.NextResultSet() || rows.Err() != nil {
					t.Fatalf("unexpected result set or error after close: %v", rows.Err())
				}
			})
		})
	}
}

// mockMultipleResultSets 构造指定模式的多个模拟结果集。
func mockMultipleResultSets(t *testing.T, mode string, sets ...*sqlmock.Rows) *sql.Rows {
	t.Helper()
	pool, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SHOW database_mode").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow(mode))
	t.Cleanup(func() {
		mock.ExpectClose()
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
	})
	db, err := kb.Open(pool)
	if err != nil {
		t.Fatal(err)
	}
	const query = "CALL read_results(?)"
	wantQuery := query
	if mode == "oracle" {
		wantQuery = "CALL read_results(:1)"
	}
	mock.ExpectQuery(wantQuery).WithArgs(7).WillReturnRows(sets...).RowsWillBeClosed()
	rows, err := db.Raw(query, 7).Rows()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rows.Close(); err != nil {
			t.Error(err)
		}
	})
	return rows
}

// readFirstResultSet 读取并核验首个模拟结果集。
func readFirstResultSet(t *testing.T, rows *sql.Rows) {
	t.Helper()
	if !rows.Next() {
		t.Fatalf("first result set has no row: %v", rows.Err())
	}
	var id int
	if err := rows.Scan(&id); err != nil || id != 1 {
		t.Fatalf("first row = %d, err=%v", id, err)
	}
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("expected end of first result set: %v", rows.Err())
	}
}

// advanceResultSet 切换到下一结果集并核验列名。
func advanceResultSet(t *testing.T, rows *sql.Rows, wantColumns ...string) {
	t.Helper()
	if !rows.NextResultSet() {
		t.Fatalf("advance to columns %v: %v", wantColumns, rows.Err())
	}
	if got, err := rows.Columns(); err != nil || !reflect.DeepEqual(got, wantColumns) {
		t.Fatalf("result set columns = %v, err=%v, want %v", got, err, wantColumns)
	}
}
