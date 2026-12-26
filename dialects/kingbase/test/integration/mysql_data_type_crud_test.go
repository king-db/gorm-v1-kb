//go:build kingbase_test
// +build kingbase_test

// mysql_data_type_crud_test.go 执行 MySQL 模式各数据类型默认映射与显式类型的 CRUD 验收。
package kingbase_test

import (
	"testing"

	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
)

// TestKingbaseMySQLMode_DataTypeCRUD 验证 MySQL 模式各数据类型的默认映射和显式类型 CRUD。
func TestKingbaseMySQLMode_DataTypeCRUD(t *testing.T) {
	db := openKBMySQL(t)
	defer finishLoggedTest(t, db)
	runDataTypeCRUD(t, db, testutil.DefaultDataTypeCases(false))
	runDataTypeCRUD(t, db, testutil.MySQLExplicitDataTypeCases())
}
