//go:build kingbase_test
// +build kingbase_test

// multiple_result_sets_test.go 验证批量 SQL、存储过程、匿名块及 Oracle 游标的多结果集行为。
package kingbase_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/jinzhu/gorm"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
	"kingbase.com/gokb"
)

// TestKingbaseBatchMultipleResultSets 验证批量 SQL 的多个结果集可依次读取。
func TestKingbaseBatchMultipleResultSets(t *testing.T) {
	forEachTrackedKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
		from := ""
		if mode == kb.KbModeOracle {
			from = " FROM DUAL"
		}
		query := "SELECT 1 AS first_no" + from + "; SELECT 'second' AS label, 2 AS second_no" + from
		t.Run("two SELECT statements", func(t *testing.T) {
			rows := openResultSets(t, db, query)
			requireResultColumns(t, rows, "first_no")
			requireResultNumber(t, rows, 1)
			if !rows.NextResultSet() {
				t.Fatalf("missing second SELECT result: %v", rows.Err())
			}
			requireResultColumns(t, rows, "label", "second_no")
			requireResultLabelAndNumber(t, rows, "second", 2)
			if rows.NextResultSet() || rows.Err() != nil {
				t.Fatalf("unexpected result set or error: %v", rows.Err())
			}
		})
		t.Run("empty middle SELECT", func(t *testing.T) {
			query := "SELECT 1 AS first_no" + from + "; SELECT 0 AS empty_no" + from +
				" WHERE 1 = 0; SELECT 2 AS second_no" + from
			rows := openResultSets(t, db, query)
			requireResultNumber(t, rows, 1)
			if !rows.NextResultSet() {
				t.Fatalf("missing middle result set: %v", rows.Err())
			}
			requireEmptyResultSet(t, rows, "empty_no")
			if !rows.NextResultSet() {
				t.Fatalf("missing third result set: %v", rows.Err())
			}
			requireResultColumns(t, rows, "second_no")
			requireResultNumber(t, rows, 2)
			if rows.NextResultSet() || rows.Err() != nil {
				t.Fatalf("unexpected result set or error: %v", rows.Err())
			}
		})
		t.Run("batch with bound parameter", func(t *testing.T) {
			parameterized := "SELECT CAST(? AS INTEGER)" + from
			var value int
			if err := db.Raw(parameterized, 1).Row().Scan(&value); err != nil || value != 1 {
				t.Fatalf("single parameterized SELECT = %d, err=%v", value, err)
			}
			rows, err := db.Raw(parameterized+"; SELECT 2"+from, 1).Rows()
			if rows != nil {
				if closeErr := rows.Close(); closeErr != nil {
					t.Errorf("close parameterized batch results: %v", closeErr)
				}
			}
			var serverErr *gokb.Error
			if !errors.As(err, &serverErr) || string(serverErr.Code) != "42601" {
				t.Fatalf("parameterized batch: want prepared-statement multiple-command error, got %v", err)
			}
		})
		t.Run("failure in later SELECT", func(t *testing.T) {
			missing := db.Dialect().Quote(testutil.UniqueTable("kb_missing_result"))
			rows, err := db.Raw("SELECT 1" + from + "; SELECT * FROM " + missing).Rows()
			if err == nil {
				defer rows.Close()
				if rows.Next() {
					var first int
					if scanErr := rows.Scan(&first); scanErr != nil || first != 1 {
						t.Fatalf("first row before error = %d, err=%v", first, scanErr)
					}
					if rows.Next() || rows.NextResultSet() {
						t.Fatal("unexpected rows or result set for the missing table")
					}
				}
				err = rows.Err()
			}
			var serverErr *gokb.Error
			if !errors.As(err, &serverErr) || string(serverErr.Code) != "42P01" {
				t.Fatalf("later SELECT: want undefined table SQLSTATE 42P01, got %v", err)
			}
		})
		t.Run("close before advancing", func(t *testing.T) {
			pool, err := kb.SQLDB(db)
			if err != nil {
				t.Fatal(err)
			}
			pool.SetMaxOpenConns(1)
			rows := openResultSets(t, db, query)
			requireResultNumber(t, rows, 1)
			if err := rows.Close(); err != nil {
				t.Fatalf("close unread result sets: %v", err)
			}
			if got := pool.Stats().InUse; got != 0 {
				t.Fatalf("connections still in use after close = %d", got)
			}
			var value int
			if err := db.Raw("SELECT 42" + from).Row().Scan(&value); err != nil || value != 42 {
				t.Fatalf("query after close = %d, err=%v", value, err)
			}
		})
	})
}

