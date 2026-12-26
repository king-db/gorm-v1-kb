//go:build kingbase_test
// +build kingbase_test

// mysql_insert_ignore_adapter_test.go 验证 MySQL INSERT IGNORE 的回填、Hook、冲突及事务行为。
package kingbase_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	kb "github.com/jinzhu/gorm/dialects/kingbase"
	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
)

type mysqlIgnoreAdapterRow struct {
	ID          int64 `gorm:"primary_key"`
	Email       string
	Note        string `gorm:"default:'READY'"`
	Omitted     string
	BeforeCalls int `gorm:"-"`
	AfterCalls  int `gorm:"-"`
}

// BeforeCreate 记录 INSERT IGNORE 创建前 Hook 的调用次数。
func (r *mysqlIgnoreAdapterRow) BeforeCreate() error { r.BeforeCalls++; return nil }

// AfterCreate 记录 INSERT IGNORE 创建后 Hook 的调用次数。
func (r *mysqlIgnoreAdapterRow) AfterCreate() error { r.AfterCalls++; return nil }

// TestKingbaseMySQLMode_InsertIgnoreAdapter 验证 INSERT IGNORE 的冲突忽略、主键回填和 Hook 行为。
// 事务独占全新 schema 中的全部对象，并在结束时统一回滚；同时验证忽略重复记录和
// 成功插入后的生成主键回填。
func TestKingbaseMySQLMode_InsertIgnoreAdapter(t *testing.T) {
	db := testutil.OpenLogged(t, kb.KbModeMySQL)
	defer testutil.Close(t, db)

	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	schema := fmt.Sprintf("kb_ignore_%d", time.Now().UnixNano())
	if err := tx.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("SET LOCAL search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	const table = "kb_ignore_items"
	if err := tx.Exec("CREATE TABLE " + table + " (id BIGINT AUTO_INCREMENT PRIMARY KEY, email VARCHAR(80) NOT NULL UNIQUE, note VARCHAR(32) DEFAULT 'READY', omitted VARCHAR(32) DEFAULT 'OMITTED')").Error; err != nil {
		t.Fatal(err)
	}

	first := mysqlIgnoreAdapterRow{Email: "first"}
	if err := tx.Table(table).Create(&first).Error; err != nil || first.ID <= 0 {
		t.Fatalf("normal Create: id=%d error=%v", first.ID, err)
	}
	driverLog := testutil.DriverLogFor(db)
	if driverLog == nil {
		t.Fatal("INSERT IGNORE driver compatibility test requires driver logging")
	}
	ignoreLogStart := driverLog.Snapshot()

	duplicate := mysqlIgnoreAdapterRow{Email: first.Email}
	ignored := tx.Table(table).Set("gorm:insert_modifier", "IGNORE").Create(&duplicate)
	if ignored.Error != nil || ignored.RowsAffected != 0 || duplicate.ID != 0 {
		t.Fatalf("ignored duplicate: id=%d rows=%d error=%v", duplicate.ID, ignored.RowsAffected, ignored.Error)
	}
	var count int
	if err := tx.Table(table).Where("email = ?", first.Email).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("ignored duplicate changed data: count=%d error=%v", count, err)
	}

	created := mysqlIgnoreAdapterRow{Email: "second", Omitted: "must not be written"}
	inserted := tx.Table(table).Omit("Omitted").Set("gorm:insert_modifier", "IGNORE").Create(&created)
	if inserted.Error != nil || inserted.RowsAffected != 1 || created.ID <= first.ID {
		t.Fatalf("successful INSERT IGNORE: id=%d first=%d rows=%d error=%v", created.ID, first.ID, inserted.RowsAffected, inserted.Error)
	}
	var actual mysqlIgnoreAdapterRow
	if err := tx.Table(table).Where("email = ?", created.Email).First(&actual).Error; err != nil || actual.ID != created.ID {
		t.Fatalf("generated ID mismatch: model=%d stored=%d error=%v", created.ID, actual.ID, err)
	}
	if created.BeforeCalls != 1 || created.AfterCalls != 1 || created.Note != "READY" || actual.Omitted != "OMITTED" {
		t.Fatalf("Create semantics changed: before=%d after=%d default=%q omitted=%q", created.BeforeCalls, created.AfterCalls, created.Note, actual.Omitted)
	}
	var ignoreCalls int
	for _, result := range driverLog.SQLResults(ignoreLogStart) {
		statement := strings.TrimSpace(result.SQL)
		if !strings.HasPrefix(statement, "/* kingbase mysql insert ignore */ INSERT IGNORE") {
			continue
		}
		ignoreCalls++
		if result.Err != nil {
			t.Fatalf("gokb rejected commented INSERT IGNORE: %v; SQL=%s", result.Err, result.SQL)
		}
		if strings.Contains(strings.ToUpper(statement), " RETURNING ") {
			t.Fatalf("INSERT IGNORE unexpectedly contains RETURNING: %s", result.SQL)
		}
	}
	if ignoreCalls != 2 {
		t.Fatalf("commented INSERT IGNORE driver calls=%d, want 2", ignoreCalls)
	}

	if err := tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw("SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = ?", schema).Row().Scan(&count); err != nil || count != 0 {
		t.Fatalf("isolated schema still exists: count=%d error=%v", count, err)
	}
	if log := testutil.DriverLogFor(db); log != nil {
		// 只有驱动本身未返回错误时，执行成功才有意义。
		for _, result := range log.SQLResults(0) {
			if result.Err != nil {
				t.Fatalf("unexpected Kingbase driver error: %v; SQL=%s", result.Err, result.SQL)
			}
		}
	}
}

