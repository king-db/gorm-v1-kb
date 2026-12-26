//go:build kingbase_test
// +build kingbase_test

// adapter_contract_test.go 验证 Kingbase 公开连接入口、会话、元数据保护及参数读写契约。
package kingbase_test

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	"github.com/jinzhu/gorm"
	kb "github.com/jinzhu/gorm/dialects/kingbase"
	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
	"kingbase.com/gokb"
)

type adapterContractRow struct {
	ID    int    `gorm:"primary_key;auto_increment:false"`
	Label string `gorm:"size:16"`
}

// forEachPublicKingbaseMode 分别通过公开入口建立 MySQL 和 Oracle 模式连接。
func forEachPublicKingbaseMode(t *testing.T, run func(*testing.T, kb.KbMode, *gorm.DB)) {
	t.Helper()
	for _, mode := range []kb.KbMode{kb.KbModeMySQL, kb.KbModeOracle} {
		t.Run(string(mode), func(t *testing.T) {
			db := testutil.OpenTracked(t, mode)
			t.Cleanup(func() { testutil.Close(t, db) })
			run(t, mode, db)
		})
	}
}

// newAdapterContractTable 创建适配契约测试使用的独立表并注册清理。
func newAdapterContractTable(t *testing.T, db *gorm.DB) string {
	t.Helper()
	table := testutil.UniqueTable("kb_contract")
	t.Cleanup(func() {
		if err := db.DropTableIfExists(table).Error; err != nil {
			t.Errorf("drop test table %s: %v", table, err)
		}
	})
	if err := db.Table(table).CreateTable(&adapterContractRow{}).Error; err != nil {
		t.Fatalf("create test table: %v", err)
	}
	return table
}

// TestKingbasePublicOpenSessionLifecycle 验证公开连接保留会话连接池、隔离查询条件并正常关闭。
func TestKingbasePublicOpenSessionLifecycle(t *testing.T) {
	forEachPublicKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
		pool, err := kb.SQLDB(db)
		if err != nil {
			t.Fatal(err)
		}
		pool.SetMaxOpenConns(1)
		if err := pool.Ping(); err != nil {
			t.Fatalf("ping: %v", err)
		}
		if name := db.Dialect().GetName(); name != "kingbase-"+string(mode) {
			t.Fatalf("selected dialect = %s, want kingbase-%s", name, mode)
		}
		// Close is checked after the table cleanup, which also uses this pool.
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Errorf("close Kingbase pool: %v", err)
				return
			}
			if err := pool.Ping(); err == nil {
				t.Error("closed pool still accepts Ping")
			}
		})
		table := newAdapterContractTable(t, db)
		for _, row := range []adapterContractRow{{ID: 1, Label: "first"}, {ID: 2, Label: "second"}} {
			if err := db.Table(table).Create(&row).Error; err != nil {
				t.Fatal(err)
			}
		}
		filtered := db.Table(table).Where(db.Dialect().Quote("id")+" = ?", 1)
		fresh := filtered.New()
		newPool, err := kb.SQLDB(fresh)
		if err != nil || newPool != pool || newPool.Stats().MaxOpenConnections != 1 {
			t.Fatalf("New did not retain the configured pool: same=%v err=%v", newPool == pool, err)
		}
		var before, after int
		if err := filtered.Count(&before).Error; err != nil || before != 1 {
			t.Fatalf("filtered session count=%d error=%v, want 1", before, err)
		}
		if err := fresh.Table(table).Count(&after).Error; err != nil || after != 2 {
			t.Fatalf("new session count=%d error=%v, want 2", after, err)
		}
	})
}