// TestKingbaseMySQLStoredProcedureResultSetBoundaries 验证 MySQL 存储过程的空结果集、列信息及结果集切换。
func TestKingbaseMySQLStoredProcedureResultSetBoundaries(t *testing.T) {
	db := testutil.OpenTracked(t, kb.KbModeMySQL)
	t.Cleanup(func() { testutil.Close(t, db) })
	pool, err := kb.SQLDB(db)
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	procedure := createMySQLTestProcedure(t, db, `(input_value IN INTEGER)
BEGIN
    SELECT input_value AS first_no;
    SELECT input_value AS empty_no WHERE 1 = 0;
    SELECT 'last' AS label, input_value + 2 AS last_no;
END;`)
	call := "CALL " + procedure + "(?)"

	t.Run("empty set and changed columns", func(t *testing.T) {
		rows := openResultSets(t, db, call, 1)
		requireResultColumns(t, rows, "first_no")
		requireResultNumber(t, rows, 1)
		if !rows.NextResultSet() {
			t.Fatalf("missing empty result: %v", rows.Err())
		}
		requireEmptyResultSet(t, rows, "empty_no")
		if !rows.NextResultSet() {
			t.Fatalf("missing final result after empty result: %v", rows.Err())
		}
		requireResultColumns(t, rows, "label", "last_no")
		if !rows.Next() {
			t.Fatalf("final result has no row: %v", rows.Err())
		}
		var number int
		if err := rows.Scan(&number, &number); err == nil {
			t.Fatal("scanning the text column as int should fail")
		}
		var label string
		if err := rows.Scan(&label, &number); err != nil || label != "last" || number != 3 {
			t.Fatalf("last row = %q, %d, err=%v", label, number, err)
		}
		if rows.Next() || rows.NextResultSet() || rows.Err() != nil {
			t.Fatalf("unexpected row, extra result set or error: %v", rows.Err())
		}
	})
	t.Run("invalid call arguments followed by valid call", func(t *testing.T) {
		for _, invalid := range [][]interface{}{nil, {make(chan int)}} {
			rows, err := db.Raw(call, invalid...).Rows()
			if rows != nil {
				if closeErr := rows.Close(); closeErr != nil {
					t.Errorf("close invalid CALL results: %v", closeErr)
				}
			}
			if err == nil {
				t.Errorf("invalid CALL with %d arguments unexpectedly succeeded", len(invalid))
			}
		}
		rows := openResultSets(t, db, call, 1)
		requireResultNumber(t, rows, 1)
		if !rows.NextResultSet() || rows.Next() || rows.Err() != nil || !rows.NextResultSet() {
			t.Fatalf("valid CALL did not return an empty set followed by a third set: %v", rows.Err())
		}
		requireResultLabelAndNumber(t, rows, "last", 3)
		if rows.NextResultSet() || rows.Err() != nil {
			t.Fatalf("unexpected result set or error: %v", rows.Err())
		}
	})
	t.Run("close before advancing releases connection", func(t *testing.T) {
		rows := openResultSets(t, db, call, 1)
		requireResultNumber(t, rows, 1)
		if err := rows.Close(); err != nil {
			t.Fatalf("close unread result sets: %v", err)
		}
		if got := pool.Stats().InUse; got != 0 {
			t.Fatalf("connections still in use after close = %d", got)
		}
		var value int
		if err := db.Raw("SELECT 42").Row().Scan(&value); err != nil || value != 42 {
			t.Fatalf("query after close = %d, err=%v", value, err)
		}
	})
}

