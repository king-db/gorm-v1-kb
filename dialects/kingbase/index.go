package kingbase

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/jinzhu/gorm"
)

// RemoveIndex 删除 db.Table 或 db.Model 指定表上的索引，直接返回查询或删除错误。
// 表名未限定 schema 时，只在当前 schema 中查找。传入事务时，查询和删除都在该事务内执行。
func RemoveIndex(db *gorm.DB, indexName string) error {
	if db == nil {
		return errors.New("kingbase: nil database for index removal")
	}
	if db.Error != nil {
		return db.Error
	}
	mode, ok := kingbaseDialectMode(db.Dialect())
	if !ok {
		if initializer, ok := db.Dialect().(dialectInitializer); ok {
			if err := initializer.DialectInitializationError(); err != nil {
				return err
			}
		}
		return errors.New("kingbase: index removal requires Kingbase dialect")
	}
	connection := db.CommonDB()
	if isNilConnection(connection) {
		return sql.ErrConnDone
	}

	split, quote := splitSchemaTable, quoteMySQLIdentifier
	indexBind, schemaBind := "?", "?"
	if mode == KbModeOracle {
		split, quote = splitOracleIdentifierPath, quoteOracleIdentifierValue
		indexBind, schemaBind = ":1", ":2"
	}
	scope := db.NewScope(db.Value)
	tableName := scope.TableName()
	tableSchema, table := split(tableName)
	indexSchema, index := split(indexName)
	if table == "" || index == "" {
		return errors.New("kingbase: index removal requires a table name and an index name")
	}
	if tableSchema != "" && indexSchema != "" && tableSchema != indexSchema {
		return fmt.Errorf("kingbase: index schema %q differs from table schema %q", indexSchema, tableSchema)
	}

	// QueryRow goes straight to the driver, so use its SQL placeholders.
	query := "SELECT schemaname, tablename, indexname FROM pg_indexes WHERE indexname = " + indexBind + " AND schemaname = "
	args := []interface{}{index}
	if tableSchema == "" {
		query += "current_schema()"
	} else {
		query += schemaBind
		args = append(args, tableSchema)
	}
	var foundSchema, foundTable, foundIndex string
	err := connection.QueryRow(query, args...).Scan(&foundSchema, &foundTable, &foundIndex)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == sql.ErrNoRows || foundTable != table || foundIndex != index || foundSchema == "" ||
		(tableSchema != "" && foundSchema != tableSchema) {
		return fmt.Errorf("kingbase: index %q was not found on table %q", indexName, tableName)
	}
	if indexSchema != "" && indexSchema != foundSchema {
		return fmt.Errorf("kingbase: index schema %q differs from table schema %q", indexSchema, foundSchema)
	}

	// Pin the catalog result to a schema even if Exec runs on a different pool connection.
	return scope.Dialect().RemoveIndex(tableName, quote(foundSchema)+"."+quote(foundIndex))
}
