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
)

type adapterContractRow struct {
	ID    int    `gorm:"primary_key;auto_increment:false"`
	Label string `gorm:"size:16"`
}

// forEachTrackedKingbaseMode 分别为 MySQL 和 Oracle 模式建立带元数据观察的连接并执行用例。
func forEachTrackedKingbaseMode(t *testing.T, run func(*testing.T, kb.KbMode, *gorm.DB)) {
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

// TestKingbaseTrackedOpenSessionLifecycle 验证带元数据观察的连接保留会话连接池、隔离查询条件并正常关闭。
func TestKingbaseTrackedOpenSessionLifecycle(t *testing.T) {
	forEachTrackedKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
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
	forEachTrackedKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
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
		if db.HasTable(table) || kb.MetadataError(db) != nil {
			t.Fatalf("base connection should see an absent table without a metadata error: %v", kb.MetadataError(db))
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
		if db.HasTable(table) || kb.MetadataError(db) != nil {
			t.Fatalf("base connection should see no table after rollback: %v", kb.MetadataError(db))
		}
	})
}

// TestKingbaseTrackedMetadataErrorBlocksMigration 验证元数据读取失败后阻止迁移操作。
func TestKingbaseTrackedMetadataErrorBlocksMigration(t *testing.T) {
	forEachTrackedKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
		pool, err := kb.SQLDB(db)
		if err != nil {
			t.Fatal(err)
		}
		// Use the same live pool with a separate tracker for control queries and cleanup.
		control, err := kb.Open(pool)
		if err != nil {
			t.Fatal(err)
		}
		source := newAdapterContractTable(t, control)
		target := testutil.UniqueTable("kb_meta_block")
		t.Cleanup(func() {
			if err := control.DropTableIfExists(target).Error; err != nil {
				t.Errorf("drop test table %s: %v", target, err)
			}
		})
		if !db.Dialect().HasColumn(source, "label") || kb.MetadataError(db) != nil {
			t.Fatalf("valid metadata query failed: %v", kb.MetadataError(db))
		}
		// The server rejects a NUL byte in a text parameter to the catalog query.
		if db.Dialect().HasColumn(source, "invalid\x00name") {
			t.Fatal("metadata unexpectedly reported an invalid column name")
		}
		catalogErr := kb.MetadataError(db)
		if catalogErr == nil {
			t.Fatal("metadata lookup did not retain the database or driver error")
		}
		if err := pool.Ping(); err != nil {
			t.Fatalf("test requires a usable pool after the catalog error: %v", err)
		}
		if err := db.Table(target).AutoMigrate(&adapterContractRow{}).Error; !errors.Is(err, catalogErr) {
			t.Fatalf("AutoMigrate error = %v, want original metadata error %v", err, catalogErr)
		}
		if control.HasTable(target) || kb.MetadataError(control) != nil {
			t.Fatalf("migration should leave the target absent: %v", kb.MetadataError(control))
		}
		if err := control.Table(target).AutoMigrate(&adapterContractRow{}).Error; err != nil || !control.HasTable(target) {
			t.Fatalf("control migration did not create the table: %v", err)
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

// TestKingbaseScannerAndValuerErrors 验证自定义 Scanner、Valuer 和更新 Hook 的错误传递。
func TestKingbaseScannerAndValuerErrors(t *testing.T) {
	forEachTrackedKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
		table := newAdapterContractTable(t, db)
		if err := db.Table(table).Create(&adapterContractRow{ID: 1, Label: "original"}).Error; err != nil {
			t.Fatal(err)
		}
		dialect := db.Dialect()
		condition := dialect.Quote("id") + " = ?"
		err := db.Table(table).Where(condition, 1).UpdateColumn("label", rejectingAdapterValue{}).Error
		if !errors.Is(err, errAdapterConversion) {
			t.Fatalf("Valuer write error = %v, want %v", err, errAdapterConversion)
		}
		query := "SELECT " + dialect.Quote("label") + " FROM " + dialect.Quote(table) + " WHERE " + condition
		result := struct{ Label rejectingAdapterScanner }{}
		if err := db.Raw(query, 1).Scan(&result).Error; !errors.Is(err, errAdapterConversion) {
			t.Fatalf("Scanner read error = %v, want %v", err, errAdapterConversion)
		}
		var label string
		if err := db.Raw(query, 1).Row().Scan(&label); err != nil || label != "original" {
			t.Fatalf("failed conversion changed the persisted label: %q, %v", label, err)
		}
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
	forEachTrackedKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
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
	forEachTrackedKingbaseMode(t, func(t *testing.T, mode kb.KbMode, db *gorm.DB) {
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
