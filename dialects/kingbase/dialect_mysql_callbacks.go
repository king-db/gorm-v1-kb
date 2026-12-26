package kingbase

import (
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/jinzhu/gorm"
)

var mysqlCallbacks sync.Once

// 普通插入继续使用 GORM 原生 MySQL Create 回调，只追加 KingbaseES 的生成主键兜底逻辑。
// INSERT IGNORE 使用独立路径，因为 gokb 无法通过 LastInsertId 返回该语句的生成值。
func registerMySQLCallbacks() {
	mysqlCallbacks.Do(func() {
		create := gorm.DefaultCallback.Create().Get("gorm:create")
		gorm.DefaultCallback.Create().Replace("gorm:create", func(scope *gorm.Scope) {
			modifier, _ := scope.Get("gorm:insert_modifier")
			mode, kingbase := kingbaseDialectMode(scope.Dialect())
			mysql := kingbase && mode == KbModeMySQL
			if mysql && strings.EqualFold(strings.TrimSpace(fmt.Sprint(modifier)), "IGNORE") {
				createMySQLIgnore(scope)
				return
			}
			var primaryToBackfill *gorm.Field
			if mysql && !scope.HasError() {
				if primary := scope.PrimaryField(); mysqlPrimaryBackfillCandidate(primary) {
					primaryToBackfill = primary
				}
			}
			create(scope)
			if primaryToBackfill != nil {
				backfillMySQLPrimaryKey(scope, primaryToBackfill)
			}
		})
	})
}

// gokb 的 LastInsertId 路径要求 AUTO_INCREMENT 列是表的第一个物理列，而 GORM 不限制
// 结构体字段顺序，因此成功 INSERT 后非首列主键仍可能保持为零。原生 Create 回调位于
// GORM 事务内，此处按数据库列定义确认自增属性，并在同一连接上读取 last_insert_id()。
func backfillMySQLPrimaryKey(scope *gorm.Scope, primary *gorm.Field) {
	if scope.HasError() || scope.DB().RowsAffected <= 0 {
		return
	}
	// 驱动返回 0 时，GORM V1 仍会分配主键指针，因此这里检查解引用后的值。
	value := reflect.Indirect(primary.Field)
	if value.IsValid() && !reflect.DeepEqual(value.Interface(), reflect.Zero(value.Type()).Interface()) {
		return
	}
	if _, ok := scope.SQLDB().(interface {
		Commit() error
		Rollback() error
	}); !ok {
		scope.Err(fmt.Errorf("kingbase-mysql: generated primary-key fallback requires a Create transaction"))
		return
	}
	// regclass 按当前连接解析目标表，包含 search_path 优先级和临时表，并使用双引号引用标识符。
	schema, table := splitSchemaTable(scope.QuotedTableName())
	relation := quoteOracleIdentifierValue(table)
	if schema != "" {
		relation = quoteOracleIdentifierValue(schema) + "." + relation
	}

	// KingbaseES MySQL 模式用 attidentity='i' 标记 AUTO_INCREMENT。
	// 普通 DEFAULT、SERIAL 和其他 identity 类型不能用本会话的自增值回填。
	const generatedPrimaryID = `SELECT CASE WHEN EXISTS (
		SELECT 1 FROM pg_catalog.pg_attribute
		WHERE attrelid = pg_catalog.to_regclass(?) AND attname = ? AND attidentity = 'i' AND NOT attisdropped
	) THEN last_insert_id() END`
	var id sql.NullInt64
	if scope.Err(scope.SQLDB().QueryRow(generatedPrimaryID, relation, primary.DBName).Scan(&id)) != nil || !id.Valid {
		return
	}
	if id.Int64 <= 0 {
		scope.Err(fmt.Errorf("kingbase-mysql: last_insert_id() returned %d after a successful insert", id.Int64))
		return
	}
	scope.Err(primary.Set(id.Int64))
}

