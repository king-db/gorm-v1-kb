//go:build kingbase_test
// +build kingbase_test

// data_type_cases.go 定义默认映射 CRUD 数据及自定义 UUID 读写载体。
package testutil

import (
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// DataTypeCase 定义一个类型的独立 CRUD 场景，供离线映射与真实库测试共用。
// Declaration 是独立给出的预期方言声明；Tag 不含 type 时走 Go 类型的默认映射。
type DataTypeCase struct {
	Name        string
	Tag         string
	Declaration string
	Create      interface{}
	Updates     []interface{}
}

// UUID 保留方言识别所需的类型名和 [16]byte 载体，并实现真实驱动所需的读写接口。
// 仅在测试夹具中使用，不引入业务侧 UUID 依赖。
type UUID [16]byte

// Value 将 UUID 编码为带连字符的十六进制文本参数。
func (value UUID) Value() (driver.Value, error) {
	return fmt.Sprintf("%x-%x-%x-%x-%x", value[:4], value[4:6], value[6:8], value[8:10], value[10:]), nil
}

// Scan 将数据库返回的 UUID 内容读取到固定长度数组。
func (value *UUID) Scan(source interface{}) error {
	var text string
	switch source := source.(type) {
	case string:
		text = source
	case []byte:
		text = string(source)
	default:
		return fmt.Errorf("UUID 需要文本载体，实际为 %T", source)
	}
	decoded, err := hex.DecodeString(strings.ReplaceAll(text, "-", ""))
	if err != nil || len(decoded) != len(value) {
		return fmt.Errorf("无效 UUID %q", text)
	}
	copy(value[:], decoded)
	return nil
}

// DefaultDataTypeCases 覆盖基础 Go 标量、二进制、时间和常用可空载体。
// 同一 Go 类型在两种兼容模式下有独立的预期声明。
func DefaultDataTypeCases(oracle bool) []DataTypeCase {
	moment := time.Date(2024, 2, 29, 10, 20, 30, 0, time.UTC)
	later := moment.Add(24 * time.Hour)
	text, nextText := "金仓 Alpha", "更新 Beta"
	var noString *string
	var noTime *time.Time
	cases := []DataTypeCase{
		{"Default/Bool", "", "boolean", true, []interface{}{false, true}},
		{"Default/Int", "", "int", int(-42), []interface{}{int(0), int(42)}},
		{"Default/Int8", "", "tinyint", int8(-128), []interface{}{int8(0), int8(127)}},
		{"Default/Int16", "", "int", int16(-32768), []interface{}{int16(0), int16(32767)}},
		{"Default/Int32", "", "int", int32(-2147483648), []interface{}{int32(0), int32(2147483647)}},
		{"Default/Int64", "", "bigint", int64(-9223372036854775807 - 1), []interface{}{int64(0), int64(9223372036854775807)}},
		{"Default/Uint", "", "int unsigned", uint(42), []interface{}{uint(0), uint(4294967295)}},
		{"Default/Uint8", "", "tinyint unsigned", uint8(255), []interface{}{uint8(0), uint8(42)}},
		{"Default/Uint16", "", "int unsigned", uint16(65535), []interface{}{uint16(0), uint16(42)}},
		{"Default/Uint32", "", "int unsigned", uint32(4294967295), []interface{}{uint32(0), uint32(42)}},
		{"Default/Uint64", "", "bigint unsigned", uint64(18446744073709551615), []interface{}{uint64(0), uint64(42)}},
		{"Default/Float32", "", "double", float32(1.5), []interface{}{float32(0), float32(-2.75)}},
		{"Default/Float64", "", "double", float64(1.5), []interface{}{float64(0), float64(-2.75)}},
		{"Default/String", "", "varchar(255)", text, []interface{}{nextText}},
		{"Default/StringSize", "size:64", "varchar(64)", text, []interface{}{nextText}},
		{"Default/LongString", "size:65532", "longtext", strings.Repeat("金仓", 4096), []interface{}{strings.Repeat("更新", 4097)}},
		{"Default/Bytes", "", "varbinary(255)", []byte{0, 1, 127, 255}, []interface{}{[]byte{255, 0, 42}}},
		{"Default/BytesSize", "size:64", "varbinary(64)", []byte{0, 1, 127, 255}, []interface{}{[]byte{255, 0, 42}}},
		{"Default/LongBytes", "size:65532", "longblob", []byte(strings.Repeat("binary", 2048)), []interface{}{[]byte(strings.Repeat("update", 2049))}},
		{"Default/Time", "", "DATETIME NULL", moment, []interface{}{later}},
		{"Default/StringPointer", "", "varchar(255)", &text, []interface{}{noString, &nextText}},
		{"Default/TimePointer", "", "DATETIME NULL", &moment, []interface{}{noTime, &later}},
		{"Default/NullString", "", "varchar(255)", sql.NullString{String: text, Valid: true}, []interface{}{sql.NullString{}, sql.NullString{String: nextText, Valid: true}}},
		{"Default/NullInt64", "", "bigint", sql.NullInt64{Int64: -42, Valid: true}, []interface{}{sql.NullInt64{}, sql.NullInt64{Int64: 0, Valid: true}}},
		{"Default/NullFloat64", "", "double", sql.NullFloat64{Float64: 1.5, Valid: true}, []interface{}{sql.NullFloat64{}, sql.NullFloat64{Float64: 0, Valid: true}}},
		{"Default/NullBool", "", "boolean", sql.NullBool{Bool: true, Valid: true}, []interface{}{sql.NullBool{}, sql.NullBool{Bool: false, Valid: true}}},
	}
	if oracle {
		for i := range cases {
			switch cases[i].Declaration {
			case "int", "tinyint", "tinyint unsigned":
				cases[i].Declaration = "integer"
			case "int unsigned":
				cases[i].Declaration = "bigint"
			case "bigint unsigned":
				cases[i].Declaration = "number(20)"
			case "double":
				cases[i].Declaration = "binary_double"
			case "varchar(255)", "longtext":
				cases[i].Declaration = "text"
			case "varchar(64)":
				cases[i].Declaration = "varchar2(64)"
			case "varbinary(255)", "varbinary(64)", "longblob":
				cases[i].Declaration = "bytea"
			case "DATETIME NULL":
				cases[i].Declaration = "timestamp with time zone"
			}
			if cases[i].Name == "Default/Int" && reflect.TypeOf(int(0)).Bits() > 32 {
				cases[i].Declaration = "bigint"
			}
			if cases[i].Name == "Default/Uint16" {
				cases[i].Declaration = "integer"
			}
			if cases[i].Name == "Default/Float32" {
				cases[i].Declaration = "binary_float"
			}
		}
	}
	jsonType, uuidType := "varbinary(255)", "varbinary(255)"
	if oracle {
		jsonType, uuidType = "jsonb", "uuid"
	}
	cases = append(cases,
		DataTypeCase{"Default/JSONRawMessage", "", jsonType, json.RawMessage(`{"k":"金仓","n":1}`), []interface{}{json.RawMessage(`{"n":2,"k":"更新"}`)}},
		DataTypeCase{"Default/UUID", "", uuidType, UUID{0x12, 0x34, 0x56, 0x78, 0x90, 0xab, 0x4c, 0xde, 0x80, 0x12, 0x34, 0x56, 0x78, 0x90, 0xab, 0xcd}, []interface{}{UUID{0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x46, 0x78, 0x90, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67}}},
	)
	return cases
}