// TestKingbaseOracleStoredProcedureOutCursors 验证 Oracle 存储过程通过 OUT 游标返回查询结果。
func TestKingbaseOracleStoredProcedureOutCursors(t *testing.T) {
	db := testutil.OpenTracked(t, kb.KbModeOracle)
	t.Cleanup(func() { testutil.Close(t, db) })
	pool, err := kb.SQLDB(db)
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	procedure := createResultRoutine(t, db, "PROCEDURE", "kb_out_cursors", ` (first_cursor OUT SYS_REFCURSOR, second_cursor OUT SYS_REFCURSOR) AS
BEGIN
    OPEN first_cursor FOR SELECT 1 AS first_no FROM DUAL;
    OPEN second_cursor FOR
        SELECT 2 AS second_no FROM DUAL
        UNION ALL
        SELECT 3 AS second_no FROM DUAL
        ORDER BY second_no;
END;`)
	call := "CALL " + procedure + "(?, ?)"
	t.Run("invalid OUT destination", func(t *testing.T) {
		var invalid struct{ Value int }
		var other gokb.CursorString
		if err := db.Exec(call, sql.Out{Dest: &invalid}, sql.Out{Dest: &other}).Error; err == nil {
			t.Fatal("unsupported cursor destination unexpectedly succeeded")
		}
	})
	t.Run("fetch both cursors and check transaction lifetime", func(t *testing.T) {
		tx := db.Begin()
		if tx.Error != nil {
			t.Fatal(tx.Error)
		}
		defer tx.Rollback()
		var first, second gokb.CursorString
		if err := tx.Exec(call, sql.Out{Dest: &first}, sql.Out{Dest: &second}).Error; err != nil {
			t.Fatalf("call with two OUT cursors: %v", err)
		}
		if first.CursorName == "" || second.CursorName == "" || first.CursorName == second.CursorName {
			t.Fatalf("expected two distinct cursor names, got %q and %q", first.CursorName, second.CursorName)
		}
		firstName := db.Dialect().Quote(first.CursorName)
		secondName := db.Dialect().Quote(second.CursorName)
		fetchOracleResultCursor(t, tx, firstName, "first_no", 1)
		fetchOracleResultCursorNext(t, tx, secondName, "second_no", 2)
		if err := tx.Exec("CLOSE " + firstName).Error; err != nil {
			t.Fatalf("explicitly close first cursor: %v", err)
		}
		if err := tx.Commit().Error; err != nil {
			t.Fatalf("commit after fetching: %v", err)
		}
		fetchOracleResultCursorNext(t, db, secondName, "second_no", 3)
		if err := db.Exec("CLOSE " + secondName).Error; err != nil {
			t.Fatalf("explicitly close second cursor after commit: %v", err)
		}
	})
}

// TestKingbaseOracleImplicitMultipleResultSets 验证 Oracle 隐式返回多个结果集的行为。
func TestKingbaseOracleImplicitMultipleResultSets(t *testing.T) {
	db := testutil.OpenTracked(t, kb.KbModeOracle)
	t.Cleanup(func() { testutil.Close(t, db) })
	const block = `
    first_cursor REFCURSOR;
    second_cursor REFCURSOR;
BEGIN
    OPEN first_cursor FOR SELECT 1 AS first_no FROM DUAL;
    DBMS_SQL.RETURN_RESULT(first_cursor);
    OPEN second_cursor FOR SELECT 2 AS second_no FROM DUAL;
    DBMS_SQL.RETURN_RESULT(second_cursor);
END;`
	t.Run("stored procedure", func(t *testing.T) {
		procedure := createResultRoutine(t, db, "PROCEDURE", "kb_implicit_results", "() AS"+block)
		requireTwoNumberResultSets(t, openResultSets(t, db, "CALL "+procedure+"()"))
	})
	t.Run("anonymous block", func(t *testing.T) {
		requireTwoNumberResultSets(t, openResultSets(t, db, "DECLARE"+block))
	})
}

// TestKingbaseMySQLAnonymousBlockMultipleResultSets 验证 MySQL 匿名块返回多个结果集的行为。
func TestKingbaseMySQLAnonymousBlockMultipleResultSets(t *testing.T) {
	db := testutil.OpenTracked(t, kb.KbModeMySQL)
	t.Cleanup(func() { testutil.Close(t, db) })
	rows := openResultSets(t, db, `DO LANGUAGE plmysql $$
BEGIN
    SELECT 1 AS first_no;
    SELECT 2 AS second_no;
END;
$$`)
	requireTwoNumberResultSets(t, rows)
}

// TestKingbaseFunctionQueriesReturnScalarResult 验证函数查询返回预期的标量结果。
func TestKingbaseFunctionQueriesReturnScalarResult(t *testing.T) {
	forEachTrackedKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
		definition := `() RETURNS INTEGER
BEGIN
    DECLARE first_no INTEGER;
    DECLARE second_no INTEGER;
    SELECT 1 INTO first_no;
    SELECT 2 INTO second_no;
    RETURN first_no + second_no;
END;`
		from := ""
		if mode == kb.KbModeOracle {
			definition = `() RETURN INTEGER AS
    first_no INTEGER;
    second_no INTEGER;
BEGIN
    SELECT 1 INTO first_no FROM DUAL;
    SELECT 2 INTO second_no FROM DUAL;
    RETURN first_no + second_no;
END;`
			from = " FROM DUAL"
		}
		function := createResultRoutine(t, db, "FUNCTION", "kb_scalar_results", definition)
		rows := openResultSets(t, db, "SELECT "+function+"() AS total_no"+from)
		requireResultColumns(t, rows, "total_no")
		requireResultNumber(t, rows, 3)
		if rows.NextResultSet() || rows.Err() != nil {
			t.Fatalf("unexpected result set or error after the scalar result: %v", rows.Err())
		}
	})
}

