//go:build kingbase_test
// +build kingbase_test

// mysql_create_callbacks_test.go 验证 MySQL 创建回调的选择、SQL 跟踪、回填与错误回滚。
package kingbase_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

const mysqlPrimaryBackfillQuery = `^SELECT CASE WHEN EXISTS \( SELECT 1 FROM pg_catalog.pg_attribute WHERE attrelid = pg_catalog.to_regclass\(\?\) AND attname = \? AND attidentity = 'i' AND NOT attisdropped \) THEN last_insert_id\(\) END$`

type sqlTraceCapture struct {
	entries [][]interface{}
}

// Print 收集 GORM 输出的 SQL 跟踪日志。
func (capture *sqlTraceCapture) Print(values ...interface{}) {
	capture.entries = append(capture.entries, append([]interface{}(nil), values...))
}

// containsSQL 检查收集的 SQL 日志是否包含指定片段。
func (capture *sqlTraceCapture) containsSQL(fragment string) bool {
	for _, entry := range capture.entries {
		if len(entry) < 4 || entry[0] != "sql" {
			continue
		}
		if statement, ok := entry[3].(string); ok && strings.Contains(statement, fragment) {
			return true
		}
	}
	return false
}

// TestKingbaseAutoMySQLUsesMySQLCreateCallback 验证自动模式识别后使用 MySQL 创建回调。
func TestKingbaseAutoMySQLUsesMySQLCreateCallback(t *testing.T) {
	db, mock, close := openAutoMockGorm(t, "mysql")
	defer close()
	db.LogMode(false)
	type row struct {
		ID   int64 `gorm:"primary_key"`
		Name string
	}

	mock.ExpectBegin()
	mock.ExpectExec("^" + regexp.QuoteMeta("/* kingbase mysql insert ignore */ INSERT IGNORE INTO `events` (`name`) VALUES (?)") + "$").
		WithArgs("auto").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(mysqlPrimaryBackfillQuery).WithArgs(`"events"`, "id").
		WillReturnRows(sqlmock.NewRows([]string{"last_insert_id"}).AddRow(52))
	mock.ExpectCommit()

	created := row{Name: "auto"}
	if err := db.Table("events").Set("gorm:insert_modifier", "IGNORE").Create(&created).Error; err != nil || created.ID != 52 {
		t.Fatalf("auto MySQL callback: id=%d error=%v", created.ID, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestKingbaseMySQLInsertIgnoreSkipsNonAutoIncrementPrimaryKey 验证非自增主键不会读取会话 ID。
func TestKingbaseMySQLInsertIgnoreSkipsNonAutoIncrementPrimaryKey(t *testing.T) {
	db, mock, close := openMockGorm(t, testDialectKingbaseMySQL)
	defer close()
	db.LogMode(false)
	type row struct {
		ID   int64 `gorm:"primary_key;AUTO_INCREMENT:false"`
		Name string
	}

	mock.ExpectBegin()
	mock.ExpectExec("^" + regexp.QuoteMeta("/* kingbase mysql insert ignore */ INSERT IGNORE INTO `events` (`name`) VALUES (?)") + "$").
		WithArgs("business key").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	created := row{Name: "business key"}
	result := db.Table("events").Set("gorm:insert_modifier", "IGNORE").Create(&created)
	if result.Error != nil || result.RowsAffected != 1 || created.ID != 0 {
		t.Fatalf("INSERT IGNORE with non-auto-increment ID: id=%d rows=%d error=%v", created.ID, result.RowsAffected, result.Error)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestKingbaseMySQLInsertIgnoreEmitsSQLTrace 验证 INSERT IGNORE 输出 SQL 跟踪信息。
func TestKingbaseMySQLInsertIgnoreEmitsSQLTrace(t *testing.T) {
	db, mock, close := openMockGorm(t, testDialectKingbaseMySQL)
	defer close()
	capture := &sqlTraceCapture{}
	db.SetLogger(capture)
	db.LogMode(true)
	type row struct {
		Name string
	}

	mock.ExpectBegin()
	mock.ExpectExec("^" + regexp.QuoteMeta("/* kingbase mysql insert ignore */ INSERT IGNORE INTO `events` (`name`) VALUES (?)") + "$").
		WithArgs("logged").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	result := db.Table("events").Set("gorm:insert_modifier", "IGNORE").Create(&row{Name: "logged"})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("INSERT IGNORE trace path: rows=%d error=%v", result.RowsAffected, result.Error)
	}
	if !capture.containsSQL("INSERT IGNORE INTO `events`") {
		t.Fatalf("INSERT IGNORE SQL trace missing: %#v", capture.entries)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestKingbaseMySQLInsertIgnoreRetainsErrorsAndRollsBack 验证 INSERT IGNORE 保留错误并回滚事务。
func TestKingbaseMySQLInsertIgnoreRetainsErrorsAndRollsBack(t *testing.T) {
	for _, phase := range []string{"insert", "rows_affected", "id_lookup"} {
		t.Run(phase, func(t *testing.T) {
			db, mock, close := openMockGorm(t, testDialectKingbaseMySQL)
			defer close()
			db.LogMode(false)
			type row struct {
				ID   int64 `gorm:"primary_key"`
				Name string
			}
			failure := errors.New("original Kingbase failure")
			mock.ExpectBegin()
			insert := mock.ExpectExec("^" + regexp.QuoteMeta("/* kingbase mysql insert ignore */ INSERT IGNORE INTO `events` (`name`) VALUES (?)") + "$").WithArgs("a")
			if phase == "insert" {
				insert.WillReturnError(failure)
			} else if phase == "rows_affected" {
				insert.WillReturnResult(sqlmock.NewErrorResult(failure))
			} else {
				insert.WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery(mysqlPrimaryBackfillQuery).WithArgs(`"events"`, "id").WillReturnError(failure)
			}
			mock.ExpectRollback()
			if err := db.Table("events").Set("gorm:insert_modifier", "IGNORE").Create(&row{Name: "a"}).Error; err != failure {
				t.Fatalf("original error was lost: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestKingbaseMySQLNormalCreateBackfillsNonFirstPrimaryKey 验证普通 Create 回填非首列主键。
func TestKingbaseMySQLNormalCreateBackfillsNonFirstPrimaryKey(t *testing.T) {
	db, mock, close := openMockGorm(t, testDialectKingbaseMySQL)
	defer close()
	db.LogMode(false)
	type row struct {
		Name string
		ID   int64 `gorm:"primary_key"`
	}

	mock.ExpectBegin()
	mock.ExpectExec("^" + regexp.QuoteMeta("INSERT INTO `events` (`name`) VALUES (?)") + "$").
		WithArgs("a").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(mysqlPrimaryBackfillQuery).WithArgs(`"events"`, "id").
		WillReturnRows(sqlmock.NewRows([]string{"last_insert_id"}).AddRow(41))
	mock.ExpectCommit()

	created := row{Name: "a"}
	result := db.Table("events").Create(&created)
	if result.Error != nil || result.RowsAffected != 1 || created.ID != 41 {
		t.Fatalf("normal Create fallback: id=%d rows=%d error=%v", created.ID, result.RowsAffected, result.Error)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestKingbaseMySQLNormalCreatePointerPrimaryKey 验证 nil 主键的兜底回填和显式指针值的保留。
func TestKingbaseMySQLNormalCreatePointerPrimaryKey(t *testing.T) {
	type row struct {
		Name string
		ID   *int64 `gorm:"primary_key"`
	}
	zero := int64(0)
	for _, tt := range []struct {
		name      string
		initialID *int64
		driverID  int64
		sessionID int64
		wantID    int64
	}{
		{name: "falls back on zero from driver", sessionID: 41, wantID: 41},
		{name: "keeps valid driver ID", driverID: 42, wantID: 42},
		{name: "keeps explicit pointer to zero", initialID: &zero},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, close := openMockGorm(t, testDialectKingbaseMySQL)
			defer close()
			db.LogMode(false)
			mock.ExpectBegin()
			if tt.initialID == nil {
				mock.ExpectExec("^" + regexp.QuoteMeta("INSERT INTO `events` (`name`) VALUES (?)") + "$").
					WithArgs("a").WillReturnResult(sqlmock.NewResult(tt.driverID, 1))
			} else {
				mock.ExpectExec("^"+regexp.QuoteMeta("INSERT INTO `events` (`name`,`id`) VALUES (?,?)")+"$").
					WithArgs("a", *tt.initialID).WillReturnResult(sqlmock.NewResult(tt.driverID, 1))
			}
			if tt.sessionID != 0 {
				mock.ExpectQuery(mysqlPrimaryBackfillQuery).WithArgs(`"events"`, "id").
					WillReturnRows(sqlmock.NewRows([]string{"last_insert_id"}).AddRow(tt.sessionID))
			}
			mock.ExpectCommit()

			created := row{Name: "a", ID: tt.initialID}
			result := db.Table("events").Create(&created)
			if result.Error != nil || result.RowsAffected != 1 {
				t.Fatalf("normal Create: rows=%d error=%v", result.RowsAffected, result.Error)
			}
			if created.ID == nil {
				t.Fatal("normal Create left pointer primary key nil")
			}
			if *created.ID != tt.wantID {
				t.Fatalf("primary key = %d, want %d", *created.ID, tt.wantID)
			}
			if tt.initialID != nil && created.ID != tt.initialID {
				t.Fatal("normal Create replaced an explicit primary key pointer")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestKingbaseMySQLNormalCreateRetainsFallbackError 验证普通 Create 保留主键回填备用查询的错误。
func TestKingbaseMySQLNormalCreateRetainsFallbackError(t *testing.T) {
	db, mock, close := openMockGorm(t, testDialectKingbaseMySQL)
	defer close()
	db.LogMode(false)
	type row struct {
		Name string
		ID   int64 `gorm:"primary_key"`
	}
	failure := errors.New("last_insert_id lookup failed")

	mock.ExpectBegin()
	mock.ExpectExec("^" + regexp.QuoteMeta("INSERT INTO `events` (`name`) VALUES (?)") + "$").
		WithArgs("a").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(mysqlPrimaryBackfillQuery).WithArgs(`"events"`, "id").WillReturnError(failure)
	mock.ExpectRollback()

	created := row{Name: "a"}
	if err := db.Table("events").Create(&created).Error; err != failure {
		t.Fatalf("fallback error was lost: %v", err)
	}
	if created.ID != 0 {
		t.Fatalf("failed fallback changed primary key: %d", created.ID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestKingbaseMySQLNormalCreateKeepsDriverLastInsertID 验证普通 Create 优先保留驱动返回的 LastInsertId。
func TestKingbaseMySQLNormalCreateKeepsDriverLastInsertID(t *testing.T) {
	db, mock, close := openMockGorm(t, testDialectKingbaseMySQL)
	defer close()
	db.LogMode(false)
	type row struct {
		ID   int64 `gorm:"primary_key"`
		Name string
	}

	mock.ExpectBegin()
	mock.ExpectExec("^" + regexp.QuoteMeta("INSERT INTO `events` (`name`) VALUES (?)") + "$").
		WithArgs("a").
		WillReturnResult(sqlmock.NewResult(42, 1))
	mock.ExpectCommit()

	created := row{Name: "a"}
	if err := db.Table("events").Create(&created).Error; err != nil || created.ID != 42 {
		t.Fatalf("driver LastInsertId path changed: id=%d error=%v", created.ID, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestKingbaseMySQLNormalCreateSkipsNonAutoIncrementFallback(t *testing.T) {
	db, mock, close := openMockGorm(t, testDialectKingbaseMySQL)
	defer close()
	db.LogMode(false)
	type row struct {
		Name string
		ID   int64 `gorm:"primary_key;type:bigint"`
	}

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO `app`.`events` (`name`) VALUES (?)")).
		WithArgs("new").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(mysqlPrimaryBackfillQuery).WithArgs(`"app"."events"`, "id").
		WillReturnRows(sqlmock.NewRows([]string{"last_insert_id"}).AddRow(nil))
	mock.ExpectCommit()

	created := row{Name: "new"}
	result := db.Table("app.events").Create(&created)
	if result.Error != nil || result.RowsAffected != 1 || created.ID != 0 {
		t.Fatalf("non-auto-increment fallback: id=%d rows=%d error=%v", created.ID, result.RowsAffected, result.Error)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
