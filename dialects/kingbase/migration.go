package kingbase

import (
	"errors"
	"strings"

	"github.com/jinzhu/gorm"
)

// AutoMigrate 在每次调用内跟踪 Kingbase 元数据错误，并在查询失败后阻止后续 DDL。
// 迁移复用 db 的连接池或当前事务。事务的提交和回滚由调用方负责。
func AutoMigrate(db *gorm.DB, models ...interface{}) error {
	migration, err := newMigrationSession(db, models)
	if err != nil {
		return err
	}
	for _, model := range models {
		if err := migration.run(model, false); err != nil {
			return err
		}
	}
	return nil
}

type migrationSession struct {
	source  *gorm.DB
	db      *gorm.DB
	tracker *metadataTrackingDB
}

func newMigrationSession(db *gorm.DB, models []interface{}) (*migrationSession, error) {
	if db == nil {
		return nil, errors.New("kingbase: nil database for migration")
	}
	if db.Error != nil {
		return nil, db.Error
	}
	mode, ok := kingbaseDialectMode(db.Dialect())
	if !ok {
		if initializer, ok := db.Dialect().(dialectInitializer); ok {
			if err := initializer.DialectInitializationError(); err != nil {
				return nil, err
			}
		}
		return nil, errors.New("kingbase: migration requires Kingbase dialect")
	}

	// Use the already selected mode and the current SQLCommon, which can be a transaction.
	tracker := &metadataTrackingDB{SQLCommon: db.CommonDB()}
	isolated, err := gorm.Open(db.Dialect().GetName(), tracker)
	if err != nil {
		return nil, err
	}
	if options, ok := db.Get("gorm:table_options"); ok {
		isolated = isolated.Set("gorm:table_options", options)
	}
	if mode == KbModeOracle {
		tracker.oracleKeys = collectOracleMigrationKeys(isolated, models)
	}
	return &migrationSession{source: db, db: isolated, tracker: tracker}, nil
}

func (m *migrationSession) run(model interface{}, create bool) error {
	// Resolve the name on the caller's session so Table and the model's naming rules apply.
	source := m.source
	if !create {
		source = source.Unscoped()
	}
	scope := source.NewScope(model)
	table := scope.TableName()
	if strings.Contains(table, " ") {
		// An explicit Table with spaces is treated as raw SQL by GORM V1.
		table = scope.QuotedTableName()
	}
	db := m.db.Table(table)
	var result *gorm.DB
	if create {
		result = db.CreateTable(model)
	} else {
		result = db.AutoMigrate(model)
	}
	// Some GORM paths have no statement to execute after a failed Has* check.
	if err := m.tracker.MetadataError(); err != nil {
		return err
	}
	return result.Error
}