// TestKingbaseTransactionDDLUsesCurrentConnection 验证事务内 DDL 使用当前事务连接。
func TestKingbaseTransactionDDLUsesCurrentConnection(t *testing.T) {
	forEachPublicKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
		table := testutil.UniqueTable("kb_tx_ddl")
		tx := db.Begin()
		if tx.Error != nil {
			t.Fatalf("begin: %v", tx.Error)
		}
		defer tx.Rollback()
		if err := tx.Table(table).CreateTable(&adapterContractRow{}).Error; err != nil {
			t.Fatalf("create table in transaction: %v", err)
		}
		if !tx.HasTable(table) || !tx.Dialect().HasColumn(table, "label") {
			t.Fatal("transaction could not see its uncommitted table and column")
		}
		index := testutil.UniqueTable("kb_tx_idx")
		if err := tx.Table(table).AddIndex(index, "label").Error; err != nil || !tx.Dialect().HasIndex(table, index) {
			t.Fatalf("transaction could not add or see its index: %v", err)
		}
		if db.HasTable(table) {
			t.Fatal("base connection could see the uncommitted table")
		}
		columnType := "varchar(64)"
		if mode == kb.KbModeOracle {
			columnType = "varchar2(64)"
		}
		if err := tx.Table(table).ModifyColumn("label", columnType).Error; err != nil {
			t.Fatalf("modify column in transaction: %v", err)
		}
		label := strings.Repeat("x", 40)
		if err := tx.Table(table).Create(&adapterContractRow{ID: 1, Label: label}).Error; err != nil {
			t.Fatalf("write to widened column: %v", err)
		}
		var got adapterContractRow
		if err := tx.Table(table).First(&got, 1).Error; err != nil || got.Label != label {
			t.Fatalf("read uncommitted record: %q, %v", got.Label, err)
		}
		if err := tx.Rollback().Error; err != nil {
			t.Fatalf("rollback: %v", err)
		}
		if db.HasTable(table) {
			t.Fatal("base connection could see the table after rollback")
		}
	})
}

