package kingbase

import (
	"reflect"
	"regexp"
	"strings"

	"github.com/jinzhu/gorm"
)

// oracleMigrationKeys 保存 GORM V1 调用 DataTypeOf 时无法提供的关联信息。
// 每次迁移各自收集，GORM 缓存的模型字段只读。
type oracleMigrationKeys struct {
	references map[*gorm.StructField][]*gorm.StructField
	joinKeys   map[*string]*gorm.StructField
}

func collectOracleMigrationKeys(db *gorm.DB, models []interface{}) *oracleMigrationKeys {
	keys := &oracleMigrationKeys{
		references: make(map[*gorm.StructField][]*gorm.StructField),
		joinKeys:   make(map[*string]*gorm.StructField),
	}
	seen := make(map[reflect.Type]bool)
	var collect func(*gorm.ModelStruct)
	collect = func(model *gorm.ModelStruct) {
		if model.ModelType == nil || seen[model.ModelType] {
			return
		}
		seen[model.ModelType] = true
		for _, field := range model.StructFields {
			rel := field.Relationship
			if rel == nil {
				continue
			}
			typ := field.Struct.Type
			for typ.Kind() == reflect.Ptr || typ.Kind() == reflect.Slice {
				typ = typ.Elem()
			}
			if typ.Kind() != reflect.Struct {
				continue
			}
			other := db.NewScope(reflect.New(typ).Interface()).GetModelStruct()
			switch rel.Kind {
			case "belongs_to":
				keys.addReferences(model, other, rel)
			case "has_one", "has_many":
				keys.addReferences(other, model, rel)
			case "many_to_many":
				keys.addJoinKeys(model, rel.ForeignFieldNames)
				keys.addJoinKeys(other, rel.AssociationForeignFieldNames)
			}
			collect(other)
		}
	}
	for _, model := range models {
		collect(db.NewScope(model).GetModelStruct())
	}
	return keys
}

func oracleModelKey(model *gorm.ModelStruct, name string) *gorm.StructField {
	for _, field := range model.StructFields {
		if field.IsNormal && !field.IsIgnored && (field.Name == name || field.DBName == name) {
			return field
		}
	}
	return nil
}

func (k *oracleMigrationKeys) addReferences(child, parent *gorm.ModelStruct, rel *gorm.Relationship) {
	for i, name := range rel.ForeignFieldNames {
		if i >= len(rel.AssociationForeignFieldNames) {
			break
		}
		foreign := oracleModelKey(child, name)
		referenced := oracleModelKey(parent, rel.AssociationForeignFieldNames[i])
		if foreign != nil && referenced != nil {
			k.references[foreign] = append(k.references[foreign], referenced)
		}
	}
}

func (k *oracleMigrationKeys) addJoinKeys(parent *gorm.ModelStruct, names []string) {
	for _, name := range names {
		if field := oracleModelKey(parent, name); field != nil && len(field.Names) > 0 {
			// GORM V1 移除了中间表字段副本的主键和自增标志，但仍共享 Names 切片。
			k.joinKeys[&field.Names[0]] = field
		}
	}
}

func (k *oracleMigrationKeys) foreignKeyType(d *kingbaseOracleDialect, field *gorm.StructField, joinKey bool) string {
	if joinKey {
		if len(field.Names) == 0 || k.joinKeys[&field.Names[0]] == nil {
			return ""
		}
		field = k.joinKeys[&field.Names[0]]
	} else if len(k.references[field]) == 0 {
		return ""
	}
	return k.uint64BaseType(d, field, make(map[*gorm.StructField]bool))
}

// 只继承整数和定点数类型，保留精度，排除父列的 identity 定义。
var oracleKeyBaseType = regexp.MustCompile(`(?i)^(bigint|int8|integer|int4|smallint|int2|number\s*(?:\(\s*\d+\s*(?:,\s*-?\d+\s*)?\))?)(?:\s+generated\s+(?:always|by\s+default(?:\s+on\s+null)?)\s+as\s+identity(?:\s*\(.*\))?)?$`)

func (k *oracleMigrationKeys) uint64BaseType(d *kingbaseOracleDialect, field *gorm.StructField, visiting map[*gorm.StructField]bool) string {
	value, declared, _, _ := gorm.ParseFieldStructForDialect(field, d)
	if value.Kind() != reflect.Uint64 || visiting[field] {
		return ""
	}
	if declared != "" {
		if match := oracleKeyBaseType.FindStringSubmatch(rewriteOracleExplicitType(declared)); match != nil {
			return strings.ToLower(strings.TrimSpace(match[1]))
		}
		return ""
	}
	if targets := k.references[field]; len(targets) > 0 {
		visiting[field] = true
		defer delete(visiting, field)
		var base string
		for _, target := range targets {
			typ := k.uint64BaseType(d, target, visiting)
			if typ == "" || (base != "" && base != typ) {
				return ""
			}
			base = typ
		}
		return base
	}
	if kingbaseFieldCanAutoIncrement(field) || field.IsForeignKey {
		return "bigint"
	}
	return "number(20)"
}