func mysqlPrimaryBackfillCandidate(primary *gorm.Field) bool {
	if primary == nil || !primary.IsPrimaryKey || !primary.IsBlank {
		return false
	}
	// 模型只用于筛选候选字段，自增属性以实际数据库列定义为准。
	if value, ok := primary.TagSettingsGet("AUTO_INCREMENT"); ok && strings.EqualFold(strings.TrimSpace(value), "false") {
		return false
	}
	typ := primary.Struct.Type
	for typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return true
	default:
		return false
	}
}

// 开启 get_last_insert_id=yes 后，gokb 会识别首个词元为 INSERT 的 SQL 并追加 RETURNING。
// INSERT IGNORE 不能使用该改写，因此有意增加前置注释，使语句避开驱动的 INSERT 识别，
// 同时保留服务器原生 INSERT IGNORE 语义。升级 gokb 时必须执行真实驱动的
// InsertIgnoreAdapter 测试，以便及时发现驱动前序识别规则变化。
func createMySQLIgnore(scope *gorm.Scope) {
	if scope.HasError() {
		return
	}
	if _, ok := scope.SQLDB().(interface {
		Commit() error
		Rollback() error
	}); !ok {
		scope.Err(fmt.Errorf("kingbase-mysql: INSERT IGNORE requires a Create transaction"))
		return
	}
	var columns, values, defaults []string
	// 按 GORM 原生 Create 规则收集普通字段、数据库默认值字段及 belongs_to 外键，
	// 同时尊重 Select/Omit，避免独立路径改变字段选择语义。
	for _, field := range scope.Fields() {
		if !mysqlCreateFieldSelected(scope, field) {
			continue
		}
		if field.IsNormal && !field.IsIgnored {
			if field.IsBlank && field.HasDefaultValue {
				defaults = append(defaults, scope.Quote(field.DBName))
			} else if !field.IsPrimaryKey || !field.IsBlank {
				columns = append(columns, scope.Quote(field.DBName))
				values = append(values, scope.AddToVars(field.Field.Interface()))
			}
		} else if field.Relationship != nil && field.Relationship.Kind == "belongs_to" {
			for _, key := range field.Relationship.ForeignDBNames {
				if foreign, ok := scope.FieldByName(key); ok && !mysqlCreateFieldSelected(scope, foreign) {
					columns = append(columns, scope.Quote(foreign.DBName))
					values = append(values, scope.AddToVars(foreign.Field.Interface()))
				}
			}
		}
	}
	if len(defaults) != 0 {
		// 沿用 GORM Create 回调保存默认值列的约定，供后续默认值回读逻辑使用。
		scope.InstanceSet("gorm:blank_columns_with_default_value", defaults)
	}
	query := "/* kingbase mysql insert ignore */ INSERT IGNORE INTO " + scope.QuotedTableName()
	if len(columns) == 0 {
		query += " " + scope.Dialect().DefaultValueStr()
	} else {
		query += " (" + strings.Join(columns, ",") + ") VALUES (" + strings.Join(values, ",") + ")"
	}
	if option, ok := scope.Get("gorm:insert_option"); ok {
		query += " " + fmt.Sprint(option)
	}
	scope.Raw(query)
	// Scope.Exec 内部负责 SQL trace、RowsAffected 和执行错误传播，保持 GORM 原生可观测性。
	scope.Exec()
	if primary := scope.PrimaryField(); mysqlPrimaryBackfillCandidate(primary) {
		backfillMySQLPrimaryKey(scope, primary)
	}
}

func mysqlCreateFieldSelected(scope *gorm.Scope, field *gorm.Field) bool {
	// Select 白名单优先于 Omit；字段既可使用 Go 名称，也可使用数据库列名指定。
	if selected := scope.SelectAttrs(); len(selected) > 0 {
		for _, name := range selected {
			if name == field.Name || name == field.DBName {
				return true
			}
		}
		return false
	}
	for _, name := range scope.OmitAttrs() {
		if name == field.Name || name == field.DBName {
			return false
		}
	}
	return true
}
