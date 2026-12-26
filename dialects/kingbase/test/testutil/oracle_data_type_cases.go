//go:build kingbase_test
// +build kingbase_test

// oracle_data_type_cases.go 定义 Oracle 显式 SQL 类型和别名的 CRUD 测试数据。
package testutil

import (
	"database/sql"
	"strings"
	"time"
)

// OracleExplicitDataTypeCases 同时覆盖原生类型声明和适配器支持的常用别名。
func OracleExplicitDataTypeCases() []DataTypeCase {
	moment := time.Date(2024, 2, 29, 10, 20, 30, 0, time.UTC)
	later := moment.Add(24 * time.Hour)
	zoned := time.Date(2024, 2, 29, 10, 20, 30, 123456000, time.FixedZone("UTC+08", 8*3600))
	return []DataTypeCase{
		{"Explicit/Integer", "type:integer", "integer", int32(-2147483648), []interface{}{int32(0), int32(2147483647)}},
		{"Explicit/BigInt", "type:bigint", "bigint", int64(-9223372036854775807 - 1), []interface{}{int64(0), int64(9223372036854775807)}},
		{"Explicit/Number", "type:number(20,4)", "number(20,4)", "1234567890123456.1234", []interface{}{"0.0000", "-1234567890123456.4321"}},
		{"Explicit/DecimalAlias", "type:decimal(20,4)", "number(20,4)", "1234567890123456.1234", []interface{}{"0.0000", "-1234567890123456.4321"}},
		{"Explicit/NumericAlias", "type:numeric(12,2)", "number(12,2)", "1234567890.12", []interface{}{"0.00", "-1234567890.21"}},
		{"Explicit/Boolean", "type:boolean", "boolean", true, []interface{}{false, true}},
		{"Explicit/BinaryFloat", "type:binary_float", "binary_float", float32(1.5), []interface{}{float32(0), float32(-2.75)}},
		{"Explicit/BinaryDouble", "type:binary_double", "binary_double", float64(1.5), []interface{}{float64(0), float64(-2.75)}},
		{"Explicit/Char", "type:char(4)", "char(4)", "ABCD", []interface{}{"WXYZ"}},
		{"Explicit/VarChar2", "type:varchar2(64)", "varchar2(64)", "金仓 Alpha", []interface{}{"更新 Beta"}},
		{"Explicit/NVarChar2", "type:nvarchar2(64)", "nvarchar2(64)", "金仓 Alpha", []interface{}{"更新 Beta"}},
		{"Explicit/VarCharAlias", "type:varchar(64)", "varchar2(64)", "金仓 Alpha", []interface{}{"更新 Beta"}},
		{"Explicit/Text", "type:text", "text", strings.Repeat("金仓", 4096), []interface{}{strings.Repeat("更新", 4097)}},
		{"Explicit/Clob", "type:clob", "clob", strings.Repeat("金仓", 4096), []interface{}{strings.Repeat("更新", 4097)}},
		{"Explicit/Bytea", "type:bytea", "bytea", []byte{0, 1, 127, 255}, []interface{}{[]byte{255, 0, 42}}},
		{"Explicit/Blob", "type:blob", "blob", []byte{0, 1, 127, 255}, []interface{}{[]byte{255, 0, 42}}},
		{"Explicit/JSON", "type:json", "json", `{"k":"金仓","n":1}`, []interface{}{`{"n":2,"k":"更新"}`}},
		{"Explicit/JSONB", "type:jsonb", "jsonb", `{"k":"金仓","n":1}`, []interface{}{`{"n":2,"k":"更新"}`}},
		{"Explicit/UUID", "type:uuid", "uuid", "12345678-90ab-4cde-8012-34567890abcd", []interface{}{"abcdef01-2345-4678-90ab-cdef01234567"}},
		{"Explicit/Date", "type:date", "date", time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), []interface{}{time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}},
		{"Explicit/Timestamp", "type:timestamp", "timestamp", moment, []interface{}{later}},
		{"Explicit/TimestampTZ", "type:timestamp(6) with time zone", "timestamp(6) with time zone", zoned, []interface{}{zoned.Add(24 * time.Hour)}},
		{"Explicit/DateTimeAlias", "type:datetime", "timestamp", moment, []interface{}{later}},
		{"Explicit/NullableVarChar2", "type:varchar2(64)", "varchar2(64)", sql.NullString{String: "金仓", Valid: true}, []interface{}{sql.NullString{}, sql.NullString{String: "更新", Valid: true}}},
	}
}
