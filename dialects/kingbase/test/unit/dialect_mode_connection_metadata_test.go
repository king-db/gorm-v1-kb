//go:build kingbase_test
// +build kingbase_test

// dialect_mode_connection_metadata_test.go 离线验证模式识别、公开连接入口、元数据保护及方言公共边界。
package kingbase_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jinzhu/gorm"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
)

type metadataTrackingModel struct {
	ID   uint `gorm:"primary_key"`
	Name string
}

const (
	testDialectKingbaseMySQL  = "kingbase-mysql"
	testDialectKingbaseOracle = "kingbase-oracle"
)

// TestKingbaseAutoDialectSelectsDatabaseMode 验证自动方言按实例模式选择引用和分页规则。
func TestKingbaseAutoDialectSelectsDatabaseMode(t *testing.T) {
	for _, tt := range []struct {
		mode       string
		wantName   string
		wantQuote  string
		wantPaging string
	}{
		{mode: "MySQL", wantName: testDialectKingbaseMySQL, wantQuote: "`Order`", wantPaging: " LIMIT 1"},
		{mode: "oracle", wantName: testDialectKingbaseOracle, wantQuote: `"Order"`, wantPaging: " FETCH FIRST 1 ROWS ONLY"},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow(tt.mode))

			db, err := gorm.Open("kingbase", sqlDB)
			if err != nil {
				t.Fatalf("open auto dialect: %v", err)
			}
			if got := db.Dialect().GetName(); got != tt.wantName {
				t.Fatalf("selected dialect=%q, want %q", got, tt.wantName)
			}
			if got := db.New().Dialect().GetName(); got != tt.wantName {
				t.Fatalf("cloned dialect=%q, want %q", got, tt.wantName)
			}
			if got := db.Dialect().Quote("Order"); got != tt.wantQuote {
				t.Fatalf("quoted identifier=%q, want %q", got, tt.wantQuote)
			}
			if got, err := db.Dialect().LimitAndOffsetSQL(1, nil); err != nil || got != tt.wantPaging {
				t.Fatalf("pagination=%q error=%v, want %q", got, err, tt.wantPaging)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestKingbaseOpenSelectsDatabaseMode 验证公开 Open 入口选择实例模式并保留底层连接。
func TestKingbaseOpenSelectsDatabaseMode(t *testing.T) {
	for _, tt := range []struct {
		mode     string
		wantName string
	}{
		{mode: "MySQL", wantName: testDialectKingbaseMySQL},
		{mode: "oracle", wantName: testDialectKingbaseOracle},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow(tt.mode))
			mock.ExpectClose()

			db, err := kb.Open(sqlDB)
			if err != nil {
				t.Fatalf("open Kingbase dialect: %v", err)
			}
			if underlying, err := kb.SQLDB(db); err != nil || underlying != sqlDB {
				t.Fatalf("underlying SQL DB=%v error=%v, want original connection", underlying, err)
			}
			if db.CommonDB() != sqlDB || db.New().DB() != sqlDB {
				t.Fatal("business sessions should use the original *sql.DB directly")
			}
			if got := db.Dialect().GetName(); got != tt.wantName {
				t.Fatalf("selected dialect=%q, want %q", got, tt.wantName)
			}
			if err := db.Close(); err != nil {
				t.Fatalf("close Kingbase dialect: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestKingbaseOpenReturnsUnregisteredDriverError 验证两个入口都能返回原始的驱动注册错误。
func TestKingbaseOpenReturnsUnregisteredDriverError(t *testing.T) {
	const driver = "kb_unregistered_test_driver"
	for _, tt := range []struct {
		name string
		open func() (*gorm.DB, error)
	}{
		{"gorm.Open", func() (*gorm.DB, error) { return gorm.Open(kb.DialectKingbase, driver, "unused") }},
		{"kingbase.Open", func() (*gorm.DB, error) { return kb.Open(driver, "unused") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.open()
			if err == nil || !strings.Contains(err.Error(), `unknown driver "`+driver+`"`) {
				t.Fatalf("open error=%v, want unknown driver %q", err, driver)
			}
		})
	}
}

// TestKingbaseOpenRejectsTypedNilConnection 验证空连接指针在查询或关闭前被拒绝。
func TestKingbaseOpenRejectsTypedNilConnection(t *testing.T) {
	type wrappedConnection struct{ gorm.SQLCommon }
	var pool *sql.DB
	var wrapped *wrappedConnection
	for _, tt := range []struct {
		name       string
		connection gorm.SQLCommon
	}{
		{"sql.DB", pool},
		{"custom SQLCommon", wrapped},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db, err := kb.Open(tt.connection)
			if db != nil || err == nil || !strings.Contains(err.Error(), "database connection is nil") {
				t.Fatalf("open returned db=%v, error=%v, want a nil connection error", db, err)
			}
		})
	}
}

// TestKingbaseAutoDialectRejectsUnreadableOrUnknownMode 验证模式读取失败或未知模式时保留初始化错误。
func TestKingbaseAutoDialectRejectsUnreadableOrUnknownMode(t *testing.T) {
	for _, tt := range []struct {
		name string
		rows *sqlmock.Rows
		err  error
		want string
	}{
		{name: "query error", err: errors.New("mode query failed"), want: "read database_mode"},
		{name: "unknown mode", rows: sqlmock.NewRows([]string{"database_mode"}).AddRow("postgres"), want: "unsupported database_mode"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			expectation := mock.ExpectQuery("^SHOW database_mode$")
			if tt.err != nil {
				expectation.WillReturnError(tt.err)
			} else {
				expectation.WillReturnRows(tt.rows)
			}

			db, err := gorm.Open("kingbase", sqlDB)
			if err != nil {
				t.Fatalf("gorm open returned an unrelated error: %v", err)
			}
			initializer, ok := db.Dialect().(interface{ DialectInitializationError() error })
			if !ok {
				t.Fatal("auto dialect does not expose its initialization result")
			}
			if err := initializer.DialectInitializationError(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("initialization error=%v, want message containing %q", err, tt.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestKingbaseOpenKeepsExternalPoolOnInitializationFailure 验证初始化失败后调用方仍可使用连接池。
func TestKingbaseOpenKeepsExternalPoolOnInitializationFailure(t *testing.T) {
	for _, tt := range []struct {
		name string
		rows *sqlmock.Rows
		err  error
		want string
	}{
		{name: "query error", err: errors.New("mode query failed"), want: "read database_mode"},
		{name: "unknown mode", rows: sqlmock.NewRows([]string{"database_mode"}).AddRow("postgres"), want: "unsupported database_mode"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			expectation := mock.ExpectQuery("^SHOW database_mode$")
			if tt.err != nil {
				expectation.WillReturnError(tt.err)
			} else {
				expectation.WillReturnRows(tt.rows)
			}
			mock.ExpectQuery("^SELECT 1$").WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(1))
			mock.ExpectClose()

			db, err := kb.Open(sqlDB)
			if db != nil {
				t.Fatal("failed Kingbase initialization returned a non-nil database")
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("open error=%v, want message containing %q", err, tt.want)
			}
			var value int
			if err := sqlDB.QueryRow("SELECT 1").Scan(&value); err != nil || value != 1 {
				t.Fatalf("caller pool is unusable after Open failed: value=%d error=%v", value, err)
			}
			if err := sqlDB.Close(); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestKingbaseOpenClosesOwnedPoolOnInitializationFailure 验证 Open 会清理通过 DSN 创建的连接池。
func TestKingbaseOpenClosesOwnedPoolOnInitializationFailure(t *testing.T) {
	dsn := t.Name()
	base, mock, err := sqlmock.NewWithDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		mock.ExpectClose()
		if err := base.Close(); err != nil {
			t.Errorf("close mock setup pool: %v", err)
		}
	}()
	// sqlmock registers this DSN. Open uses it to create a second *sql.DB owned by Kingbase.
	mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow("postgres"))
	mock.ExpectClose()
	db, err := kb.Open("sqlmock", dsn)
	if db != nil || err == nil || !strings.Contains(err.Error(), "unsupported database_mode") {
		t.Fatalf("Open returned db=%v error=%v, want initialization error", db, err)
	}
	// Check before closing the setup pool, so only Open can satisfy the close expectation.
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestKingbaseOpenLeavesFailedExternalTransactionToCaller 验证外部事务由调用方结束。
func TestKingbaseOpenLeavesFailedExternalTransactionToCaller(t *testing.T) {
	pool, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	mock.ExpectBegin()
	tx, err := pool.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow("postgres"))
	db, err := kb.Open(tx)
	if db != nil || err == nil || err.Error() != `kingbase: unsupported database_mode "postgres"` {
		t.Fatalf("Open returned db=%v error=%v, want the initialization error", db, err)
	}
	mock.ExpectRollback()
	if err := tx.Rollback(); err != nil {
		t.Fatalf("caller rollback: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestKingbaseAutoMigrateIsolatesMetadataFailure 验证失败的迁移拦截 DDL，普通写入和重试仍可成功。
func TestKingbaseAutoMigrateIsolatesMetadataFailure(t *testing.T) {
	for _, mode := range []string{"mysql", "oracle"} {
		t.Run(mode, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow(mode))
			pool := &migrationTestPool{DB: sqlDB}
			db, err := kb.Open(pool)
			if err != nil {
				t.Fatalf("open Kingbase dialect: %v", err)
			}

			metadataErr := errors.New("metadata permission denied")
			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.tables").WillReturnError(metadataErr)
			target := db.Table("metadata_tracking_rows")
			if err := kb.AutoMigrate(target, &metadataTrackingModel{}); err != metadataErr {
				t.Fatalf("AutoMigrate error=%v, want original metadata error %v", err, metadataErr)
			}
			if pool.execCount != 0 {
				t.Fatalf("failed migration sent %d DDL calls to the underlying connection", pool.execCount)
			}
			expectMetadataTestInsert(mock, mode)
			if err := db.New().Table("business_rows").Create(&metadataTrackingModel{Name: "ok"}).Error; err != nil {
				t.Fatalf("create after failed migration: %v", err)
			}

			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.tables").WithArgs("metadata_tracking_rows").
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectExec("^CREATE TABLE").WillReturnResult(sqlmock.NewResult(0, 0))
			if err := kb.AutoMigrate(target, &metadataTrackingModel{}); err != nil {
				t.Fatalf("retry migration: %v", err)
			}

			mock.ExpectClose()
			if err := db.Close(); err != nil {
				t.Fatalf("close Kingbase dialect: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestKingbaseAutoMigrateAllowsDDLWhenMetadataSaysMissing 验证缺表时使用指定表和表选项建表。
func TestKingbaseAutoMigrateAllowsDDLWhenMetadataSaysMissing(t *testing.T) {
	for _, mode := range []string{"mysql", "oracle"} {
		t.Run(mode, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow(mode))
			db, err := kb.Open(sqlDB)
			if err != nil {
				t.Fatalf("open Kingbase dialect: %v", err)
			}

			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.tables").WithArgs("metadata_tracking_rows").
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectExec("^CREATE TABLE.*metadata_tracking_rows.* /\\* table options \\*/$").WillReturnResult(sqlmock.NewResult(0, 0))
			target := db.Table("metadata_tracking_rows").Set("gorm:table_options", "/* table options */")
			if err := kb.AutoMigrate(target, &metadataTrackingModel{}); err != nil {
				t.Fatalf("AutoMigrate missing table: %v", err)
			}

			mock.ExpectClose()
			if err := db.Close(); err != nil {
				t.Fatalf("close Kingbase dialect: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestKingbaseMetadataErrorUnavailableOnBusinessSession 验证普通连接不安装元数据观察器。
func TestKingbaseMetadataErrorUnavailableOnBusinessSession(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow("mysql"))
	db, err := kb.Open(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := kb.MetadataError(db); err != kb.ErrMetadataTrackingUnavailable {
		t.Fatalf("MetadataError=%v, want ErrMetadataTrackingUnavailable", err)
	}
}

type migrationTestPool struct {
	*sql.DB
	execCount   int
	beforeQuery func(string, []interface{})
}

func (pool *migrationTestPool) Exec(query string, args ...interface{}) (sql.Result, error) {
	pool.execCount++
	return pool.DB.Exec(query, args...)
}

func (pool *migrationTestPool) QueryRow(query string, args ...interface{}) *sql.Row {
	if pool.beforeQuery != nil {
		pool.beforeQuery(query, args)
	}
	return pool.DB.QueryRow(query, args...)
}

func expectMetadataTestInsert(mock sqlmock.Sqlmock, mode string) {
	mock.ExpectBegin()
	if mode == "oracle" {
		mock.ExpectQuery(`^INSERT INTO "business_rows" .*RETURNING`).WithArgs("ok").
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	} else {
		mock.ExpectExec("^INSERT INTO `business_rows`").WithArgs("ok").WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectCommit()
}

// TestKingbaseAutoMigrateDoesNotBlockConcurrentWrite 在失败迁移仍在运行时验证独立写入和迁移。
func TestKingbaseAutoMigrateDoesNotBlockConcurrentWrite(t *testing.T) {
	for _, mode := range []string{"mysql", "oracle"} {
		t.Run(mode, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			queryReached := make(chan struct{})
			resumeQuery := make(chan struct{})
			pool := &migrationTestPool{
				DB: sqlDB,
				beforeQuery: func(query string, args []interface{}) {
					if strings.Contains(query, "information_schema.columns") && len(args) == 2 &&
						args[0] == "failed_rows" && args[1] == "name" {
						close(queryReached)
						<-resumeQuery
					}
				},
			}
			mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow(mode))
			db, err := kb.Open(pool)
			if err != nil {
				t.Fatal(err)
			}
			metadataErr := errors.New("column lookup failed")
			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.tables").WithArgs("failed_rows").
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.columns").WithArgs("failed_rows", "id").WillReturnError(metadataErr)
			expectMetadataTestInsert(mock, mode)
			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.tables").WithArgs("independent_rows").
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectExec("^CREATE TABLE.*independent_rows").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.columns").WithArgs("failed_rows", "name").
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

			migrationDone := make(chan error, 1)
			go func() {
				migrationDone <- kb.AutoMigrate(db.Table("failed_rows"), &metadataTrackingModel{})
			}()
			select {
			case <-queryReached:
			case err := <-migrationDone:
				t.Fatalf("migration ended before the second column query: %v", err)
			case <-time.After(5 * time.Second):
				close(resumeQuery)
				t.Fatal("migration did not reach the second column query")
			}
			writeErr := db.New().Table("business_rows").Create(&metadataTrackingModel{Name: "ok"}).Error
			otherErr := kb.AutoMigrate(db.Table("independent_rows"), &metadataTrackingModel{})
			close(resumeQuery)
			if err := <-migrationDone; err != metadataErr {
				t.Errorf("AutoMigrate error=%v, want original metadata error %v", err, metadataErr)
			}
			if pool.execCount != 1 {
				t.Errorf("underlying connection received %d DDL calls, want only the independent CREATE TABLE", pool.execCount)
			}
			if writeErr != nil || otherErr != nil {
				t.Errorf("concurrent write error=%v, independent migration error=%v", writeErr, otherErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestKingbaseAutoMigrateUsesCallerTransaction 验证迁移复用调用方事务并返回原始查询错误。
func TestKingbaseAutoMigrateUsesCallerTransaction(t *testing.T) {
	for _, mode := range []string{"mysql", "oracle"} {
		t.Run(mode, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			// The transaction owns the pool's only connection until the caller rolls back.
			sqlDB.SetMaxOpenConns(1)
			mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow(mode))
			db, err := kb.Open(sqlDB)
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.tables").WithArgs("tx_rows").
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectExec("^CREATE TABLE.*tx_rows").WillReturnResult(sqlmock.NewResult(0, 0))
			metadataErr := errors.New("transaction catalog lookup failed")
			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.tables").WithArgs("tx_rows").WillReturnError(metadataErr)
			mock.ExpectRollback()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			tx := db.BeginTx(ctx, nil)
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			if err := kb.AutoMigrate(tx.Table("tx_rows"), &metadataTrackingModel{}); err != nil {
				t.Fatalf("create table inside caller transaction: %v", err)
			}
			if err := kb.AutoMigrate(tx.Table("tx_rows"), &metadataTrackingModel{}); err != metadataErr {
				t.Fatalf("transaction migration error=%v, want %v", err, metadataErr)
			}
			if err := tx.Rollback().Error; err != nil {
				t.Fatalf("caller rollback: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// openMockGorm 建立指定方言的 sqlmock 会话并返回清理函数。
func openMockGorm(t *testing.T, dialect string) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	db, err := gorm.Open(dialect, sqlDB)
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("open gorm: %v", err)
	}
	return db, mock, func() {
		_ = db.Close()
	}
}

// openAutoMockGorm 模拟实例模式查询并建立自动识别模式的会话。
func openAutoMockGorm(t *testing.T, mode string) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	mock.ExpectQuery("^SHOW database_mode$").WillReturnRows(sqlmock.NewRows([]string{"database_mode"}).AddRow(mode))
	db, err := gorm.Open("kingbase", sqlDB)
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("open auto gorm: %v", err)
	}
	return db, mock, func() {
		_ = db.Close()
	}
}

// fieldType 获取模型指定字段经方言映射后的类型声明。
func fieldType(t *testing.T, db *gorm.DB, model interface{}, name string) string {
	t.Helper()
	for _, field := range db.NewScope(model).GetModelStruct().StructFields {
		if field.Name == name {
			return strings.ToLower(db.Dialect().DataTypeOf(field))
		}
	}
	t.Fatalf("field %s not found", name)
	return ""
}

// TestKingbaseIdentifierBoundaryHelpers 验证标识符解析、引用及名称生成的边界输入。
func TestKingbaseIdentifierBoundaryHelpers(t *testing.T) {
	dialect := kb.NewKingbaseDialect(kb.KbModeOracle)
	for _, test := range []struct{ input, want string }{
		{"  `APP`  ", "APP"}, {"[Order]", "Order"},
		{`"order""detail"`, `order"detail`}, {"`order``detail`", "order`detail"},
		{"]unbalanced[", "]unbalanced["},
	} {
		want := `"` + strings.ReplaceAll(test.want, `"`, `""`) + `"`
		if got := dialect.Quote(test.input); got != want {
			t.Errorf("Quote(%q)=%q, want %q", test.input, got, want)
		}
	}
	db, mock, close := openMockGorm(t, testDialectKingbaseMySQL)
	defer close()
	for _, test := range []struct{ input, schema, name string }{
		{" APP.Order ", "APP", "Order"}, {"`APP`.`Order`", "APP", "Order"}, {"users", "", "users"},
	} {
		if test.schema == "" {
			mock.ExpectQuery("^" + regexp.QuoteMeta("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = ?") + "$").WithArgs(test.name).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		} else {
			mock.ExpectQuery("^"+regexp.QuoteMeta("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ? AND table_name = ?")+"$").WithArgs(test.schema, test.name).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		}
		if !db.Dialect().HasTable(test.input) {
			t.Errorf("HasTable(%q) did not preserve schema/name", test.input)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if got, want := dialect.Quote("APP.Order"), `"APP.Order"`; got != want {
		t.Fatalf("single identifier: got %q, want %q", got, want)
	}
	oracle, omock, oclose := openMockGorm(t, testDialectKingbaseOracle)
	defer oclose()
	omock.ExpectExec("^" + regexp.QuoteMeta(`ALTER TABLE "APP"."Order" MODIFY "name" varchar2(32)`) + "$").WillReturnResult(sqlmock.NewResult(0, 0))
	if err := oracle.Table(`"APP"."Order"`).ModifyColumn("name", "varchar2(32)").Error; err != nil {
		t.Fatal(err)
	}
	if err := omock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestKingbaseDialectPaginationBoundaryValues 验证各模式分页参数的边界值。
func TestKingbaseDialectPaginationBoundaryValues(t *testing.T) {
	tests := []struct {
		name    string
		dialect gorm.Dialect
		limit   interface{}
		offset  interface{}
		want    string
	}{
		{name: "mysql zero limit", dialect: kb.NewKingbaseDialect(kb.KbModeMySQL), limit: 0, want: " LIMIT 0"},
		{name: "mysql zero limit and offset", dialect: kb.NewKingbaseDialect(kb.KbModeMySQL), limit: 0, offset: 0, want: " LIMIT 0 OFFSET 0"},
		{name: "mysql offset without limit", dialect: kb.NewKingbaseDialect(kb.KbModeMySQL), offset: 10, want: " OFFSET 10"},
		{name: "mysql negative limit retains offset", dialect: kb.NewKingbaseDialect(kb.KbModeMySQL), limit: -1, offset: 10, want: " OFFSET 10"},
		{name: "oracle zero limit", dialect: kb.NewKingbaseDialect(kb.KbModeOracle), limit: 0, want: " FETCH FIRST 0 ROWS ONLY"},
		{name: "oracle zero offset", dialect: kb.NewKingbaseDialect(kb.KbModeOracle), offset: 0, want: " OFFSET 0 ROWS"},
		{name: "oracle zero limit and offset", dialect: kb.NewKingbaseDialect(kb.KbModeOracle), limit: 0, offset: 0, want: " OFFSET 0 ROWS FETCH NEXT 0 ROWS ONLY"},
		{name: "oracle negative limit with offset", dialect: kb.NewKingbaseDialect(kb.KbModeOracle), limit: -1, offset: 0, want: " OFFSET 0 ROWS"},
		{name: "oracle limit with negative offset", dialect: kb.NewKingbaseDialect(kb.KbModeOracle), limit: 0, offset: -1, want: " FETCH FIRST 0 ROWS ONLY"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.dialect.LimitAndOffsetSQL(tt.limit, tt.offset)
			if err != nil {
				t.Fatalf("LimitAndOffsetSQL returned error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("pagination mismatch: got %q, want %q", got, tt.want)
			}
		})
	}

	for _, tt := range []struct {
		name    string
		dialect gorm.Dialect
		limit   interface{}
		offset  interface{}
	}{
		{name: "mysql fractional limit", dialect: kb.NewKingbaseDialect(kb.KbModeMySQL), limit: "1.5"},
		{name: "mysql bool offset", dialect: kb.NewKingbaseDialect(kb.KbModeMySQL), limit: 1, offset: true},
		{name: "mysql invalid offset without limit", dialect: kb.NewKingbaseDialect(kb.KbModeMySQL), offset: "invalid"},
		{name: "mysql overflow offset", dialect: kb.NewKingbaseDialect(kb.KbModeMySQL), offset: "9223372036854775808"},
		{name: "oracle fractional limit", dialect: kb.NewKingbaseDialect(kb.KbModeOracle), limit: "1.5"},
		{name: "oracle overflow offset", dialect: kb.NewKingbaseDialect(kb.KbModeOracle), offset: "9223372036854775808"},
		{name: "oracle underflow limit", dialect: kb.NewKingbaseDialect(kb.KbModeOracle), limit: "-9223372036854775809"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.dialect.LimitAndOffsetSQL(tt.limit, tt.offset); err == nil {
				t.Fatal("expected invalid pagination value to return an error")
			}
		})
	}
}

// TestKingbaseMetadataNoConnectionIsSafeAtBoundary 验证无连接时元数据方法的边界行为。
func TestKingbaseMetadataNoConnectionIsSafeAtBoundary(t *testing.T) {
	for _, dialect := range []gorm.Dialect{
		kb.NewKingbaseDialect(kb.KbModeMySQL),
		kb.NewKingbaseDialect(kb.KbModeOracle),
	} {
		if dialect.HasTable("APP.users") || dialect.HasColumn("APP.users", "id") ||
			dialect.HasIndex("APP.users", "idx_users") || dialect.HasForeignKey("APP.users", "fk_users") {
			t.Fatalf("metadata lookup without a DB unexpectedly succeeded for %s", dialect.GetName())
		}
		if got := dialect.CurrentDatabase(); got != "" {
			t.Fatalf("CurrentDatabase without a DB = %q, want empty", got)
		}
		if err := dialect.RemoveIndex("APP.users", "idx_users"); err != sql.ErrConnDone {
			t.Fatalf("RemoveIndex without a DB = %v, want sql.ErrConnDone", err)
		}
		if err := dialect.ModifyColumn("APP.users", "name", "varchar(32)"); err != sql.ErrConnDone {
			t.Fatalf("ModifyColumn without a DB = %v, want sql.ErrConnDone", err)
		}
	}
}

// TestNewKingbaseDialectInitializesMode 验证构造方言时初始化指定数据库模式。
func TestNewKingbaseDialectInitializesMode(t *testing.T) {
	tests := []struct {
		mode kb.KbMode
		want string
	}{
		{mode: kb.KbModeMySQL, want: testDialectKingbaseMySQL},
		{mode: kb.KbModeOracle, want: testDialectKingbaseOracle},
	}
	for _, tt := range tests {
		if got := kb.NewKingbaseDialect(tt.mode).GetName(); got != tt.want {
			t.Errorf("mode %q returned dialect %q, want %q", tt.mode, got, tt.want)
		}
	}
}

// TestNewKingbaseDialectRejectsUnsupportedMode 验证方言构造拒绝不支持的模式。
func TestNewKingbaseDialectRejectsUnsupportedMode(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("unsupported mode should panic")
		}
	}()

	kb.NewKingbaseDialect(kb.KbMode("unsupported"))
}

// definitionType 通过公开 Dialect API 传入原始定义。
func definitionType(dialect gorm.Dialect, definition, column string) string {
	return dialect.DataTypeOf(&gorm.StructField{
		Name: "Value", DBName: column, IsNormal: true,
		Struct:      reflect.StructField{Name: "Value", Type: reflect.TypeOf(int64(0))},
		TagSettings: map[string]string{"TYPE": definition},
	})
}
