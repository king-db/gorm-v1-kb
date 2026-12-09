//go:build kingbase_test
// +build kingbase_test

// data_type_time.go 按 SQL 日期时间语义比较字段值、时区和时间精度。
package testutil

import (
	"strings"
	"time"
)

// DataTypeTimeEqual 按 SQL 类型的语义比较时间值。DATE/DATETIME 和不带时区的
// Oracle TIMESTAMP 保存日历字段；带时区类型及 MySQL TIMESTAMP 保存绝对时刻。
func DataTypeTimeEqual(actual, expected time.Time, declaration string, mysql bool) bool {
	typ := strings.ToLower(strings.TrimSpace(declaration))
	if strings.Contains(typ, "with time zone") || strings.HasPrefix(typ, "timestamptz") ||
		(mysql && strings.HasPrefix(typ, "timestamp")) {
		return actual.Equal(expected)
	}
	clockEqual := actual.Hour() == expected.Hour() && actual.Minute() == expected.Minute() &&
		actual.Second() == expected.Second() && actual.Nanosecond() == expected.Nanosecond()
	if typ == "time" || strings.HasPrefix(typ, "time(") || strings.HasPrefix(typ, "time without time zone") {
		return clockEqual
	}
	return actual.Year() == expected.Year() && actual.Month() == expected.Month() &&
		actual.Day() == expected.Day() && clockEqual
}
