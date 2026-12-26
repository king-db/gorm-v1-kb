//go:build kingbase_test
// +build kingbase_test

// mysql_data_type_cases.go 定义 MySQL 显式 SQL 类型的 CRUD 测试数据及边界值。
package testutil

import (
	"database/sql"
	"time"
)

// MySQLExplicitDataTypeCases 按 SQL 类型拆分显式 type 标签的 CRUD 场景。
func MySQLExplicitDataTypeCases() []DataTypeCase {
	moment := time.Date(2024, 2, 29, 10, 20, 30, 0, time.UTC)
	later := moment.Add(24 * time.Hour)
	cases := []DataTypeCase{
		{"Explicit/TinyInt", "type:tinyint", "tinyint", int8(-128), []interface{}{int8(0), int8(127)}},
		{"Explicit/SmallInt", "type:smallint", "smallint", int16(-32768), []interface{}{int16(0), int16(32767)}},
		{"Explicit/MediumInt", "type:mediumint", "mediumint", int32(-8388608), []interface{}{int32(0), int32(8388607)}},
		{"Explicit/Int", "type:int", "int", int32(-2147483648), []interface{}{int32(0), int32(2147483647)}},
		{"Explicit/BigInt", "type:bigint", "bigint", int64(-9223372036854775807 - 1), []interface{}{int64(0), int64(9223372036854775807)}},
		{"Explicit/TinyIntUnsigned", "type:tinyint unsigned", "tinyint unsigned", uint8(255), []interface{}{uint8(0), uint8(42)}},
		{"Explicit/SmallIntUnsigned", "type:smallint unsigned", "smallint unsigned", uint16(65535), []interface{}{uint16(0), uint16(42)}},
		{"Explicit/MediumIntUnsigned", "type:mediumint unsigned", "mediumint unsigned", uint32(16777215), []interface{}{uint32(0), uint32(42)}},
		{"Explicit/IntUnsigned", "type:int unsigned", "int unsigned", uint32(4294967295), []interface{}{uint32(0), uint32(42)}},
		{"Explicit/BigIntUnsigned", "type:bigint unsigned", "bigint unsigned", uint64(18446744073709551615), []interface{}{uint64(0), uint64(42)}},
		{"Explicit/Boolean", "type:boolean", "boolean", true, []interface{}{false, true}},
		{"Explicit/Float", "type:float", "float", float32(1.5), []interface{}{float32(0), float32(-2.75)}},
		{"Explicit/Double", "type:double", "double", float64(1.5), []interface{}{float64(0), float64(-2.75)}},
		// 精确小数使用 string 回读，避免 float64 舍入使断言失去精度。
		{"Explicit/Decimal", "type:decimal(20,4)", "decimal(20,4)", "1234567890123456.1234", []interface{}{"0.0000", "-1234567890123456.4321"}},
		{"Explicit/Numeric", "type:numeric(12,2)", "numeric(12,2)", "1234567890.12", []interface{}{"0.00", "-1234567890.21"}},
		{"Explicit/Char", "type:char(4)", "char(4)", "ABCD", []interface{}{"WXYZ"}},
		{"Explicit/VarChar", "type:varchar(64)", "varchar(64)", "金仓 Alpha", []interface{}{"", "更新 Beta"}},
		{"Explicit/Binary", "type:binary(4)", "binary(4)", []byte{0, 1, 127, 255}, []interface{}{[]byte{255, 127, 1, 0}}},
		{"Explicit/VarBinary", "type:varbinary(64)", "varbinary(64)", []byte{0, 1, 127, 255}, []interface{}{[]byte{255, 0}}},
		{"Explicit/JSON", "type:json", "json", `{"k":"金仓","n":1}`, []interface{}{`{"n":2,"k":"更新"}`}},
		{"Explicit/Enum", "type:enum('Alpha','Beta')", "enum('Alpha','Beta')", "Alpha", []interface{}{"Beta"}},
		{"Explicit/Time", "type:time", "time", time.Date(0, 1, 1, 10, 20, 30, 0, time.UTC), []interface{}{time.Date(0, 1, 1, 23, 59, 59, 0, time.UTC)}},
		{"Explicit/Date", "type:date", "date", time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), []interface{}{time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}},
		{"Explicit/DateTime", "type:datetime", "datetime", moment, []interface{}{later}},
		{"Explicit/Timestamp", "type:timestamp", "timestamp", moment, []interface{}{later}},
		{"Explicit/Year", "type:year", "year", int64(2024), []interface{}{int64(2025)}},
		{"Explicit/NullableText", "type:text", "text", sql.NullString{String: "金仓", Valid: true}, []interface{}{sql.NullString{}, sql.NullString{String: "更新", Valid: true}}},
	}
	for _, typ := range []string{"tinytext", "text", "mediumtext", "longtext"} {
		cases = append(cases, DataTypeCase{"Explicit/" + typ, "type:" + typ, typ, "金仓 Alpha", []interface{}{"", "更新 Beta"}})
	}
	for _, typ := range []string{"tinyblob", "blob", "mediumblob", "longblob"} {
		cases = append(cases, DataTypeCase{"Explicit/" + typ, "type:" + typ, typ, []byte{0, 1, 127, 255}, []interface{}{[]byte{255, 0, 42}}})
	}
	return cases
}