// TestKingbaseRemoveIndexPublicAPI 验证索引归属、实际删除及驱动错误传播。
func TestKingbaseRemoveIndexPublicAPI(t *testing.T) {
	forEachPublicKingbaseMode(t, func(t *testing.T, _ kb.KbMode, db *gorm.DB) {
		tx := db.Begin()
		if tx.Error != nil {
			t.Fatal(tx.Error)
		}
		defer tx.Rollback()
		schema := testutil.UniqueTable("kb_drop_index")
		table := schema + ".items"
		for _, query := range []string{
			"CREATE SCHEMA " + schema,
			"SET LOCAL search_path TO " + schema,
			"CREATE TABLE " + table + " (id INTEGER, label VARCHAR(16), CONSTRAINT key_items_id UNIQUE (id))",
			"CREATE TABLE " + schema + ".other_items (id INTEGER)",
			"CREATE INDEX idx_items_label ON " + table + " (label)",
		} {
			if err := tx.Exec(query).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := kb.RemoveIndex(tx.Table(schema+".other_items"), "idx_items_label"); err == nil {
			t.Fatal("removed an index belonging to another table")
		}
		if err := kb.RemoveIndex(tx.Table(table), schema+"_other.idx_items_label"); err == nil {
			t.Fatal("accepted an index schema that conflicts with the table schema")
		}
		if err := kb.RemoveIndex(tx.Table("items"), "idx_items_label"); err != nil {
			t.Fatalf("remove index in current schema: %v", err)
		}
		var count int
		lookup := "SELECT COUNT(*) FROM pg_indexes WHERE schemaname = ? AND tablename = ? AND indexname = ?"
		if err := tx.Raw(lookup, schema, "items", "idx_items_label").Row().Scan(&count); err != nil || count != 0 {
			t.Fatalf("index count=%d after deletion, want 0, error=%v", count, err)
		}
		if err := kb.RemoveIndex(tx.Table(table), "idx_items_label"); err == nil || !strings.Contains(err.Error(), "was not found on table") {
			t.Fatalf("remove missing index error=%v", err)
		}
		// The unique constraint still depends on this index, so the server rejects DROP INDEX.
		err := kb.RemoveIndex(tx.Table(table), "key_items_id")
		var driverErr *gokb.Error
		if !errors.As(err, &driverErr) || driverErr.Code != "2BP01" {
			t.Fatalf("remove constraint index error=%v, want driver error 2BP01", err)
		}
		if err := tx.Rollback().Error; err != nil {
			t.Fatalf("rollback isolated schema: %v", err)
		}
		if err := db.Raw("SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = ?", schema).Row().Scan(&count); err != nil || count != 0 {
			t.Fatalf("verify schema cleanup: remaining=%d error=%v", count, err)
		}
	})
}

// TestKingbaseAutoMigrateMetadataErrorIsIsolated 验证真实目录查询失败后仍可在原连接上写入和迁移。
func TestKingbaseAutoMigrateMetadataErrorIsIsolated(t *testing.T) {
	forEachPublicKingbaseMode(t, func(t *testing.T, _ kb.KbMode, db *gorm.DB) {
		source := newAdapterContractTable(t, db)
		target := testutil.UniqueTable("kb_meta_block")
		t.Cleanup(func() {
			if err := db.DropTableIfExists(target).Error; err != nil {
				t.Errorf("drop test table %s: %v", target, err)
			}
		})
		// The server rejects a NUL byte in a text parameter to the catalog query.
		if err := kb.AutoMigrate(db.Table(target+"\x00invalid"), &adapterContractRow{}); err == nil {
			t.Fatal("AutoMigrate unexpectedly succeeded with an invalid catalog parameter")
		}
		if err := db.New().Table(source).Create(&adapterContractRow{ID: 1, Label: "after failure"}).Error; err != nil {
			t.Fatalf("write after failed migration: %v", err)
		}
		if db.HasTable(target) {
			t.Fatal("failed migration unexpectedly created the table")
		}
		if err := kb.AutoMigrate(db.Table(target), &adapterContractRow{}); err != nil || !db.HasTable(target) {
			t.Fatalf("independent migration did not create the table: %v", err)
		}
	})
}

var errAdapterConversion = errors.New("adapter contract field conversion")

type rejectingAdapterValue struct{}

// Value 返回预设错误以验证 Valuer 失败的传递。
func (rejectingAdapterValue) Value() (driver.Value, error) {
	return nil, errAdapterConversion
}

type rejectingAdapterScanner struct{}

// Scan 返回预设错误以验证 Scanner 失败的传递。
func (*rejectingAdapterScanner) Scan(interface{}) error {
	return errAdapterConversion
}

// TestKingbaseScannerAndValuerErrors 验证字段转换错误的传递及写入失败后的数据状态。
func TestKingbaseScannerAndValuerErrors(t *testing.T) {
	forEachPublicKingbaseMode(t, func(t *testing.T, _ kb.KbMode, db *gorm.DB) {
		table := newAdapterContractTable(t, db)
		dialect := db.Dialect()
		condition := dialect.Quote("id") + " = ?"
		query := "SELECT " + dialect.Quote("label") + " FROM " + dialect.Quote(table) + " WHERE " + condition

		t.Run("ValuerWrite", func(t *testing.T) {
			row := adapterContractRow{ID: 1, Label: "original"}
			if err := db.Table(table).Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			err := db.Table(table).Where(condition, row.ID).UpdateColumn("label", rejectingAdapterValue{}).Error
			// Go 1.22 的 database/sql 用 %v 格式化参数转换错误，原错误只保留在文本中。
			if !errors.Is(err, errAdapterConversion) {
				if err == nil || !strings.HasPrefix(err.Error(), "sql: converting argument ") ||
					!strings.HasSuffix(err.Error(), ": "+errAdapterConversion.Error()) {
					t.Errorf("Valuer write error = %v, want argument conversion error from %v", err, errAdapterConversion)
				}
			}
			var label string
			if err := db.Raw(query, row.ID).Row().Scan(&label); err != nil || label != row.Label {
				t.Fatalf("label after failed write = %q, want %q; read error = %v", label, row.Label, err)
			}
		})

		t.Run("ScannerRead", func(t *testing.T) {
			row := adapterContractRow{ID: 2, Label: "scanner"}
			if err := db.Table(table).Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			result := struct{ Label rejectingAdapterScanner }{}
			if err := db.Raw(query, row.ID).Scan(&result).Error; !errors.Is(err, errAdapterConversion) {
				t.Fatalf("Scanner read error = %v, want %v", err, errAdapterConversion)
			}
		})
	})
}

var errAdapterUpdateHook = errors.New("adapter contract update hook")

type adapterHookRow adapterContractRow

// BeforeUpdate 返回预设错误以验证更新 Hook 可阻止写入。
func (*adapterHookRow) BeforeUpdate() error {
	return errAdapterUpdateHook
}

// TestKingbaseParameterizedRawSQL 验证原生 SQL 的参数绑定及结果回读。
func TestKingbaseParameterizedRawSQL(t *testing.T) {
	forEachPublicKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
		table := newAdapterContractTable(t, db)
		if err := db.Table(table).Create(&adapterContractRow{ID: 1, Label: "original"}).Error; err != nil {
			t.Fatal(err)
		}
		dialect := db.Dialect()
		name := dialect.Quote(table)
		labelColumn := dialect.Quote("label")
		condition := dialect.Quote("id") + " = ?"
		err := db.Table(table).Model(&adapterHookRow{ID: 1}).Update("label", "unexpected").Error
		if !errors.Is(err, errAdapterUpdateHook) {
			t.Fatalf("ORM update did not invoke the model hook: %v", err)
		}
		update := "UPDATE " + name + " SET " + labelColumn + " = ? WHERE " + condition
		if res := db.Exec(update, "O'Reilly", 1); res.Error != nil || res.RowsAffected != 1 {
			t.Fatalf("parameterized Exec: affected=%d error=%v", res.RowsAffected, res.Error)
		}
		query := "SELECT " + labelColumn + " FROM " + name + " WHERE " + condition
		for _, tc := range []struct {
			name string
			args []interface{}
		}{
			{name: "missing", args: []interface{}{"unexpected"}},
			{name: "invalid_type", args: []interface{}{"unexpected", make(chan int)}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := db.Exec(update, tc.args...).Error; err == nil {
					t.Error("invalid Exec parameters were accepted")
				}
				var label string
				if err := db.Raw(query, 1).Row().Scan(&label); err != nil || label != "O'Reilly" {
					t.Fatalf("read persisted label=%q error=%v", label, err)
				}
			})
		}
		var label string
		if err := db.Raw(query).Row().Scan(&label); err == nil {
			t.Error("Raw accepted a missing parameter")
		}
		if err := db.Raw(query, make(chan int)).Row().Scan(&label); err == nil {
			t.Error("Raw accepted an invalid parameter type")
		}
	})
}

