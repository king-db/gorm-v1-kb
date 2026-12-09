//go:build kingbase_test
// +build kingbase_test

// data_type_crud_test.go 提供数据类型独立建表、CRUD、对照记录和类型值断言的共享执行器。
package kingbase_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jinzhu/gorm"
	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
)

// runDataTypeCRUD 按默认映射和显式类型分组执行各数据类型的 CRUD 用例。
func runDataTypeCRUD(t *testing.T, db *gorm.DB, cases []testutil.DataTypeCase) {
	t.Helper()
	for _, item := range cases {
		item := item
		runLoggedTest(t, db, item.Name, func(t *testing.T) {
			runDataTypeCRUDCase(t, db, item)
		})
	}
}

// runDataTypeCRUDCase 在独立表中验证单一类型的建表、增删改查和对照记录隔离。
func runDataTypeCRUDCase(t *testing.T, db *gorm.DB, item testutil.DataTypeCase) {
	t.Helper()
	typ := reflect.StructOf([]reflect.StructField{
		{Name: "ID", Type: reflect.TypeOf(int64(0)), Tag: `gorm:"primary_key;AUTO_INCREMENT:false"`},
		{Name: "Value", Type: reflect.TypeOf(item.Create), Tag: reflect.StructTag(`gorm:"` + item.Tag + `"`)},
	})
	model := func(id int64, value interface{}) interface{} {
		row := reflect.New(typ)
		row.Elem().Field(0).SetInt(id)
		if value != nil {
			row.Elem().Field(1).Set(reflect.ValueOf(value))
		}
		return row.Interface()
	}
	table := testutil.UniqueTable("kb_type_crud")
	defer func() {
		if err := db.DropTableIfExists(table).Error; err != nil {
			t.Errorf("清理类型测试表 %s: %v", table, err)
		}
	}()
	row := model(1, item.Create)
	field, ok := db.NewScope(row).FieldByName("Value")
	if !ok {
		t.Fatal("模型缺少 Value 字段")
	}
	if got := db.Dialect().DataTypeOf(field.StructField); strings.TrimSpace(got) != item.Declaration {
		t.Fatalf("类型映射: got=%q want=%q", got, item.Declaration)
	}
	if err := db.Table(table).CreateTable(row).Error; err != nil {
		t.Fatalf("ORM 建表: %v", err)
	}
	var storedType string
	if err := db.Raw(`SELECT format_type(a.atttypid, a.atttypmod)
FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = current_schema() AND c.relname = ?
AND a.attname = 'value' AND a.attnum > 0 AND NOT a.attisdropped`, table).Row().Scan(&storedType); err != nil || storedType == "" {
		t.Fatalf("读取实际列类型: type=%q err=%v", storedType, err)
	}
	t.Logf("[类型映射] Go=%s; tag=%q; 声明=%s; 数据库类型=%s; table=%s", typ.Field(1).Type, item.Tag, item.Declaration, storedType, table)

	assertWrite := func(stage string, result *gorm.DB) {
		t.Helper()
		if result.Error != nil || result.RowsAffected != 1 {
			t.Fatalf("%s: rows=%d err=%v，预期影响 1 行", stage, result.RowsAffected, result.Error)
		}
	}
	read := func(id int64, want interface{}) {
		t.Helper()
		got := model(0, nil)
		if err := db.Table(table).First(got, id).Error; err != nil {
			t.Fatalf("按主键回读 id=%d: %v", id, err)
		}
		if reflect.ValueOf(got).Elem().Field(0).Int() != id {
			t.Fatalf("查询返回错误主键: %+v", got)
		}
		actual := reflect.ValueOf(got).Elem().Field(1).Interface()
		if expected, ok := want.(string); ok && strings.HasPrefix(item.Declaration, "json") {
			assertDataTypeJSON(t, actual.(string), expected)
		} else {
			assertDataTypeValue(t, actual, want, item.Declaration, db.Dialect().GetName() == "kingbase-mysql")
		}
	}
	assertWrite("Create", db.Table(table).Create(row))
	read(1, item.Create)
	assertWrite("Create 对照记录", db.Table(table).Create(model(2, item.Create)))
	t.Log("[通过] Create / Read")
	for i, value := range item.Updates {
		// map 显式传递 false、0、空值及 NULL，不能被 struct Updates 的零值过滤掩盖。
		assertWrite("Update", db.Table(table).Model(model(1, nil)).Updates(map[string]interface{}{"value": value}))
		read(1, value)
		read(2, item.Create)
		t.Logf("[通过] Update / Read，第 %d 次更新", i+1)
	}
	assertWrite("Delete", db.Table(table).Delete(model(1, nil)))
	if err := db.Table(table).First(model(0, nil), 1).Error; !gorm.IsRecordNotFoundError(err) {
		t.Fatalf("删除后查询: err=%v，预期 RecordNotFound", err)
	}
	var count int
	if err := db.Table(table).Where("id = ?", 1).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("删除后物理记录数=%d err=%v，预期 0", count, err)
	}
	read(2, item.Create)
	t.Log("[通过] Delete / Read，且对照记录未改变")
}

// assertDataTypeValue 按字段类型及数据库模式比较回读值，保留时间、二进制和精度语义。
func assertDataTypeValue(t *testing.T, got, want interface{}, declaration string, mysql bool) {
	t.Helper()
	switch expected := want.(type) {
	case time.Time:
		if actual, ok := got.(time.Time); ok && testutil.DataTypeTimeEqual(actual, expected, declaration, mysql) {
			return
		}
	case *time.Time:
		if actual, ok := got.(*time.Time); ok && ((actual == nil && expected == nil) ||
			(actual != nil && expected != nil && testutil.DataTypeTimeEqual(*actual, *expected, declaration, mysql))) {
			return
		}
	case json.RawMessage:
		assertDataTypeJSON(t, string(got.(json.RawMessage)), string(expected))
		return
	default:
		if reflect.DeepEqual(got, want) {
			return
		}
	}
	t.Fatalf("类型值回读: got=%#v (%T), want=%#v (%T)", got, got, want, want)
}

// assertDataTypeJSON 解析 JSON 后比较内容，避免对象键顺序影响断言。
func assertDataTypeJSON(t *testing.T, got, want string) {
	t.Helper()
	decode := func(value string) interface{} {
		var result interface{}
		decoder := json.NewDecoder(strings.NewReader(value))
		decoder.UseNumber()
		if err := decoder.Decode(&result); err != nil {
			t.Fatalf("JSON 回读不是有效 JSON: %q: %v", value, err)
		}
		return result
	}
	if !reflect.DeepEqual(decode(got), decode(want)) {
		t.Fatalf("JSON 内容回读: got=%s want=%s", got, want)
	}
}