// createResultRoutine 创建带唯一名称的测试函数或过程并注册删除清理。
func createResultRoutine(t *testing.T, db *gorm.DB, kind, prefix, definition string) string {
	t.Helper()
	name := db.Dialect().Quote(testutil.UniqueTable(prefix))
	if err := db.Exec("CREATE " + kind + " " + name + definition).Error; err != nil {
		t.Fatalf("create %s: %v", kind, err)
	}
	t.Cleanup(func() {
		if err := db.Exec("DROP " + kind + " " + name).Error; err != nil {
			t.Errorf("drop %s: %v", kind, err)
		}
	})
	return name
}

// requireTwoNumberResultSets 断言连续两个结果集分别返回预期数值。
func requireTwoNumberResultSets(t *testing.T, rows *sql.Rows) {
	t.Helper()
	requireResultColumns(t, rows, "first_no")
	requireResultNumber(t, rows, 1)
	if !rows.NextResultSet() {
		t.Fatalf("missing second result: %v", rows.Err())
	}
	requireResultColumns(t, rows, "second_no")
	requireResultNumber(t, rows, 2)
	if rows.NextResultSet() || rows.Err() != nil {
		t.Fatalf("unexpected result set or error: %v", rows.Err())
	}
}

// openResultSets 执行参数化查询并返回供多结果集断言使用的 Rows。
func openResultSets(t *testing.T, db *gorm.DB, query string, args ...interface{}) *sql.Rows {
	t.Helper()
	rows, err := db.Raw(query, args...).Rows()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close result sets: %v", err)
		}
	})
	return rows
}

// requireResultColumns 断言当前结果集的列名及顺序。
func requireResultColumns(t *testing.T, rows *sql.Rows, want ...string) {
	t.Helper()
	got, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("result columns = %v, want %v", got, want)
	}
	for index, column := range got {
		if !strings.EqualFold(column, want[index]) {
			t.Fatalf("result columns = %v, want %v", got, want)
		}
	}
}

// requireEmptyResultSet 断言当前结果集有指定列且没有数据行。
func requireEmptyResultSet(t *testing.T, rows *sql.Rows, column string) {
	t.Helper()
	requireResultColumns(t, rows, column)
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("result set should be empty: %v", rows.Err())
	}
}

// requireResultNumber 断言当前结果集仅含预期的数值记录。
func requireResultNumber(t *testing.T, rows *sql.Rows, want int) {
	t.Helper()
	if !rows.Next() {
		t.Fatalf("expected row %d: %v", want, rows.Err())
	}
	var got int
	if err := rows.Scan(&got); err != nil || got != want {
		t.Fatalf("row = %d, err=%v, want %d", got, err, want)
	}
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("expected exactly one row in current result set: %v", rows.Err())
	}
}

// requireResultLabelAndNumber 断言当前结果集的标签和数值记录。
func requireResultLabelAndNumber(t *testing.T, rows *sql.Rows, wantLabel string, wantNumber int) {
	t.Helper()
	if !rows.Next() {
		t.Fatalf("expected row %q, %d: %v", wantLabel, wantNumber, rows.Err())
	}
	var label string
	var number int
	if err := rows.Scan(&label, &number); err != nil || label != wantLabel || number != wantNumber {
		t.Fatalf("row = %q, %d, err=%v, want %q, %d", label, number, err, wantLabel, wantNumber)
	}
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("expected exactly one row in current result set: %v", rows.Err())
	}
}

// fetchOracleResultCursor 读取 Oracle 游标并核验列名和数值。
func fetchOracleResultCursor(t *testing.T, tx *gorm.DB, name, column string, value int) {
	t.Helper()
	rows, err := tx.Raw("FETCH ALL FROM " + name).Rows()
	if err != nil {
		t.Fatalf("fetch OUT cursor %s: %v", name, err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close fetched rows: %v", err)
		}
	}()
	requireResultColumns(t, rows, column)
	requireResultNumber(t, rows, value)
}

// fetchOracleResultCursorNext 读取 Oracle 游标的下一条记录并核验结果。
func fetchOracleResultCursorNext(t *testing.T, db *gorm.DB, name, column string, value int) {
	t.Helper()
	rows, err := db.Raw("FETCH NEXT FROM " + name).Rows()
	if err != nil {
		t.Fatalf("fetch next OUT cursor %s: %v", name, err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close fetched row: %v", err)
		}
	}()
	requireResultColumns(t, rows, column)
	requireResultNumber(t, rows, value)
}