// TestKingbaseMySQLMode_InsertIgnoreAdapterSkipsNonAutoIncrementPrimaryKey 验证非自增默认主键不会被上一条会话 ID 覆盖。
func TestKingbaseMySQLMode_InsertIgnoreAdapterSkipsNonAutoIncrementPrimaryKey(t *testing.T) {
	db := testutil.Open(t, kb.KbModeMySQL)
	defer testutil.Close(t, db)

	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer func() {
		if err := tx.Rollback().Error; err != nil {
			t.Errorf("rollback temporary tables: %v", err)
		}
	}()
	autoTable := testutil.UniqueTable("kb_ignore_auto")
	defaultTable := testutil.UniqueTable("kb_ignore_default")
	for _, statement := range []string{
		"CREATE TEMPORARY TABLE " + autoTable + " (id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(40) NOT NULL)",
		"CREATE TEMPORARY TABLE " + defaultTable + " (id BIGINT DEFAULT 9001 PRIMARY KEY, name VARCHAR(40) NOT NULL)",
	} {
		if err := tx.Exec(statement).Error; err != nil {
			t.Fatalf("create temporary table: %v", err)
		}
	}
	first := struct {
		ID   int64 `gorm:"primary_key"`
		Name string
	}{Name: "autoincrement"}
	if err := tx.Table(autoTable).Create(&first).Error; err != nil || first.ID <= 0 {
		t.Fatalf("create auto-increment row: id=%d error=%v", first.ID, err)
	}
	var sessionID int64
	if err := tx.Raw("SELECT last_insert_id()").Row().Scan(&sessionID); err != nil || sessionID != first.ID {
		t.Fatalf("seed session ID: got %d want %d error=%v", sessionID, first.ID, err)
	}
	created := struct {
		ID   int64 `gorm:"primary_key;AUTO_INCREMENT:false"`
		Name string
	}{Name: "business key"}
	inserted := tx.Table(defaultTable).Set("gorm:insert_modifier", "IGNORE").Create(&created)
	if inserted.Error != nil || inserted.RowsAffected != 1 || created.ID != 0 {
		t.Fatalf("INSERT IGNORE with non-auto-increment ID: id=%d rows=%d error=%v", created.ID, inserted.RowsAffected, inserted.Error)
	}
	var storedID int64
	if err := tx.Raw("SELECT id FROM "+defaultTable+" WHERE name = ?", created.Name).Row().Scan(&storedID); err != nil || storedID != 9001 {
		t.Fatalf("read database default ID: got %d want 9001 error=%v", storedID, err)
	}

	// 只有实际 AUTO_INCREMENT 的列可以继续读取当前会话 ID，包括临时表上的列。
	generated := struct {
		ID   int64 `gorm:"primary_key;type:bigint auto_increment"`
		Name string
	}{Name: "generated"}
	result := tx.Table(autoTable).Set("gorm:insert_modifier", "IGNORE").Create(&generated)
	if result.Error != nil || result.RowsAffected != 1 || generated.ID <= first.ID {
		t.Fatalf("insert with auto-increment ID: id=%d previous=%d rows=%d error=%v", generated.ID, first.ID, result.RowsAffected, result.Error)
	}
	if err := tx.Raw("SELECT id FROM "+autoTable+" WHERE name = ?", generated.Name).Row().Scan(&storedID); err != nil || storedID != generated.ID {
		t.Fatalf("read auto-increment ID: got %d want %d error=%v", storedID, generated.ID, err)
	}
}

