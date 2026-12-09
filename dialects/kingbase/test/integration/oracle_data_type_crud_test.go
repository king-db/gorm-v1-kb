//go:build kingbase_test
// +build kingbase_test

// oracle_data_type_crud_test.go 执行 Oracle 模式各数据类型默认映射与显式类型的 CRUD 验收。
package kingbase_test

import (
	"testing"

	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
)

// TestKingbaseOracleMode_DataTypeCRUD 验证 Oracle 模式各数据类型的默认映射和显式类型 CRUD。
func TestKingbaseOracleMode_DataTypeCRUD(t *testing.T) {
	db := openKBOracle(t)
	defer finishLoggedTest(t, db)
	runDataTypeCRUD(t, db, testutil.DefaultDataTypeCases(true))
	runDataTypeCRUD(t, db, testutil.OracleExplicitDataTypeCases())
}
