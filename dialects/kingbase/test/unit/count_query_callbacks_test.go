//go:build kingbase_test
// +build kingbase_test

// count_query_callbacks_test.go 验证派生表计数回调保留过滤条件和原始错误。
package kingbase_test

import (
	"errors"
	"regexp"
	"testing"
	"time"
)

// TestKingbaseDerivedCountKeepsFiltersAndOriginalError 验证派生表计数保留过滤条件和原始错误。
func TestKingbaseDerivedCountKeepsFiltersAndOriginalError(t *testing.T) {
	for _, dialect := range []string{testDialectKingbaseMySQL, testDialectKingbaseOracle} {
		t.Run(dialect, func(t *testing.T) {
			db, mock, close := openMockGorm(t, dialect)
			defer close()
			db.LogMode(false)
			type row struct {
				ID        int64
				Category  string
				DeletedAt *time.Time
			}
			failure := errors.New("database rejected grouped count")
			table := db.Dialect().Quote("events")
			deleted := db.Dialect().Quote("deleted_at")
			bindVar := "?"
			if dialect == testDialectKingbaseOracle {
				bindVar = ":2"
			}
			query := "^" + regexp.QuoteMeta("SELECT count(*) FROM ( SELECT category FROM "+table) + ".*" + regexp.QuoteMeta(table+"."+deleted+" IS NULL") + ".*" + regexp.QuoteMeta("GROUP BY category HAVING (COUNT(*) > "+bindVar+") ) AS count_table") + "$"
			mock.ExpectQuery(query).WithArgs("a", 1).WillReturnError(failure)
			var count int
			err := db.Table("events").Model(&row{}).Where("category = ?", "a").Select("category").Group("category").Having("COUNT(*) > ?", 1).Count(&count).Error
			if err != failure {
				t.Fatalf("original count error was lost: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