func TestKingbaseMySQLMode_InsertIgnoreAdapterRespectsPhysicalPrimaryKey(t *testing.T) {
	db := testutil.OpenTracked(t, kb.KbModeMySQL)
	defer testutil.Close(t, db)

	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()

	type inferredKey struct {
		ID   int64 `gorm:"primary_key"`
		Name string
	}
	type declaredKey struct {
		ID   int64 `gorm:"primary_key;type:bigint;default:42"`
		Name string
	}

	autoTable := testutil.UniqueTable("kb_ignore_prior")
	if err := tx.Exec("CREATE TEMPORARY TABLE " + autoTable + " (id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(40))").Error; err != nil {
		t.Fatal(err)
	}
	prior := inferredKey{Name: "prior"}
	if err := tx.Table(autoTable).Create(&prior).Error; err != nil || prior.ID == 0 || prior.ID == 42 {
		t.Fatalf("seed session ID: id=%d error=%v", prior.ID, err)
	}

	t.Run("declared SQL type", func(t *testing.T) {
		table := tx.Table(testutil.UniqueTable("kb_ignore_declared"))
		if err := kb.AutoMigrate(table, &declaredKey{}); err != nil {
			t.Fatal(err)
		}
		row := declaredKey{Name: "declared"}
		result := table.Set("gorm:insert_modifier", "IGNORE").Create(&row)
		if result.Error != nil || result.RowsAffected != 1 || row.ID != 0 {
			t.Errorf("INSERT IGNORE used a session ID for a non-auto-increment column: id=%d rows=%d error=%v", row.ID, result.RowsAffected, result.Error)
		}
		var stored declaredKey
		if err := table.Where("name = ?", row.Name).First(&stored).Error; err != nil || stored.ID != 42 {
			t.Fatalf("read database default ID: got %d want 42 error=%v", stored.ID, err)
		}
	})

	t.Run("existing table with a model-only primary key", func(t *testing.T) {
		name := testutil.UniqueTable("kb_ignore_existing")
		if err := tx.Exec("CREATE TEMPORARY TABLE " + name + " (id BIGINT DEFAULT 42 PRIMARY KEY, name VARCHAR(40))").Error; err != nil {
			t.Fatal(err)
		}
		table := tx.Table(name)
		row := inferredKey{Name: "existing"}
		result := table.Set("gorm:insert_modifier", "IGNORE").Create(&row)
		if result.Error != nil || result.RowsAffected != 1 || row.ID != 0 {
			t.Errorf("INSERT IGNORE used a session ID for a non-auto-increment column: id=%d rows=%d error=%v", row.ID, result.RowsAffected, result.Error)
		}
		var stored inferredKey
		if err := table.Where("name = ?", row.Name).First(&stored).Error; err != nil || stored.ID != 42 {
			t.Fatalf("read database default ID: got %d want 42 error=%v", stored.ID, err)
		}
	})
}
