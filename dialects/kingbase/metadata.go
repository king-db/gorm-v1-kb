package kingbase

import (
	"database/sql"
	"errors"
	"sync"

	"github.com/jinzhu/gorm"
)

// ErrMetadataTrackingUnavailable 表示当前 GORM 句柄没有元数据错误观察器。
var ErrMetadataTrackingUnavailable = errors.New("kingbase: metadata error tracking is unavailable; use kingbase.AutoMigrate for migration errors")

// ErrSQLDBUnavailable 表示当前 GORM 句柄不包含 *sql.DB，例如该句柄正处于事务中。
var ErrSQLDBUnavailable = errors.New("kingbase: underlying *sql.DB is unavailable")

// metadataTrackingDB 只在单次迁移的句柄及其 GORM 克隆之间共享。
type metadataTrackingDB struct {
	gorm.SQLCommon
	mu         sync.RWMutex
	err        error
	oracleKeys *oracleMigrationKeys
}

func (db *metadataTrackingDB) ReportMetadataError(err error) {
	if err == nil {
		return
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.err == nil {
		db.err = err
	}
}

func (db *metadataTrackingDB) MetadataError() error {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.err
}

func (db *metadataTrackingDB) Exec(query string, args ...interface{}) (sql.Result, error) {
	// GORM 会把失败的 Has* 查询当成对象不存在，拦截由此生成的 DDL。
	if err := db.MetadataError(); err != nil {
		return nil, err
	}
	return db.SQLCommon.Exec(query, args...)
}

func (db *metadataTrackingDB) Prepare(query string) (*sql.Stmt, error) {
	if err := db.MetadataError(); err != nil {
		return nil, err
	}
	return db.SQLCommon.Prepare(query)
}

// MetadataError 返回句柄的观察器记录的首个元数据错误。
// 普通 Kingbase 连接不安装观察器，迁移错误由 AutoMigrate 直接返回。
func MetadataError(db *gorm.DB) error {
	if db == nil {
		return ErrMetadataTrackingUnavailable
	}
	tracker, ok := db.CommonDB().(interface{ MetadataError() error })
	if !ok {
		return ErrMetadataTrackingUnavailable
	}
	return tracker.MetadataError()
}

// SQLDB 返回 GORM 句柄使用的 *sql.DB。事务等不包含连接池的句柄会返回错误。
func SQLDB(db *gorm.DB) (*sql.DB, error) {
	if db == nil {
		return nil, ErrSQLDBUnavailable
	}
	connection := db.CommonDB()
	if tracker, ok := connection.(*metadataTrackingDB); ok {
		connection = tracker.SQLCommon
	}
	if sqlDB, ok := connection.(*sql.DB); ok {
		return sqlDB, nil
	}
	return nil, ErrSQLDBUnavailable
}
