//go:build kingbase_test
// +build kingbase_test

// data_type_mapping_test.go 离线逐项验证两种模式的默认映射及显式类型声明。
package kingbase_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jinzhu/gorm/dialects/kingbase/test/testutil"
)

// TestKingbaseDataTypeMappings 离线验证默认映射与显式类型声明。
// 与真实库 CRUD 使用同一组载体和标签，在无数据库环境也可逐项校验方言映射。
// 此处仅验证映射声明；真实库 CRUD 通过与否由 integration 中的独立测试报告。
func TestKingbaseDataTypeMappings(t *testing.T) {
	for _, mode := range []struct {
		name  string
		cases []testutil.DataTypeCase
	}{
		{testDialectKingbaseMySQL, append(testutil.DefaultDataTypeCases(false), testutil.MySQLExplicitDataTypeCases()...)},
		{testDialectKingbaseOracle, append(testutil.DefaultDataTypeCases(true), testutil.OracleExplicitDataTypeCases()...)},
	} {
		t.Run(mode.name, func(t *testing.T) {
			db, _, close := openMockGorm(t, mode.name)
			defer close()
			for _, item := range mode.cases {
				t.Run(item.Name, func(t *testing.T) {
					typ := reflect.StructOf([]reflect.StructField{
						{Name: "Value", Type: reflect.TypeOf(item.Create), Tag: reflect.StructTag(`gorm:"` + item.Tag + `"`)},
					})
					model := reflect.New(typ).Interface()
					field, ok := db.NewScope(model).FieldByName("Value")
					if !ok {
						t.Fatal("模型缺少 Value 字段")
					}
					if got := db.Dialect().DataTypeOf(field.StructField); strings.TrimSpace(got) != item.Declaration {
						t.Fatalf("Go=%s tag=%q: got=%q want=%q", typ.Field(0).Type, item.Tag, got, item.Declaration)
					}
				})
			}
		})
	}
}
