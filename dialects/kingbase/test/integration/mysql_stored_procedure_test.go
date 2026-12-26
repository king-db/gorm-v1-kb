//go:build kingbase_test
// +build kingbase_test

// mysql_stored_procedure_test.go 验证 MySQL 存储过程的 OUT 参数和多个结果集。
package kingbase_test

import (
	"database/sql"
	"testing"

	"github.com/jinzhu/gorm"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
)

// createMySQLTestProcedure 创建唯一命名的 MySQL 测试存储过程并注册清理。
func createMySQLTestProcedure(t *testing.T, db *gorm.DB, definition string) string {
	t.Helper()
	name := db.Dialect().Quote(testutil.UniqueTable("kb_procedure"))
	t.Cleanup(func() {
		if err := db.Exec("DROP PROCEDURE IF EXISTS " + name).Error; err != nil {
			t.Errorf("drop test procedure: %v", err)
		}
	})
	if err := db.Exec("CREATE OR REPLACE PROCEDURE " + name + definition).Error; err != nil {
		t.Fatalf("create test procedure: %v", err)
	}
	return name
}

// TestKingbaseMySQLStoredProcedureOutParameter 验证 MySQL 存储过程 OUT 参数回传。
func TestKingbaseMySQLStoredProcedureOutParameter(t *testing.T) {
	db := testutil.OpenTracked(t, kb.KbModeMySQL)
	t.Cleanup(func() { testutil.Close(t, db) })
	procedure := createMySQLTestProcedure(t, db, `(input_value IN INTEGER, output_value OUT INTEGER)
BEGIN
    output_value := input_value + 2;
END;`)
	call := "CALL " + procedure + "(?, ?)"
	var output int
	if err := db.Exec(call, 40, sql.Out{Dest: &output}).Error; err != nil {
		t.Fatalf("call with OUT parameter: %v", err)
	}
	if output != 42 {
		t.Fatalf("OUT value = %d, want 42", output)
	}
	var invalid struct{ Value int }
	if err := db.Exec(call, 40, sql.Out{Dest: &invalid}).Error; err == nil {
		t.Error("driver accepted an unsupported OUT destination")
	}
}

// TestKingbaseMySQLStoredProcedureMultipleResultSets 验证 MySQL 存储过程返回的多个结果集。
func TestKingbaseMySQLStoredProcedureMultipleResultSets(t *testing.T) {
	db := testutil.OpenTracked(t, kb.KbModeMySQL)
	t.Cleanup(func() { testutil.Close(t, db) })
	procedure := createMySQLTestProcedure(t, db, `()
BEGIN
    SELECT 1 AS result_no, 'first' AS result_value;
    SELECT 2 AS result_no, 'second' AS result_value;
END;`)
	rows, err := db.Raw("CALL " + procedure + "()").Rows()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close result sets: %v", err)
		}
	}()
	for i, want := range []string{"first", "second"} {
		if i > 0 && !rows.NextResultSet() {
			t.Fatalf("advance to result set %d: %v", i+1, rows.Err())
		}
		if !rows.Next() {
			t.Fatalf("result set %d unexpectedly empty: %v", i+1, rows.Err())
		}
		var (
			number int
			value  string
		)
		if err := rows.Scan(&number, &value); err != nil || number != i+1 || value != want {
			t.Fatalf("result set %d: got %d:%q error=%v, want %d:%q", i+1, number, value, err, i+1, want)
		}
		if rows.Next() || rows.Err() != nil {
			t.Fatalf("result set %d should contain a single row: %v", i+1, rows.Err())
		}
	}
	if rows.NextResultSet() || rows.Err() != nil {
		t.Fatalf("unexpected result set or read error after the second set: %v", rows.Err())
	}
}