// TestKingbaseRawRowsEmptyAndRelease 验证空结果集、Rows 关闭及连接释放。
func TestKingbaseRawRowsEmptyAndRelease(t *testing.T) {
	forEachPublicKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
		table := newAdapterContractTable(t, db)
		if err := db.Table(table).Create(&adapterContractRow{ID: 1, Label: "first"}).Error; err != nil {
			t.Fatal(err)
		}
		pool, err := kb.SQLDB(db)
		if err != nil {
			t.Fatal(err)
		}
		pool.SetMaxOpenConns(1)
		dialect := db.Dialect()
		query := "SELECT " + dialect.Quote("label") + " FROM " + dialect.Quote(table) + " WHERE " + dialect.Quote("id") + " = ?"
		for _, id := range []int{2, 1} {
			rows, err := db.Raw(query, id).Rows()
			if err != nil {
				t.Fatal(err)
			}
			hasRow := rows.Next()
			readErr := rows.Err()
			closeErr := rows.Close()
			if hasRow != (id == 1) || readErr != nil || closeErr != nil {
				t.Fatalf("id=%d next=%v err=%v close=%v", id, hasRow, readErr, closeErr)
			}
			if used := pool.Stats().InUse; used != 0 {
				t.Fatalf("id=%d: %d connections remain in use", id, used)
			}
		}
		var label string
		if err := db.Raw(query, 2).Row().Scan(&label); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("empty single row error=%v, want ErrNoRows", err)
		}
	})
}
